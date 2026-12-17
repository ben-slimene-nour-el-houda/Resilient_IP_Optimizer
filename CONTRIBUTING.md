# Contributing to FelCloud

Thank you for your interest in improving FelCloud. This guide explains how to set up a development environment, the checks a change must pass, and how to propose it.

## Development setup

You need Go 1.27 with a C compiler (for `go-sqlite3`), Node.js 22, and Python 3.10 or later. Docker is optional but convenient.

```bash
git clone https://github.com/ben-slimene-nour-el-houda/felcloud.git
cd felcloud
cp .env.example .env            # only needed for live mode

# Dashboard
(cd dashboard && npm ci)

# Control plane in mock mode, serving the dashboard
(cd dashboard && npm run build)
cd controlplane
ADMIN_TOKEN=dev-token-0123456789abcdef PROVISIONER=mock MOCK_GATEWAYS=true \
  DASHBOARD_DIR=../dashboard/dist go run . serve --port 8081
```

For dashboard work with hot reload, keep the control plane running and start `npm run dev` in `dashboard/` (it proxies `/api` to `http://localhost:8081`), or set `VITE_DEMO_MODE=true` to work without a backend.

Mock mode never contacts OpenStack or the gateways. Live mode does; never point a development build at infrastructure you do not own.

## Checks

Run these before opening a pull request. They are what reviewers will run.

| Area | Command (from the repository root unless noted) |
|---|---|
| Go formatting | `gofmt -l controlplane infra` prints nothing |
| Go static checks | `cd controlplane && go vet ./...` |
| Go tests | `cd controlplane && go test ./...` (about two minutes) |
| Dashboard | `cd dashboard && npm run typecheck && npm run lint && npm run format:check && npm test && npm run build` |
| Benchmark harness | `python -m pytest bench/tests/test_t2_concurrent_stress_unit.py` and `bash bench/run_all.sh --dry-run` |
| Ansible | `ansible-galaxy collection install -r ansible/requirements.yml`, then `ansible-playbook --syntax-check -i ansible/inventory/hosts.yml ansible/site.yml` (with `BASTION_IP` set) and `ansible-lint ansible/` |
| Compose | `docker compose config -q` |
| Documentation | `python3 scripts/check-claims.py` |

`make test` runs the Go and dashboard tests; `make lint` runs the documentation check, the Compose validation and hadolint.

Tests tagged `live` (`go test -tags live ./...`) talk to a real OpenStack project using your `.env`; they are not part of the normal test run.

## Making a change

1. Open an issue first for anything larger than a small fix, so the approach can be agreed before you invest time.
2. Create a branch from `main` (`feature/...`, `fix/...`, `docs/...`).
3. Keep each commit focused, with a message that explains why the change is needed, not only what it does.
4. Add or update tests with every behaviour change. Control plane changes should come with Go tests; API changes need the dashboard schema (`dashboard/src/api/contracts.ts`) and [`docs/api.md`](docs/api.md) updated in the same pull request.
5. Update the documentation that describes the behaviour you changed.
6. Open a pull request against `main` describing the change, how you tested it, and anything you could not test (for example, steps that need a live cloud).

## Guidelines

- **Honest data.** The API and dashboard must never present invented values as measurements. Simulated values belong in mock mode or demo mode only, and must be identifiable as such.
- **Benchmark claims.** Any performance figure in the documentation must point at a committed summary in `bench/results/raw/`. `scripts/check-claims.py` enforces part of this.
- **No secrets.** Never commit `.env`, keys, vault files or real addresses of your infrastructure. Use the placeholders and RFC 5737 documentation addresses already used in the repository.
- **Safety in the harness.** Benchmark code must fail closed: refuse to run without its safety gates, and only create or delete resources named `bench-*`.
- **Style.** `gofmt` for Go, Prettier and ESLint for the dashboard, and the existing structure of each package.

## Reporting bugs and security issues

Use GitHub issues for bugs, with steps to reproduce, expected and actual behaviour, and the mode (mock or live). Report security vulnerabilities privately as described in [SECURITY.md](SECURITY.md), not in a public issue.

By contributing, you agree that your contributions are licensed under the [MIT License](LICENSE).
