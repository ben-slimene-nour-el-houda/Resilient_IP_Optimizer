<div align="center">

# The Resilient IP Optimizer

**Highly available edge gateways, host-based routing and IP address management for OpenStack sandboxes**

[![Control plane: Go](https://img.shields.io/badge/control%20plane-Go%20%2B%20SQLite-00ADD8?logo=go&logoColor=white)](controlplane/)
[![Dashboard: React](https://img.shields.io/badge/dashboard-React%2019%20%2B%20Vite-61DAFB?logo=react&logoColor=white)](dashboard/)
[![Infrastructure: Pulumi](https://img.shields.io/badge/infra-Pulumi%20%2B%20Ansible-8A3391?logo=pulumi&logoColor=white)](infra/)
[![License: MIT](https://img.shields.io/badge/license-MIT-green.svg)](LICENSE)

[Features](#features) · [Architecture](#architecture) · [Quick start](#quick-start) · [Measured results](#measured-results) · [Documentation](#documentation) · [Contributing](CONTRIBUTING.md)

</div>

FelCloud gives short-lived, single-tenant sandbox VMs on OpenStack a public HTTP(S) address without spending a floating IP on each one. Two edge gateways share one virtual IP; HAProxy on the active gateway routes each request to the right sandbox by its `Host` header. A Go control plane creates the sandboxes, assigns their private addresses from its own IPAM, keeps both gateways' routing configuration in step, and reclaims everything when a lease expires. An operator console shows the whole system and drives failover, rollback and provisioning.

## Features

- **One VIP, many tenants.** Requests to `<sandbox>.<routing-domain>` (or a bound custom domain) are routed by HAProxy to the sandbox's private address, over HTTP and HTTPS.
- **Active/passive gateway pair.** Keepalived (VRRP) moves the VIP from `gw1` to `gw2` when `gw1` or its HAProxy fails; a health script on each gateway lowers its priority when HAProxy stops answering.
- **Sandbox lifecycle API.** `POST /api/sandboxes/provision` allocates an address, creates a Neutron port and a Nova server, probes the sandbox through the gateways and publishes the route. Teardown runs in verified steps and is retried by a background reaper.
- **IPAM with quarantine.** Addresses live in SQLite (WAL mode, immediate transactions). A released address is quarantined before reuse (60 s by default, configurable) so stale ARP entries and connections drain first.
- **Validated configuration deploys with rollback.** The control plane renders the HAProxy configuration, validates it, deploys it to the standby gateway and then the active one through the HAProxy Data Plane API (Ansible is the fallback), watches gateway health for a window, and rolls back to the previous generation on regression.
- **Edge protections.** Per-client rate limiting (more than 100 requests in 10 s returns `429`), a maintenance page for unknown hosts, and security groups that keep sandboxes off the management network.
- **Operator console.** React dashboard for sandboxes, routes, IPAM, gateways, configuration generations, logs, live failover drills and benchmark results, served by the control plane at `/ui/`.
- **Mock mode.** The whole control plane and dashboard run without any cloud (`PROVISIONER=mock`), which is what the default Docker Compose service uses.
- **Reproducible benchmarks.** A Python harness (`bench/`) with fail-closed safety gates measures provisioning, concurrency, failover, address recycling, lease expiry, reload/rollback and isolation; raw results are committed.

## Architecture

```mermaid
flowchart LR
    C[Client] -->|HTTP/HTTPS + Host header| V((VIP 10.20.20.246))
    V --> G1[gw1 · MASTER<br/>HAProxy + Keepalived]
    V -.->|failover| G2[gw2 · BACKUP<br/>HAProxy + Keepalived]
    G1 --> S[Sandbox VMs<br/>10.20.30.0/24]
    G2 --> S
    CP[Control plane<br/>Go + SQLite] -->|Data Plane API / Ansible| G1
    CP -->|Data Plane API / Ansible| G2
    CP -->|Nova + Neutron API| S
    D[Dashboard /ui/] --> CP
```

| Component | Path | Technology | Responsibility |
|---|---|---|---|
| Control plane | [`controlplane/`](controlplane/) | Go 1.27, SQLite (`mattn/go-sqlite3`), Gophercloud | REST API, IPAM, sandbox lifecycle, gateway sync and rollback, failover, reconciliation, reaper |
| Dashboard | [`dashboard/`](dashboard/) | React 19, TypeScript, Vite, TanStack Query, Zod | Operator console served at `/ui/`; can also run against a built-in simulator |
| Infrastructure | [`infra/`](infra/) | Pulumi (Go), Heat template | Networks, router, VIP port, security groups, gateways, bastion, example sandboxes |
| Gateway automation | [`ansible/`](ansible/) | Ansible | HAProxy, Keepalived, TLS certificate, HAProxy Data Plane API, transactional reload playbook |
| Benchmarks | [`bench/`](bench/) | Python (`httpx`, `aiohttp`, `matplotlib`) | Scenarios T1–T7, report generator, committed results |
| Tooling | [`scripts/`](scripts/), [`Dockerfile`](Dockerfile), [`docker-compose.yml`](docker-compose.yml), [`Makefile`](Makefile) | Bash, Docker | Seeding, demos, TLS and DNS helpers, container build |

The control plane is not in the client data path: if it stops, the gateways keep serving the routes they already have; only provisioning, teardown and configuration changes wait for it. See [Architecture](docs/architecture.md) for the full design.

## Quick start

### With Docker Compose (mock mode, no cloud needed)

```bash
git clone https://github.com/ben-slimene-nour-el-houda/felcloud.git
cd felcloud
export ADMIN_TOKEN="$(openssl rand -hex 32)"     # at least 24 characters
docker compose up -d --build
curl -sf http://localhost:8081/health
```

Open <http://localhost:8081/ui/> and sign in with `$ADMIN_TOKEN`. To load three demo sandboxes and a custom domain:

```bash
docker compose --profile seed run --rm seed
```

### Natively (Go 1.27, Node.js 22)

```bash
(cd dashboard && npm ci && npm run build)
cd controlplane
ADMIN_TOKEN="$(openssl rand -hex 32)" PROVISIONER=mock MOCK_GATEWAYS=true \
  DASHBOARD_DIR=../dashboard/dist IPAM_DB_PATH=./ipam.db \
  go run . serve --port 8081
```

Running against a real OpenStack project (Pulumi, Ansible, then the control plane in live mode) is covered step by step in [Deployment](docs/deployment.md). All configuration is documented in [`.env.example`](.env.example).

### Common tasks

| Command | What it does |
|---|---|
| `make test` | Go tests (`controlplane/`) and dashboard tests (Vitest) |
| `make lint` | Documentation-claims check, Compose validation, Dockerfile lint (hadolint, when Docker is available) |
| `make up` / `make down` / `make logs` | Start, stop and follow the mock-mode stack |
| `make seed` | Load demo sandboxes into the running stack |
| `make bench-dry-run` | Show what each benchmark would do, without touching any system |

## Measured results

The benchmark harness was run against a live two-gateway deployment in October 2026. Each run's raw CSV, JSON summary and chart is in [`bench/results/`](bench/results/); the verdicts below are the harness's own.

| Scenario | Result | Verdict |
|---|---|---|
| T1 provisioning latency (n = 30, sequential) | 27/30 succeeded. First HTTP 200 after p50 217 s, p95 229 s; by stage (p50): Nova server 20 s, guest boot until the health probe passes 145 s, gateway route sync 51 s. The 3 failures were gateway sync deadlines. | 3 failures |
| T2 concurrent provisioning | With `MAX_CONCURRENT_PROVISIONS=15`: 25/25 in bursts of 10 and 15. An earlier run with a lower limit: 23/33. No duplicate address in IPAM or Neutron in any burst. Pool exhaustion (on an isolated copy of the database) allocated every free address, then refused further allocations, and all leases were released afterwards. | Passed (final run) |
| T3 gateway failover | Keepalived stopped on `gw1`: traffic served by `gw2` after 1.1–1.4 s. HAProxy stopped on `gw1`: 5.6–6.5 s, bound by the health-check schedule deployed at the time. | Failed the 3 s target for the HAProxy-only case |
| T4 IP recycling | With a 2 s quarantine (n = 20): released addresses back in the free pool after p50 2.2 s, never reused by the same sandbox. With the default 60 s quarantine: held for 60 s as configured. | Passed (short phase) |
| T5 lease expiry and teardown | All 5 expiring sandboxes were torn down by the reaper 52–93 s after expiry. For 3 of them the harness did not observe the quarantine and reclaim steps, and 3 rows from earlier runs were stuck in `TEARDOWN_FAILED`. | Failed |
| T6 reload and rollback | Configuration syncs met the zero-dropped-requests target (1 connection error in 508 probe samples over the whole run); invalid configurations were rejected before commit. Rollback took 9.4–12.6 s including a 5 s health window, against a 1 s target. | Failed the rollback-time target |
| T7 isolation | Sandbox-to-sandbox and sandbox-to-management paths blocked; SSH on both gateways was reachable from the sandbox network (2 of 24 probes). | Failed (fix since added, not re-measured) |

What these numbers do and do not show, and what has changed since, is described in [Known limitations](#known-limitations) and the per-topic documents ([high availability](docs/high-availability.md), [routing](docs/routing.md), [IPAM](docs/ipam.md)).

## Known limitations

- **Gateway sync under provisioning bursts.** A route sync can exceed its deadline while many sandboxes are created back to back (T1). The provisioning request then fails at the `gateway_sync` step and its resources are cleaned up. Batching route updates into one commit is the planned fix.
- **Failover time depends on the failure.** When Keepalived stops, the VIP moves in about a second. When only HAProxy stops, detection follows the check schedule (`keepalived_check_interval`, `keepalived_check_fall`). The repository now ships a 1 s interval with `fall 1` and a negative weight; the October measurements used 2 s, `fall 2` and a positive weight, and the new settings have not been benchmarked yet.
- **WAN convergence after failover** depends on upstream equipment relearning the floating IP; one run took 22.4 s where another took 1.1 s. This is outside the gateways' control.
- **SSH on the sandbox interface (T7).** An Ansible task now binds `sshd` to the management address only, and `sg-gateway` opens port 22 only when `adminSshCidr` is set, and then only to that range. T7 has not been re-run since.
- **Single control-plane instance** with an embedded SQLite database. It is not in the data path, but provisioning and lifecycle operations stop while it is down. See [Architecture](docs/architecture.md#scope-and-single-points-of-failure).
- **Container images** are defined in the `Dockerfile` but only the mock-mode stack is exercised by the smoke test (`scripts/docker-smoke-test.sh`); the live image has not been exercised against a cloud from this repository's current state.

## Documentation

| Document | Contents |
|---|---|
| [Architecture](docs/architecture.md) | Components, request and provisioning flows, data model, design decisions |
| [Deployment](docs/deployment.md) | Docker Compose, native setup, live OpenStack deployment end to end |
| [API reference](docs/api.md) | Every HTTP endpoint, authentication, request and response formats |
| [Operations](docs/operations.md) | Day-2 runbook: failover, rollback, reconciliation, troubleshooting |
| [High availability](docs/high-availability.md) | VRRP design, health checks, failover measurements |
| [Routing](docs/routing.md) | HAProxy configuration, transactional deploys, rate limiting, TLS |
| [IPAM](docs/ipam.md) | Address states, quarantine, reaper, reconciliation |
| [Networking](docs/networking.md) | Subnets, addressing plan, security groups |
| [Security](docs/security.md) | Threat model, secrets handling, hardening |
| [Glossary](docs/glossary.md) | Terms used across the project |
| [Benchmarks](bench/README.md) | Running the harness and reading the results |

## Contributing and security

Contributions are welcome: see [CONTRIBUTING.md](CONTRIBUTING.md). Please report vulnerabilities privately as described in [SECURITY.md](SECURITY.md).

## License

FelCloud is released under the [MIT License](LICENSE).
