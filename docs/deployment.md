# Deployment

FelCloud runs in two modes:

- **Mock mode** (`PROVISIONER=mock`, `MOCK_GATEWAYS=true`): the control plane simulates OpenStack and the gateways. Use it to develop, demo the dashboard or try the API. Nothing outside the process is touched.
- **Live mode** (`PROVISIONER=openstack`): the control plane creates real Nova servers and Neutron ports and configures real gateways. This needs the infrastructure from `infra/` and the gateway configuration from `ansible/`.

## 1. Requirements

| Tool | Version | Needed for |
|---|---|---|
| Docker with Compose v2 | recent | Container deployment |
| Go | 1.27 (see `go.work`) | Building the control plane natively, Pulumi program |
| C toolchain (gcc) | any | `go-sqlite3` uses cgo |
| Node.js and npm | 22 | Building the dashboard |
| Python | 3.10+ | Benchmarks, inventory generator |
| Ansible (`ansible-core`) | recent (checked with 2.22) | Gateway configuration (plus the `ansible.posix` collection) |
| Pulumi CLI | 3.x | Creating the OpenStack infrastructure |
| OpenStack project | — | Live mode: Nova, Neutron, a public network, quota for 3 VMs plus sandboxes |

## 2. Docker Compose

The [`Dockerfile`](../Dockerfile) has these targets:

| Target | Contents |
|---|---|
| `runtime-mock` (default) | Control plane and dashboard, `PROVISIONER=mock`, `MOCK_GATEWAYS=true` |
| `runtime-live` | The same plus `ansible-core`, `openssh-client` and the `ansible.posix` collection, `PROVISIONER=openstack` |
| `bench` | Python 3.12 with the benchmark harness; runs `bench/run_all.sh --dry-run` by default |

All runtime containers run as UID/GID `10001`, with a read-only root filesystem, a `/tmp` tmpfs and `no-new-privileges`; the mock service also drops all capabilities. The API is published on `127.0.0.1:8081` only. The SQLite database is kept in the `felcloud-data` volume at `/data/ipam.db`.

| Profile | Command | Service |
|---|---|---|
| default | `docker compose up -d` | `controlplane` (mock) |
| `seed` | `docker compose --profile seed run --rm seed` | Creates `team-alpha`, `team-beta`, `team-gamma` and a custom domain |
| `live` | `docker compose --profile live up -d controlplane-live` | Live control plane |
| `bench` | `docker compose --profile bench run --rm bench` | Benchmark dry run against the mock control plane |

### Mock mode

```bash
export ADMIN_TOKEN="$(openssl rand -hex 32)"
docker compose up -d --build
curl -sf http://localhost:8081/health
docker compose --profile seed run --rm seed      # optional demo data
```

Open <http://localhost:8081/ui/>. Without `ADMIN_TOKEN` the mock service falls back to a fixed development token defined in `docker-compose.yml`; always set your own outside a local machine. `docker compose down` keeps the database, `docker compose down -v` deletes it. `scripts/docker-smoke-test.sh` builds the image, starts the stack, seeds it and checks health, the UI, the API and persistence.

### Live mode in a container

1. Complete sections 4 and 5 below (infrastructure and gateways) first.
2. `cp .env.example .env` and fill in the OpenStack, sandbox, `BASTION_IP`, `DPA_PASS`, `ROUTING_DOMAIN` and `FAILOVER_PROBE_URL` values.
3. Put the Ansible Vault password in `secrets/vault_pass` (mode `600`). The SSH key generated in section 5 stays in `ansible/.ssh/`; Compose mounts both read-only and they are excluded from the image by `.dockerignore`.
4. `docker compose --profile live up -d controlplane-live`.

## 3. Native setup (mock mode)

```bash
# Dashboard
cd dashboard && npm ci && npm run build && cd ..

# Control plane
cd controlplane
export ADMIN_TOKEN="$(openssl rand -hex 32)"
PROVISIONER=mock MOCK_GATEWAYS=true DASHBOARD_DIR=../dashboard/dist IPAM_DB_PATH=./ipam.db \
  go run . serve --port 8081
```

For frontend work with hot reload, run the control plane as above and `npm run dev` in `dashboard/` (Vite proxies `/api` to `VITE_DEV_PROXY_TARGET`, default `http://localhost:8081`). Set `VITE_DEMO_MODE=true` to run the dashboard against its built-in simulator with no backend at all.

## 4. Infrastructure (Pulumi)

The Pulumi program in [`infra/`](../infra/) creates, in one OpenStack project:

- networks and subnets: management `10.20.10.0/24`, edge `10.20.20.0/24`, sandbox `10.20.30.0/24`, and a router to the external network;
- the VIP port `10.20.20.246` and allowed-address pairs for it on both gateway edge ports;
- security groups `sg-gateway`, `sg-sandbox`, `sg-management` and the control-plane group (see [Networking](networking.md) and [Security](security.md));
- an anti-affinity server group, `gw1`, `gw2`, the bastion, and two example sandboxes (`team1`, `team2`).

```bash
cd infra
pulumi stack init dev            # or select an existing stack
# Edit Pulumi.dev.yaml: openstack:cloud and region, imageId, externalNetworkId,
# flavors, keypairName, availabilityZone, adminSshCidr (never 0.0.0.0/0)
pulumi up
```

OpenStack credentials come from `clouds.yaml` (`openstack:cloud`) or the usual `OS_*` variables. A floating IP must then be associated with the VIP port (and one with the bastion), for example with `openstack floating ip set --port <vip-port> <floating-ip>`. Point a wildcard DNS record `*.<ROUTING_DOMAIN>` at the VIP's floating IP (`scripts/designate-dns-sync.sh` can do this in Designate).

## 5. Gateways (Ansible)

```bash
cd ansible
ansible-galaxy collection install -r requirements.yml
python3 inventory/generate_inventory.py        # reads the Pulumi stack outputs; writes the inventory and ansible/.ssh/id_rsa_felcloud
cp group_vars/gateways/vault.yml.example group_vars/gateways/vault.yml
# Set vault_haproxy_dpa_pass (12+ characters) and keepalived_auth_pass (1-8 characters), then:
ansible-vault encrypt group_vars/gateways/vault.yml
echo 'your-vault-password' > .vault_pass && chmod 600 .vault_pass
export BASTION_IP=<bastion floating IP> ROUTING_DOMAIN=<your domain>
ansible-playbook -i inventory/hosts.yml site.yml
```

The playbook runs one gateway at a time. It installs HAProxy and Keepalived from the distribution, the HAProxy Data Plane API 2.9.4, a self-signed TLS certificate (replace it with `scripts/setup-ssl.sh`), the Keepalived health and notify scripts, and binds `sshd` to the management address. The `haproxy` and `keepalived` roles stop with a clear message if the vault secrets are missing or still set to the placeholder.

## 6. Control plane (live mode, native)

Run the control plane on a host in the management network (the Data Plane API only accepts the control-plane address configured as `controlPlaneCidr`):

```bash
cp .env.example .env    # fill in every value marked replace-…
set -a && . ./.env && set +a
cd controlplane && go build -o felcloud-controlplane . && ./felcloud-controlplane serve --port 8081
```

Check that both gateways are reachable and the VIP holder is known:

```bash
curl -s -H "Authorization: Bearer $ADMIN_TOKEN" http://localhost:8081/api/gateways/status
```

Then provision a first sandbox (`scripts/provision-sandbox.sh team-demo`) and open `http://team-demo.<ROUTING_DOMAIN>/`.

## 7. Configuration reference

Every variable is listed, with its default, in [`.env.example`](../.env.example). The most important ones:

| Variable | Default | Purpose |
|---|---|---|
| `ADMIN_TOKEN` | — (required) | API bearer token, 24+ characters |
| `PROVISIONER` | `openstack` | `openstack` or `mock` |
| `ROUTING_DOMAIN` | `sandbox.example.com` | Sandboxes are routed as `<name>.<ROUTING_DOMAIN>` |
| `VIP_ADDRESS` | `10.20.20.246` | Gateway virtual IP |
| `IPAM_DB_PATH` | `ipam.db` or `ipam/ipam.db` next to the binary | SQLite database |
| `IP_QUARANTINE_SECONDS` | `60` | Cooldown before a released address is reused |
| `DEFAULT_TTL_SECONDS` / `MAX_TTL_SECONDS` | `14400` / `86400` | Sandbox lease length |
| `MAX_CONCURRENT_PROVISIONS` | `8` | Parallel provisioning limit |
| `GATEWAY_DEPLOY_METHOD` | Data Plane API first | Set to `ansible` to always use the transaction playbook |
| `HEALTH_REGRESSION_WINDOW_SECONDS` | `45` | Health watch after each deploy before it is kept |
| `HEALTH_PROBE_MODE` | `gateway-ssh` | How new sandboxes are probed: `gateway-ssh`, `direct` or `skip` |
| `BASTION_IP` | — | SSH jump host for Ansible and health probes; direct access when unset |
| `DPA_USER` / `DPA_PASS` | `admin` / — | Data Plane API credentials |
