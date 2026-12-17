# Architecture

FelCloud exposes many short-lived, single-tenant sandbox VMs on OpenStack through one highly available virtual IP. This document describes the components, how a request and a sandbox move through the system, where state lives, and the design decisions behind them.

## 1. Overview

```mermaid
flowchart TB
    subgraph Edge["Edge network 10.20.20.0/24"]
        VIP((VIP 10.20.20.246))
        GW1["gw1 · priority 150<br/>HAProxy · Keepalived · Data Plane API"]
        GW2["gw2 · priority 100<br/>HAProxy · Keepalived · Data Plane API"]
        VIP --> GW1
        VIP -.-> GW2
    end
    subgraph Mgmt["Management network 10.20.10.0/24"]
        CP["Control plane (Go)<br/>REST API · IPAM · reaper · gateway sync"]
        DB[("SQLite (WAL)")]
        UI["Dashboard (/ui/)"]
        CP --- DB
        UI --> CP
    end
    subgraph Sandboxes["Sandbox network 10.20.30.0/24"]
        S1[sandbox VM]
        S2[sandbox VM]
    end
    OS["OpenStack APIs<br/>Keystone · Nova · Neutron"]
    Client --> VIP
    GW1 --> S1 & S2
    GW2 --> S1 & S2
    CP -->|Data Plane API :5555, Ansible over SSH| GW1 & GW2
    CP -->|Gophercloud| OS
    OS --> Sandboxes
```

The system has two planes:

- **Data plane**: the two gateways. They terminate client connections on the VIP and forward them to sandbox VMs. They depend on nothing else at request time.
- **Control plane**: one Go service with an embedded SQLite database. It creates and deletes sandboxes, assigns their addresses, renders and deploys gateway configuration, and observes the gateways. It is never in the path of a client request.

## 2. Components

### 2.1 Edge gateways (`gw1`, `gw2`)

Configured by the Ansible roles in [`ansible/`](../ansible/) (`common`, `interface_resolve`, `haproxy`, `keepalived`), applied one gateway at a time (`serial: 1`).

- **HAProxy** (Ubuntu package) listens on 80 and 443 on both gateways. Each sandbox gets a backend and a `Host`-header ACL for `<sandbox>.<ROUTING_DOMAIN>` and, if bound, its custom domain. Unknown hosts go to a maintenance backend that returns `503`. A stick table limits each client address to 100 requests per 10 s (`429` beyond). Every response carries an `X-Gateway-ID` header naming the gateway that served it. See [Routing](routing.md).
- **Keepalived** holds the VIP with VRRP: `gw1` is `MASTER` at priority 150, `gw2` `BACKUP` at 100. A health script (`check_haproxy.sh`) checks the HAProxy service and its local health endpoint; when it fails, `gw1`'s priority drops by 60 and the VIP moves. Notify scripts record state transitions and can post them to the control plane (`/api/gateways/events`). See [High availability](high-availability.md).
- **HAProxy Data Plane API** (v2.9.4, port 5555, reachable from the control-plane address only) lets the control plane validate and replace the configuration without SSH.

### 2.2 Control plane ([`controlplane/`](../controlplane/))

A single Go binary (`felcloud-controlplane serve`) that also offers CLI subcommands (`init`, `list`, `allocate`, `sync`, `rollback`, `teardown`, ...).

| Area | Files | What it does |
|---|---|---|
| HTTP server and auth | `server.go`, `auth.go`, `api.go`, `dashboard_api.go` | REST API, bearer-token auth, per-IP rate limit on mutating routes, CORS, the dashboard's API surface |
| IPAM | `ipam.go` | Address pool, allocation in immediate SQLite transactions, quarantine, schema migrations |
| Provisioning | `provisioning.go`, `openstack.go`, `health_probe.go` | Allocate → Neutron port → Nova server → health probe → route sync; compensation on failure |
| Teardown and reaper | `teardown.go`, `reaper.go` | Step-wise, resumable teardown; background loop for expired leases, stuck teardowns and event retention |
| Gateway configuration | `gateway_sync.go`, `gateway_deploy.go`, `dpa_client.go`, `gateway_ops.go` | Render HAProxy config, validate, deploy standby-then-active, health window, rollback, single-operation lock |
| Gateway observation and failover | `gateway_probe.go`, `gateway_failover.go`, `events.go` | Status probes, logs, metrics, measured failover drills, event intake |
| Reconciliation | `reconcile.go` | Compare the database with Neutron and Nova; report and (on request) apply fixes |
| Mock mode | `MockProvisioner` in `openstack.go`, `dashboard.go` | In-process OpenStack and gateway simulation for development and demos |

### 2.3 Dashboard ([`dashboard/`](../dashboard/))

React 19 single-page application, built with Vite and served by the control plane at `/ui/`. All API responses are validated at runtime with Zod schemas (`src/api/contracts.ts`); a mismatch is shown as an error rather than silently rendered. With `VITE_DEMO_MODE=true` it runs entirely against an in-browser simulator and shows a permanent "demo data" banner.

### 2.4 Infrastructure ([`infra/`](../infra/), [`ansible/`](../ansible/))

- **Pulumi (Go)** creates the three networks and subnets, the router, the VIP port (with `allowed_address_pairs` on both gateway edge ports), the security groups, an anti-affinity server group, the two gateways, the bastion and two example sandboxes. A Heat template (`infra/heat/`) describes the gateway pair for environments without Pulumi.
- **Ansible** configures the gateways and provides `haproxy-transaction.yml`, the stage–validate–swap playbook the control plane uses when the Data Plane API is unavailable.

## 3. Flows

### 3.1 Client request

1. A client resolves `<sandbox>.<ROUTING_DOMAIN>` (a wildcard DNS record pointing at the VIP's floating IP; `scripts/designate-dns-sync.sh` can maintain it in Designate) and connects.
2. The gateway holding the VIP (normally `gw1`) applies the rate limit, matches the `Host` header and forwards to the sandbox's private address on port 80.
3. If `gw1` fails, Keepalived moves the VIP to `gw2`, which has the same configuration, and new connections are served there.

### 3.2 Sandbox provisioning

`POST /api/sandboxes/provision` is synchronous and returns `201` with per-stage timings once the route is live:

```text
validate name ─► allocate address (IPAM) ─► create Neutron port with that fixed IP
   ─► create Nova server ─► wait for ACTIVE ─► health probe (curl from both gateways over SSH)
   ─► mark ACTIVE, set expiry ─► render config and deploy to both gateways ─► 201 Created
```

- Neutron can reject a fixed IP that is already in use outside FelCloud's knowledge. The control plane then allocates another address and retries (three attempts).
- Any failure deletes what was created, puts the address into quarantine, re-syncs the gateways and returns an error naming the failed step (`ip_conflict`, `port`, `server`, `health`, `gateway_sync`, ...) with the timings measured so far.
- Concurrent requests are limited by `MAX_CONCURRENT_PROVISIONS` (default 8). Route syncs triggered by provisioning are coalesced so concurrent requests share gateway deploys.
- Measured end to end on the reference deployment, the first HTTP 200 arrived after a median of 217 s, most of it guest boot (see [Benchmarks](../bench/README.md)).

### 3.3 Teardown and the reaper

Teardown (`DELETE /api/sandboxes/{id}`, or the reaper when a lease expires) runs as named steps: mark `TEARING_DOWN`, remove the route, delete the server, delete the port, verify both are gone, release the lease into quarantine. Each step is recorded, so an interrupted teardown resumes where it stopped. A sandbox whose teardown keeps failing ends in `TEARDOWN_FAILED` after `TEARDOWN_MAX_ATTEMPTS` (default 5) and is reported by reconciliation.

The reaper runs every `REAPER_INTERVAL_SECONDS` (default 10 s): it tears down expired sandboxes (up to `REAPER_BATCH_SIZE` per tick), resumes stuck teardowns, returns quarantined addresses whose cooldown has passed to the free pool, and prunes old events.

### 3.4 Gateway configuration changes

Every route change produces a **configuration generation**:

1. Render the full HAProxy configuration from the database.
2. Validate it (`haproxy -c`) on the gateways.
3. Deploy to the standby gateway, then the active one, through the Data Plane API (or the Ansible transaction playbook when `GATEWAY_DEPLOY_METHOD=ansible` or the Data Plane API fails).
4. Watch gateway health for `HEALTH_REGRESSION_WINDOW_SECONDS` (default 45 s): both HAProxy services up, the VIP answering, and no backend that was up before now down.
5. On regression, redeploy the previous generation and mark the new one `ROLLED_BACK`.

Only one gateway operation (sync, rollback, failover) runs at a time; others receive `409 Conflict`.

## 4. State

All state is in one SQLite database (`IPAM_DB_PATH`) in WAL mode with a 5 s busy timeout. Writes that allocate or change addresses use `BEGIN IMMEDIATE`, which serialises them and rules out duplicate allocations without application-level locks.

| Table | Contents | States |
|---|---|---|
| `subnets` | Address pools (the sandbox pool is `10.20.30.0/24`) | — |
| `ip_allocations` | One row per address | `FREE`, `ALLOCATED`, `RESERVED`, `QUARANTINED`, `RELEASED` |
| `sandboxes` | Sandbox records, OpenStack IDs, expiry, teardown progress | `REQUESTED`, `PROVISIONING`, `ACTIVE`, `EXPIRING`, `TEARING_DOWN`, `TEARDOWN_FAILED`, `FAILED`, `FAILED_HEALTH_CHECK`, `RELEASED`, `ROLLBACK` |
| `config_generations` | Rendered gateway configurations and their outcome | `PROPOSED`, `VALIDATED`, `COMMITTED`, `ROLLED_BACK`, `FAILED` |
| `gateway_lock`, `gateway_state` | Single-operation lock and last known gateway state | — |
| `events` | Audit trail of lifecycle, gateway and failover events | — |

## 5. Design decisions

- **Host-based routing behind one VIP** instead of a floating IP per sandbox: floating IPs are scarce and slow to attach; one VIP plus `Host`-header routing scales to the size of the sandbox subnet.
- **Active/passive with VRRP** instead of active/active: simple, no shared connection state, and the standby is always configured identically because every deploy goes to both gateways.
- **SQLite instead of a database server**: one file, transactional, easy to back up, and fast enough for the write rate of provisioning (tens of operations per minute).
- **Quarantine before reuse**: a released address may still be in ARP caches or carry half-open connections; holding it for a cooldown prevents the next tenant from receiving the previous tenant's traffic.
- **Synchronous provisioning API**: the caller gets either a working route or an error naming the failed step, at the cost of a long request (minutes, dominated by VM boot). The dashboard therefore uses a request timeout of at least one minute (two by default).
- **Validate, deploy standby first, watch, roll back**: a bad configuration is caught by validation, or at worst by the health window, before it reaches the gateway serving traffic or before it can stay there.

## Scope and single points of failure

- **Control plane.** One instance with an embedded database. It is not in the data path: if it stops, the gateways keep serving the routes they have, and only provisioning, teardown and configuration changes wait. Running several instances would need a shared database and leader election; revisit this if provisioning availability matters as much as traffic availability, or if the provisioning rate outgrows one SQLite writer.
- **Floating IP and upstream network.** The VIP's floating IP is a single address; after failover, upstream equipment must relearn where it lives. One measured failover took 22.4 s on the WAN path for this reason.
- **Health probing path.** The post-provisioning health probe and the Ansible fallback reach the gateways over SSH through the bastion; if the bastion is down, provisioning fails at the health step (`HEALTH_PROBE_MODE=direct` avoids this where the control plane can reach the sandbox network).

## 6. Dependencies and licences

FelCloud is released under the [MIT License](../LICENSE). Its direct dependencies use permissive licences:

- Control plane: Gophercloud (Apache-2.0), `mattn/go-sqlite3` (MIT), `gopkg.in/yaml.v3` (MIT and Apache-2.0).
- Dashboard: React, React Router, TanStack Query, Zod, Vite (MIT); Lucide (ISC).
- Benchmarks: `httpx` (BSD-3-Clause), `aiohttp` (Apache-2.0), `matplotlib` (PSF-based), PyYAML (MIT), `requests` (Apache-2.0).
- Infrastructure: Pulumi SDKs (Apache-2.0).
