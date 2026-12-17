# Security policy

## Supported versions

FelCloud has no versioned releases yet. Security fixes are made on the `main` branch.

## Reporting a vulnerability

Please do not report security vulnerabilities in public issues or pull requests.

Use GitHub's private vulnerability reporting for this repository (**Security** tab → **Report a vulnerability**). Include:

- the component (control plane, dashboard, Ansible roles, infrastructure, benchmark harness);
- the version or commit you tested;
- steps to reproduce, and the impact you expect;
- whether the issue affects mock mode, live mode, or both.

You should receive an acknowledgement within a week. Please allow time for a fix before any public disclosure; the advisory will credit you unless you prefer otherwise.

## Scope

In scope: authentication and authorisation of the control-plane API, injection into generated HAProxy or Keepalived configuration, tenant isolation (security groups, routing), handling of secrets, and the container images built from this repository.

Out of scope: vulnerabilities in third-party software (HAProxy, Keepalived, OpenStack, dependencies) unless FelCloud's use of it creates the problem, and findings that require an attacker who already holds the admin token or root on a gateway.

## Deployment guidance

- Set a random `ADMIN_TOKEN` of at least 24 characters (`openssl rand -hex 32`); never use `AUTH_DISABLED=true` outside local development, and do not rely on the development fallback token in `docker-compose.yml`.
- Keep the control-plane API on a private network or behind a TLS-terminating reverse proxy; it serves plain HTTP. Docker Compose publishes it on `127.0.0.1` only.
- Store gateway secrets in an Ansible Vault (`vault.yml`) and keep `.vault_pass`, `secrets/` and `ansible/.ssh/` out of version control (they are in `.gitignore` and `.dockerignore`).
- Restrict `adminSshCidr` to your administrators' addresses; never `0.0.0.0/0`.
- Replace the self-signed gateway certificate with a trusted one (`scripts/setup-ssl.sh`).
- The HAProxy Data Plane API listens on plain HTTP with basic authentication; the `sg-management` security group must keep it reachable from the control-plane address only.

## Known history

Earlier commits in this repository's history contain development tokens and a Data Plane API password that were used in a test environment. They are not used by the current code, and any deployment should generate its own secrets. If you operated an environment with those values, rotate them.
