<div align="center">

# The Resilient IP Optimizer

**Highly available edge gateways, host-based routing and IP address management for OpenStack sandboxes**

[![Control plane: Go](https://img.shields.io/badge/control%20plane-Go%20%2B%20SQLite-00ADD8?logo=go&logoColor=white)](controlplane/)
[![Dashboard: React](https://img.shields.io/badge/dashboard-React%2019%20%2B%20Vite-61DAFB?logo=react&logoColor=white)](dashboard/)
[![Infrastructure: Pulumi](https://img.shields.io/badge/infra-Pulumi%20%2B%20Ansible-8A3391?logo=pulumi&logoColor=white)](infra/)
[![License: MIT](https://img.shields.io/badge/license-MIT-green.svg)](LICENSE)

[Features](#features) · [Architecture](#architecture) · [Quick start](#quick-start) · [Measured results](#measured-results) · [Documentation](#documentation) · [Contributing](CONTRIBUTING.md)

</div>

FelCloud gives short-lived sandbox VMs on OpenStack a public HTTP(S) address without a floating IP each. Two gateways share one virtual IP; HAProxy routes by `Host` header. A Go control plane provisions sandboxes, manages IPAM, syncs gateway config and reclaims expired leases.

## Features

- **One VIP, many tenants.** `<sandbox>.<routing-domain>` or a custom domain, over HTTP and HTTPS.
- **Active/passive gateways.** Keepalived (VRRP) moves the VIP from `gw1` to `gw2` on failure.
- **Lifecycle API.** `POST /api/sandboxes/provision` allocates, boots, probes and publishes; a reaper retries teardown.
- **IPAM with quarantine.** SQLite (WAL); released addresses wait 60 s (configurable) before reuse.
- **Validated deploys with rollback.** Standby first, then active, via the HAProxy Data Plane API (Ansible fallback).
- **Edge protections.** Rate limit (more than 100 requests in 10 s returns `429`), maintenance page, isolated security groups.
- **Operator console.** React dashboard at `/ui/`: sandboxes, routes, IPAM, gateways, logs, failover drills.
- **Mock mode.** Runs without any cloud (`PROVISIONER=mock`).
- **Reproducible benchmarks.** Python harness in `bench/`; raw results committed.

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

| Component | Path | Technology |
|---|---|---|
| Control plane | [`controlplane/`](controlplane/) | Go 1.27, SQLite, Gophercloud |
| Dashboard | [`dashboard/`](dashboard/) | React 19, TypeScript, Vite, TanStack Query, Zod |
| Infrastructure | [`infra/`](infra/) | Pulumi (Go), Heat |
| Gateway automation | [`ansible/`](ansible/) | HAProxy, Keepalived, TLS, Data Plane API |
| Benchmarks | [`bench/`](bench/) | Python |
| Tooling | [`scripts/`](scripts/), [`Dockerfile`](Dockerfile), [`docker-compose.yml`](docker-compose.yml), [`Makefile`](Makefile) | Bash, Docker |

The control plane is not in the data path: if it stops, gateways keep serving existing routes. Details: [Architecture](docs/architecture.md).

## Quick start

Docker Compose (mock mode, no cloud):

```bash
git clone https://github.com/ben-slimene-nour-el-houda/felcloud.git
cd felcloud
export ADMIN_TOKEN="$(openssl rand -hex 32)"     # at least 24 characters
docker compose up -d --build
docker compose --profile seed run --rm seed      # optional demo data
```

Open <http://localhost:8081/ui/> and sign in with `$ADMIN_TOKEN`.

Natively (Go 1.27, Node.js 22):

```bash
(cd dashboard && npm ci && npm run build)
cd controlplane
ADMIN_TOKEN="$(openssl rand -hex 32)" PROVISIONER=mock MOCK_GATEWAYS=true \
  DASHBOARD_DIR=../dashboard/dist IPAM_DB_PATH=./ipam.db \
  go run . serve --port 8081
```

Live OpenStack: [Deployment](docs/deployment.md). Configuration: [`.env.example`](.env.example).

| Command | What it does |
|---|---|
| `make test` | Go and dashboard tests |
| `make lint` | Claims check, Compose and Dockerfile lint |
| `make up` / `down` / `logs` | Run the mock-mode stack |
| `make seed` | Load demo sandboxes |
| `make bench-dry-run` | Preview benchmarks, touches nothing |

## Measured results

Live two-gateway deployment, October 2026. Raw data in [`bench/results/`](bench/results/); verdicts are the harness's own.

| Scenario | Result | Verdict |
|---|---|---|
| **T1** provisioning (n = 30) | 27/30 succeeded; p50 217 s, p95 229 s. Stages (p50): Nova 20 s, guest boot 145 s, gateway route sync 51 s. The 3 failures were gateway sync deadlines. | 3 failures |
| **T2** concurrency | With `MAX_CONCURRENT_PROVISIONS=15`: 25/25 in bursts of 10 and 15 (earlier, lower limit: 23/33). No duplicate address. Pool exhaustion refused cleanly; all leases released. | Passed (final run) |
| **T3** failover | Keepalived stopped: `gw2` serves after 1.1–1.4 s. HAProxy stopped: 5.6–6.5 s, bound by the health-check schedule deployed then. | Failed the 3 s target (HAProxy-only) |
| **T4** IP recycling | 2 s quarantine (n = 20): back in pool at p50 2.2 s, never reused by the same sandbox. Default 60 s: held for 60 s. | Passed (short phase) |
| **T5** lease expiry | 5 sandboxes torn down 52–93 s after expiry. For 3, quarantine and reclaim steps were not observed; 3 earlier rows stuck in `TEARDOWN_FAILED`. | Failed |
| **T6** reload and rollback | 1 connection error in 508 probe samples; invalid configs rejected before commit. Rollback 9.4–12.6 s including a 5 s health window, against a 1 s target. | Failed the rollback-time target |
| **T7** isolation | Sandbox-to-sandbox and sandbox-to-management blocked; gateway SSH reachable from sandbox network (2 of 24 probes). | Failed (fix since added, not re-measured) |

More context: [high availability](docs/high-availability.md), [routing](docs/routing.md), [IPAM](docs/ipam.md).

## Documentation

[Architecture](docs/architecture.md) · [Deployment](docs/deployment.md) · [API](docs/api.md) · [Operations](docs/operations.md) · [High availability](docs/high-availability.md) · [Routing](docs/routing.md) · [IPAM](docs/ipam.md) · [Networking](docs/networking.md) · [Security](docs/security.md) · [Glossary](docs/glossary.md) · [Benchmarks](bench/README.md)

## Contributing and security

See [CONTRIBUTING.md](CONTRIBUTING.md). Report vulnerabilities privately via [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE)
