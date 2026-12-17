<div align="center">

#  The Resilient IP Optimizer

**Highly available edge gateways, host-based routing and IP address management for OpenStack sandboxes**

[![Go](https://img.shields.io/badge/control%20plane-Go%20%2B%20SQLite-00ADD8?style=for-the-badge&logo=go&logoColor=white)](controlplane/)
[![React](https://img.shields.io/badge/dashboard-React%2019%20%2B%20Vite-61DAFB?style=for-the-badge&logo=react&logoColor=black)](dashboard/)
[![Pulumi](https://img.shields.io/badge/infra-Pulumi%20%2B%20Ansible-8A3391?style=for-the-badge&logo=pulumi&logoColor=white)](infra/)
[![MIT](https://img.shields.io/badge/license-MIT-22c55e?style=for-the-badge)](LICENSE)

[**Features**](#-features) &nbsp;•&nbsp; [**Architecture**](#-architecture) &nbsp;•&nbsp; [**Quick start**](#-quick-start) &nbsp;•&nbsp; [**Validation**](#-live-validation) &nbsp;•&nbsp; [**Docs**](#-documentation) &nbsp;•&nbsp; [**Contributing**](CONTRIBUTING.md)

</div>

<br>

> FelCloud gives short-lived sandbox VMs on OpenStack a public HTTP(S) address without a floating IP each. Two gateways share one virtual IP; HAProxy routes by `Host` header. A Go control plane provisions sandboxes, manages IPAM, syncs gateway config and reclaims expired leases.

## ✨ Features

| | | |
|---|---|---|
| 🌐 **One VIP, many tenants**<br><sub>`<sandbox>.<routing-domain>` or a custom domain, over HTTP and HTTPS.</sub> | 🔀 **Active/passive gateways**<br><sub>Keepalived (VRRP) moves the VIP from `gw1` to `gw2` on failure.</sub> |  **Lifecycle API**<br><sub>`POST /api/sandboxes/provision` allocates, boots, probes and publishes; a reaper retries teardown.</sub> |
| 🗂️ **IPAM with quarantine**<br><sub>SQLite (WAL); released addresses wait 60 s (configurable) before reuse.</sub> | ⏪ **Validated deploys with rollback**<br><sub>Standby first, then active, via the HAProxy Data Plane API (Ansible fallback).</sub> | 🛡️ **Edge protections**<br><sub>Rate limit (more than 100 requests in 10 s returns `429`), maintenance page, isolated security groups.</sub> |
| 🖥️ **Operator console**<br><sub>React dashboard at `/ui/`: sandboxes, routes, IPAM, gateways, logs, failover drills.</sub> | 🎭 **Mock mode**<br><sub>Runs without any cloud (`PROVISIONER=mock`).</sub> | 📊 **Reproducible benchmarks**<br><sub>Python harness in `bench/`; raw results committed.</sub> |

## 🏗️ Architecture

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
|:---|:---|:---|
| 🧠 Control plane | [`controlplane/`](controlplane/) | Go 1.27, SQLite, Gophercloud |
| 🖥️ Dashboard | [`dashboard/`](dashboard/) | React 19, TypeScript, Vite, TanStack Query, Zod |
| ☁️ Infrastructure | [`infra/`](infra/) | Pulumi (Go), Heat |
| ⚙️ Gateway automation | [`ansible/`](ansible/) | HAProxy, Keepalived, TLS, Data Plane API |
| 📈 Benchmarks | [`bench/`](bench/) | Python |
| 🧰 Tooling | [`scripts/`](scripts/), [`Dockerfile`](Dockerfile), [`docker-compose.yml`](docker-compose.yml), [`Makefile`](Makefile) | Bash, Docker |

> The control plane is not in the data path: if it stops, gateways keep serving existing routes. Details: [Architecture](docs/architecture.md).

##  Quick start

**Docker Compose** (mock mode, no cloud):

```bash
git clone https://github.com/ben-slimene-nour-el-houda/felcloud.git
cd felcloud
export ADMIN_TOKEN="$(openssl rand -hex 32)"     # at least 24 characters
docker compose up -d --build
docker compose --profile seed run --rm seed      # optional demo data
```

Open **<http://localhost:8081/ui/>** and sign in with `$ADMIN_TOKEN`.

<details>
<summary><b>Run natively</b> (Go 1.27, Node.js 22)</summary>

```bash
(cd dashboard && npm ci && npm run build)
cd controlplane
ADMIN_TOKEN="$(openssl rand -hex 32)" PROVISIONER=mock MOCK_GATEWAYS=true \
  DASHBOARD_DIR=../dashboard/dist IPAM_DB_PATH=./ipam.db \
  go run . serve --port 8081
```

</details>

<details>
<summary><b>Make targets</b></summary>

| Command | What it does |
|:---|:---|
| `make test` | Go and dashboard tests |
| `make lint` | Claims check, Compose and Dockerfile lint |
| `make up` / `down` / `logs` | Run the mock-mode stack |
| `make seed` | Load demo sandboxes |
| `make bench-dry-run` | Preview benchmarks, touches nothing |

</details>

Live OpenStack: [Deployment](docs/deployment.md) · Configuration: [`.env.example`](.env.example)

## 🧪 Live validation

Seven scenarios run against a live two-gateway deployment in October 2026. Raw results in [`bench/results/`](bench/results/).

| | Test | What it checks |
|:-:|:---|:---|
| ⏱️ | **T1** Provisioning | Sequential sandbox creation (n = 30) |
| ⚡ | **T2** Concurrency | Parallel provisioning, address uniqueness |
| 🔁 | **T3** Failover | VIP moves to `gw2` when `gw1` fails |
| ♻️ | **T4** IP recycling | Quarantine before an address is reused |
| ⏳ | **T5** Lease expiry | Reaper tears down expired sandboxes |
| ⏪ | **T6** Reload and rollback | No dropped requests, invalid configs rejected |
| 🔒 | **T7** Isolation | Sandbox paths blocked |

More context: [high availability](docs/high-availability.md) · [routing](docs/routing.md) · [IPAM](docs/ipam.md)

## 📚 Documentation

| | | |
|:---|:---|:---|
| [Architecture](docs/architecture.md) | [Deployment](docs/deployment.md) | [API](docs/api.md) |
| [Operations](docs/operations.md) | [High availability](docs/high-availability.md) | [Routing](docs/routing.md) |
| [IPAM](docs/ipam.md) | [Networking](docs/networking.md) | [Security](docs/security.md) |
| [Glossary](docs/glossary.md) | [Benchmarks](bench/README.md) | |

## 🤝 Contributing and security

See [CONTRIBUTING.md](CONTRIBUTING.md). Report vulnerabilities privately via [SECURITY.md](SECURITY.md).

<div align="center">

**[MIT License](LICENSE)**

</div>
