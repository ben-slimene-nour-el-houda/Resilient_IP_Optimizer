# API reference

The control plane serves a JSON HTTP API, by default on port `8081` (`PORT`, or `serve --port`). Examples assume:

```bash
export API=http://localhost:8081
export AUTH="Authorization: Bearer $ADMIN_TOKEN"
```

## Conventions

- **Authentication.** Every endpoint requires `Authorization: Bearer <ADMIN_TOKEN>` except `GET /health`, `GET /api/config`, `GET /api/state` and the dashboard under `/ui/`. A missing or wrong token returns `401` with `WWW-Authenticate: Bearer`. `AUTH_DISABLED=true` turns authentication off and is meant for local development only.
- **Gateway events.** `POST /api/gateways/events` also accepts `EVENTS_TOKEN` as the bearer token, or no token from `GATEWAY_SUBNET` when `EVENTS_ALLOW_SUBNET=true`, so Keepalived notify scripts can report transitions.
- **Rate limiting.** State-changing requests (provisioning, teardown, extend, custom domain, lease operations, reconcile apply, gateway sync, rollback, failover and events) are limited per client address to `RATE_LIMIT_PER_MIN` (default 30) per minute. Beyond that: `429` with `Retry-After: 60`.
- **Request bodies** are JSON. Most handlers reject unknown fields with `400`.
- **Errors** are JSON objects with an `error` field; some include `code`, `step`, `reason` or measured `timings_ms`.
- **CORS** is off unless `CORS_ORIGIN` names exactly one allowed origin.
- **Gateway operations** (sync, rollback, failover) are serialised; a second one while another runs returns `409`.

## Health and configuration

| Method and path | Auth | Description |
|---|---|---|
| `GET /health` | none | Liveness: database reachability and reaper heartbeat. Returns `200` with `status: "UP"` when healthy. |
| `GET /api/config` | none | Routing domain, VIP, provisioner (`mock` or `openstack`), version. |
| `GET /api/state` | none | Aggregated state used by the dashboard's first paint. |
| `GET /api/health` | token | Detailed health for the dashboard (components and their status). |
| `GET /metrics` | token | Prometheus text format. |
| `GET /api/metrics` | token | Gateway counters, VIP owner and backend states as JSON. In live mode only probed values are reported; in mock mode the values are simulated. |

```bash
curl -s $API/health
# {"db":"OK","status":"UP","reaper_last_tick_unix":1797523714,...}
```

## Sandboxes

### Provision

`POST /api/sandboxes/provision` (also `POST /api/sandboxes`)

| Field | Type | Notes |
|---|---|---|
| `name`, `sandbox_id` or `team` | string | Sandbox name. Normalised to a lowercase DNS label (1–63 characters); a name that normalises to nothing is rejected with `400`. |
| `ttl` | integer, seconds | Lease length. Defaults to `DEFAULT_TTL_SECONDS` (14 400); values above `MAX_TTL_SECONDS` (86 400) are rejected. |
| `ttl_hours` | integer | Alternative to `ttl`. |
| `custom_domain` | string | Optional extra hostname routed to the sandbox. |

The request is synchronous: it returns once the sandbox answers through the gateways and its route is deployed, which on a real cloud takes minutes.

```bash
curl -s -X POST $API/api/sandboxes/provision -H "$AUTH" -H 'Content-Type: application/json' \
  -d '{"name":"team-delta","ttl_hours":1}'
```

```json
{
  "id": "team-delta",
  "sandbox_id": "team-delta",
  "fixed_ip": "10.20.30.5",
  "server_id": "…",
  "port_id": "…",
  "hostname": "team-delta.sandbox.example.com",
  "state": "ACTIVE",
  "status": "active",
  "created_at": "2026-12-17T15:51:10Z",
  "timings_ms": {"allocate": 1, "port": 11, "server_active": 22, "health": 0, "sync": 0, "total": 35}
}
```

| Status | Meaning |
|---|---|
| `201` | Created and routed. |
| `200` | A sandbox with this name already exists and is active; its current record is returned. |
| `400` | Invalid name or body. |
| `409` | A request for the same name is already in progress, or no address could be allocated (for example, the pool is exhausted). |
| `429` | Rate limit. |
| `502` / `504` | A step failed or timed out. The body names the `step` (`ip_conflict`, `port`, `server`, `health`, `gateway_sync`, …) and includes the timings measured so far. Created resources are cleaned up and the address is quarantined. |

### List, get, extend, custom domain, teardown

| Method and path | Description |
|---|---|
| `GET /api/sandboxes` | All sandboxes with status, address, expiry and remaining TTL. Supports `q`, `status`, `sort`, `page`, `page_size`. |
| `GET /api/sandboxes/{id}` | One sandbox. `404` if unknown. |
| `POST /api/sandboxes/extend` | `{"sandbox_id": "...", "extend_seconds": 3600}`. Extends the lease of an active sandbox by at least `MIN_EXTEND_SECONDS` (60) and at most `MAX_TTL_SECONDS` (86 400) seconds. |
| `POST /api/sandboxes/custom-domain` | `{"sandbox_id": "...", "custom_domain": "app.example.org"}`. Validates the FQDN, records it and redeploys the gateway configuration. |
| `DELETE /api/sandboxes/{id}` | Tear down: remove route, delete server and port, verify they are gone, quarantine the address. Returns the final state and per-step timings; long teardowns return a job (`job-teardown-{id}`). |
| `POST /api/sandboxes/{id}/teardown` | Same as `DELETE`. |
| `GET /api/jobs/{id}` | Status of a teardown job (`running`, `succeeded`, `failed`). Unknown IDs return `404`. |

## IPAM and leases

| Method and path | Description |
|---|---|
| `GET /api/ipam/stats` | Pool size, allocated, free and quarantined counts, quarantine length. |
| `GET /api/ipam/map` | One entry per address of the sandbox subnet with its state, for the pool map. |
| `GET /api/ipam/leases` | Paged lease list (`page`, `page_size`, `status`, `q`). |
| `GET /api/leases` | Raw `ip_allocations` rows across all subnets (alias `/ipam/leases`). |
| `POST /api/leases/allocate` | Low-level allocation: `{"name": "...", "ip_address": "optional", "ttl_seconds": 3600}`. |
| `POST /api/leases/release` | Release an address into quarantine: `{"sandbox_id": "..."}` or `{"ip_address": "..."}`. |
| `POST /api/leases/reclaim` | Return addresses whose quarantine has ended to the free pool now. |

The `/api/leases/*` mutating endpoints are also exposed under `/ipam/leases/*`.

## Routes and gateways

| Method and path | Description |
|---|---|
| `GET /api/routes` | One route per sandbox hostname and custom domain, with backend and health derived from the sandbox record. |
| `GET /api/gateways` | Both gateways with HAProxy and Keepalived state, VIP holder and addresses. |
| `GET /api/gateways/status` | Raw probe result for both gateways (cached for a few seconds). |
| `GET /api/gateways/dpa` | Data Plane API configuration version on each gateway. |
| `GET /api/gateways/logs?gateway=gw1&source=haproxy&limit=50` | Recent log lines collected from a gateway. |
| `GET /api/logs/haproxy?gateway=gw1`, `GET /api/logs/system?gateway=gw1` | Parsed HAProxy access log and Keepalived log entries. Empty when nothing was collected. |
| `GET /api/gateways/events`, `POST /api/gateways/events` | Gateway state-transition events; `POST` is used by the notify scripts. |
| `GET /api/gateways/generations` | Configuration generations and their status. |
| `GET /api/configurations` | Same data in the dashboard's format. |
| `POST /api/gateways/sync` | `{"dry_run": false}`. Render, validate and deploy the configuration to both gateways now. `502` with `reason` on failure. |
| `POST /api/gateways/rollback` | `{"target_generation": "optional"}`. Redeploy the previous (or named) committed generation. |
| `POST /api/gateways/failover` | `{"confirm": true, "mode": "keepalived" \| "haproxy-only"}`. Stop the chosen service on the VIP holder, measure how long until the other gateway serves `FAILOVER_PROBE_URL`, then restore it. Disruptive by design; `confirm` is mandatory. |
| `GET /api/gateways/drill-plan` | What a failover drill will do, for display before confirming. |

Example failover against the mock gateways:

```bash
curl -s -X POST $API/api/gateways/failover -H "$AUTH" -H 'Content-Type: application/json' \
  -d '{"confirm":true,"mode":"keepalived"}'
# {"success":true,"before":"gw1","after":"gw2","verified_by":"mock_check",...}
```

## Reconciliation, events and operations

| Method and path | Description |
|---|---|
| `GET /api/reconcile` | Compare the database with Neutron and Nova. Reports leases without a port, ports without a lease, IP mismatches, missing servers and orphan servers. Read-only. |
| `POST /api/reconcile/apply` | `{"actions": [{"type": "update_ip" \| "mark_failed" \| "mark_released", "sandbox_id": "..."}]}`. Applies chosen fixes from a report. |
| `POST /api/ipam/reconcile` | Dashboard shortcut for a reconciliation run. |
| `GET /api/events` | Audit events, newest first (`page`, `page_size`). |
| `GET /api/operations` | Recent gateway configuration operations. |
| `GET /api/benchmarks/suites`, `GET /api/benchmarks/runs` | Benchmark suites the dashboard can describe. The server stores no runs; committed results live in `bench/results/`. |

## Command-line interface

The same binary offers subcommands for scripting and recovery:

```text
felcloud-controlplane serve [--port <port>]
felcloud-controlplane init | list | reclaim
felcloud-controlplane allocate --name <team> [--ip <ip>] [--subnet <subnet>]
felcloud-controlplane add-team --name <team> [--ip <ip>] [--port <port>] [--skip-health-check]
felcloud-controlplane remove-team --name <team> [--cooldown <seconds>]
felcloud-controlplane teardown --name <team>
felcloud-controlplane sync [--dry-run]
felcloud-controlplane rollback
```
