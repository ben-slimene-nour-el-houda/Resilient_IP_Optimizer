# FelCloud Web Dashboard

The FelCloud dashboard is the operator console for the gateway pair, sandboxes, routes, IPAM, configuration generations and audit events. It is a React single-page application served by the control plane at `/ui/`.

## Quick Start with Docker (Recommended)

The dashboard is built into the FelCloud container image and served directly by the Go control plane under `/ui/`.

From the project root:

```bash
# 1. Start control plane with bundled dashboard
docker compose up -d

# 2. Access dashboard
# Navigate to http://localhost:8081/ui/
```

To run demo data:

```bash
docker compose --profile seed run --rm seed
```

---

## Architecture & Technology Stack

- **Framework:** [React 19](https://react.dev/) with TypeScript
- **Build Tool:** [Vite](https://vitejs.dev/) (base path `/ui/`)
- **Styling:** hand-written CSS (`src/styles/index.css`) with light and dark themes
- **Icons:** [Lucide React](https://lucide.dev/)
- **Data fetching:** TanStack Query with polling; every response is validated with Zod schemas (`src/api/contracts.ts`)
- **Testing:** [Vitest](https://vitest.dev/) with React Testing Library (40 unit and integration tests)
- **Linting and formatting:** ESLint, Prettier (`npm run lint`, `npm run format:check`)

## Views & Capabilities

1. **Dashboard Overview:** Live cluster health indicators, active sandbox counters, IP pool allocation distribution, and gateway VIP ownership telemetry.
2. **Sandboxes View:** Interactive creation form, TTL duration configuration, real-time lifecycle tracking (Accepted -> Provisioning -> Active), and teardown controls.
3. **IPAM Management:** Filterable table of all IPv4 leases across `FREE`, `ALLOCATED`, and `QUARANTINED` states with remaining quarantine cooldown timers.
4. **Gateways & Resilience:** Live telemetry for `gw1` and `gw2`, Keepalived VRRP role inspection, HAProxy uptime/metrics, and one-click manual failover triggers.
5. **Traffic & Routing:** Ingress route table, host-header mappings, and custom domain binding.
6. **Configuration & Rollback:** Versioned configuration generations, syntax diff viewer, 45-second health verification monitor, and atomic rollback triggers.
7. **Audit & Observability:** Live stream of control plane audit events, security group state transitions, and real-time HAProxy access logs.
8. **Benchmarks:** the committed benchmark runs (T1–T7) with their verdicts, percentiles and stage durations.

---

## Local Development & Testing (Native npm)

For frontend-only development with hot reload:

### 1. Installation

From the `dashboard/` directory:

```bash
npm install
```

### 2. Run Local Development Server

Starts Vite development server with proxy to `http://localhost:8081`:

```bash
npm run dev
```

Open `http://localhost:5173` in your browser.

### 3. Run Tests

Executes the comprehensive Vitest test suite:

```bash
npm test
```

### 4. Build Production Bundle

Generates optimized static assets in `dist/` with `/ui/` asset base:

```bash
npm run build
```

## Live, mock and demo modes

- **Live mode (default):** the dashboard calls the control plane API at `VITE_API_BASE_URL` (default `/api`, same origin as `/ui/`).
- **Mock mode (server side):** with `PROVISIONER=mock` and `MOCK_GATEWAYS=true`, the control plane simulates OpenStack and the gateways; the dashboard talks to it exactly as to a live deployment.
- **Demo mode (browser only):** with `VITE_DEMO_MODE=true` at build or dev time, the dashboard uses a built-in simulator and needs no backend. A permanent "demo data" banner is shown, and it never falls back to demo data after a failed live request.
