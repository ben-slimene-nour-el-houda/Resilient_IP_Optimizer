# FelCloud Benchmark & Verification Suite

This directory contains the benchmark harness that measures FelCloud on a live deployment: provisioning latency, concurrency, gateway failover, address recycling, lease expiry, configuration reload and rollback, and tenant isolation. Every scenario refuses to run unless its safety gates are configured, only touches resources named `bench-*`, and writes raw data, a JSON summary and a chart.

## Running Benchmarks via Docker (Recommended)

The benchmark harness is packaged as a standalone container target (`bench`) in [Dockerfile](../Dockerfile) and configured under the `bench` profile in [docker-compose.yml](../docker-compose.yml).

### 1. Dry-Run Verification (Safe, Zero-Cloud Mode)
Runs all benchmark preflight checks and scenario declarations without issuing network mutations:
```bash
docker compose --profile bench run --rm bench
```

### 2. Output & Plots
Results, summaries, and charts are mapped directly to your host at `./bench/results`:
- Raw metrics: `bench/results/raw/<test_id>.csv`
- Machine-readable summary: `bench/results/raw/<test_id>_summary.json`
- Plots: `bench/results/charts/<test_id>.png`

---

## Suite Overview

The harness is written in Python 3 with `httpx`, `aiohttp` and `matplotlib` (`pytest` for its unit tests):
- **Fail-Closed Safety Gates:** Every test validates cloud preflight conditions (safety prefixes, quota headroom, gateway accessibility) before executing actions.
- **Strict Evidence Collection:** Every test writes structured raw execution logs (`bench/results/raw/<test_id>.csv`), machine-readable summaries (`<test_id>_summary.json`), and visual charts (`bench/results/charts/<test_id>.png`).
- Published canonical runs are cataloged in [`bench/results/README.md`](results/README.md).

## Benchmark Test Matrix (T1–T7)

Results of the committed runs (October 2026, two gateways, OpenStack). The verdict is the harness's own, against the target shown.

| Test | Scenario | Target | Measured | Verdict |
|---|---|---|---|---|
| **T1** | Provisioning latency | p95 < 60 s | 27/30 succeeded; first HTTP 200 p50 217.1 s, p95 228.9 s. Stage p50: Nova server 19.9 s, guest boot until the health probe passes 145.2 s, gateway sync 51.0 s. 3 failures: gateway sync deadline ([`133258Z`](results/raw/t1_provisioning_20261018T133258Z_summary.json)). Smoke run: 1/1 in 178.1 s ([`175400Z`](results/raw/t1_provisioning_20261018T175400Z_summary.json)). | Target not met |
| **T2** | Concurrent provisioning | 100 % success at 10+ concurrent | `MAX_CONCURRENT_PROVISIONS=15`: 10/10 and 15/15, p50 204.5 s and 243.4 s ([`211200Z`](results/raw/t2_concurrent_20261018T211200Z_summary.json)). Lower limit: 3/3, 4/5, 8/10, 8/15 ([`201509Z`](results/raw/t2_concurrent_20261018T201509Z_summary.json)). No duplicate address in IPAM or Neutron in any burst; pool exhaustion on an isolated database copy refused allocation once the pool was full and released every lease. | Met with `MAX_CONCURRENT_PROVISIONS=15` |
| **T3** | Gateway failover | < 3 s | Keepalived stopped: 1.13 s WAN / 1.25 s bastion ([`174949Z`](results/raw/t3_failover_20261019T174949Z_summary.json)); 1.36 s bastion but 22.4 s WAN ([`145556Z`](results/raw/t3_failover_20261019T145556Z_summary.json)). HAProxy stopped: 5.6–6.5 s, or no failover with the positive check weight used in the earlier run. | Failed (HAProxy-only case) |
| **T4** | IP recycling | Released address free again < 5 s (short quarantine) | Short phase: 20/20 back in the free pool after p50 2.2 s, never reused by the same sandbox ([`215336Z`](results/raw/t4_ip_recycling_20261018T215336Z_summary.json)). Default phase held addresses for the configured 60 s. | Met (short phase) |
| **T5** | Lease expiry and teardown | All expired sandboxes torn down and reclaimed | 5/5 expired sandboxes torn down by the reaper 52–93 s after expiry; the harness saw quarantine and reclaim for 2 of them; 3 rows from earlier runs were stuck in `TEARDOWN_FAILED` ([`123746Z`](results/raw/t5_lease_expiry_20261019T123746Z_summary.json)). | Failed |
| **T6** | Reload and rollback | 0 dropped requests; rollback < 1 s | Syncs met the zero-drops target; invalid configurations rejected before commit; rollbacks took 9.4 s ([`142508Z`](results/raw/t6_reload_rollback_20261019T142508Z_summary.json)) and 12.6 s p50 ([`142804Z`](results/raw/t6_reload_rollback_20261019T142804Z_summary.json)), including a 5 s health window. | Failed (rollback time) |
| **T7** | Tenant isolation | 0 forbidden connections | Sandbox-to-sandbox and sandbox-to-management blocked; SSH (22) on both gateways reachable from the sandbox network: 2 of 24 probes ([`133840Z`](results/raw/t7_isolation_20261019T133840Z_summary.json)). `sshd` has since been bound to the management address; not yet re-measured. | Failed |

---

## Native Execution (Alternative)

### 1. Prerequisites & Virtual Environment
```bash
python3 -m venv .venv
source .venv/bin/activate
pip install -r bench/requirements.txt
```

### 2. Dry-Run Verification (Safe Mode)
```bash
bash bench/run_all.sh --dry-run
```

### 3. Running Individual Tests Against a Live Cluster
To execute an individual test against a configured live environment:
```bash
# Set required runtime gates
export ADMIN_TOKEN="your-admin-token"
export PUBLIC_VIP_IP="203.0.113.119"
export ROUTING_DOMAIN="sandbox.example.com"
export DPA_PASS="your-dpa-password"
export BENCH_PRIMARY_HOST="10.20.10.24"
export BENCH_STANDBY_HOST="10.20.10.164"
export BENCH_BASTION_HOST="203.0.113.10"
export SSH_KEY_PATH="ansible/.ssh/id_rsa_felcloud"

# Run T1 in smoke mode (1 iteration)
python3 bench/tests/t1_provisioning_latency.py --smoke
```
