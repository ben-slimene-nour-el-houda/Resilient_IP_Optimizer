# Traffic Routing & Proxy Architecture

Each edge gateway runs HAProxy (the distribution package installed by the `haproxy` Ansible role). HAProxy terminates client connections on the VIP, routes them to sandboxes by `Host` header, terminates TLS and applies rate limiting. The control plane generates the complete `haproxy.cfg` from its database (`controlplane/gateway_sync.go`) and deploys the same configuration to both gateways.

## 1. Dynamic Host-Header Routing

Requests reach the VIP on port 80 (HTTP) or 443 (HTTPS). HAProxy matches the `Host` header against one ACL per sandbox (`<name>.<ROUTING_DOMAIN>`, plus the custom domain if one is bound) and forwards to that sandbox's backend on port 80. Unknown hosts go to `default_maintenance`, which returns a `503` page that refreshes every 5 seconds.

### Generated configuration (excerpt)

```haproxy
frontend health_check
    bind 127.0.0.1:9000
    monitor-uri /healthz                     # used by the Keepalived health script

frontend http_front
    bind *:80
    mode http
    http-response set-header X-Gateway-ID gw1
    # Per-client rate limiting: more than 100 requests in 10 s returns 429
    stick-table type ip size 100k expire 1m store http_req_rate(10s)
    http-request track-sc0 src
    http-request deny deny_status 429 if { sc_http_req_rate(0) gt 100 }
    acl is_team-alpha hdr(host) -i team-alpha.sandbox.example.com
    acl is_team-alpha_custom hdr(host) -i app.alpha.sandbox.example.com
    use_backend team-alpha_backend if is_team-alpha || is_team-alpha_custom
    default_backend default_maintenance

frontend https_front
    bind *:443 ssl crt /etc/haproxy/certs/felcloud-gateway.pem alpn h2,http/1.1
    # same rate limit and ACLs as http_front

backend team-alpha_backend
    mode http
    balance roundrobin
    server team-alpha_srv 10.20.30.2:80 check inter 2000 rise 2 fall 3

backend default_maintenance
    mode http
    http-request return status 503 content-type "text/html" lf-string "..."
```

The `X-Gateway-ID` header tells clients and the failover measurement which gateway answered.

## 2. Deployment and reload

Every change (new sandbox, teardown, custom domain, manual sync) renders a new configuration generation and deploys it to the **standby gateway first, then the active one**:

1. **Data Plane API (default).** For each gateway, the control plane reads the current configuration version, posts the complete configuration with `only_validate=true`, and, if HAProxy accepts it, posts it again to apply it (`POST /v3/services/haproxy/configuration/raw`). A version conflict is retried once.
2. **Ansible fallback.** If the Data Plane API fails, or `GATEWAY_DEPLOY_METHOD=ansible` is set, `ansible/haproxy-transaction.yml` stages the candidate file, validates it with `haproxy -c`, backs up the current file, swaps it in and reloads HAProxy, standby first.

HAProxy reloads by starting a new process that takes over the listening sockets from the old one (`expose-fd listeners` on the admin socket), so established connections are not cut. In the T6 benchmark, configuration syncs met the zero-dropped-requests target.

## 3. Automated Configuration Rollback

To prevent service outages caused by bad configurations, the control plane enforces an automated rollback engine:

```mermaid
graph TD
    Start[New Routing Generation Generated] --> Backup[Snapshot Current SQLite Config Generation]
    Backup --> Deploy[Push Config to Gateways via Data Plane API]
    Deploy --> Verify[Initiate 45-Second Health Verification Window]
    
    Verify --> Check{Are Gateways UP<br/>and VIP Responding?}
    Check -->|Yes - All Probes Healthy| Commit[Mark Generation as COMMITTED]
    Check -->|No - Error Detected / Timeout| Rollback[Revert Gateways to Last COMMITTED Snapshot]
    Rollback --> Alert[Log Rollback Event & Alert Operators]
```

- **Health Window:** Configurable via `HEALTH_REGRESSION_WINDOW_SECONDS` (default: 45 seconds).
- **Automated Rollback Latency:** If health checks fail or HAProxy reports an unrecoverable error, the previous valid configuration is pushed immediately. In benchmark [`t6_reload_rollback_20261019T142508Z`](../bench/results/raw/t6_reload_rollback_20261019T142508Z_summary.json), zero request drops occurred during reloads (`zero_sync_prober_drops: true`). The raw configuration redeployment duration is measured separately from the mandatory post-rollback health soak window.

## 4. Rate Limiting (HTTP 429)

To protect tenant sandboxes from denial-of-service attempts and abusive traffic spikes:
- Gateways track request rates per client IP in a shared HAProxy in-memory stick-table.
- If an IP exceeds 100 requests per 10-second sliding window, HAProxy immediately rejects subsequent requests with HTTP `429 Too Many Requests`.
- Verified in benchmark and operator tests using [`scripts/burst-rate-limit.sh`](../scripts/burst-rate-limit.sh).

## 5. TLS Termination & Custom Domains

- **Certificate.** HTTPS terminates on the gateways with `/etc/haproxy/certs/felcloud-gateway.pem`. The `haproxy` role creates a self-signed certificate if none exists; [`scripts/setup-ssl.sh`](../scripts/setup-ssl.sh) obtains a wildcard certificate for the routing domain with a DNS challenge, and [`scripts/renew-ssl.sh`](../scripts/renew-ssl.sh) renews and reloads it. HTTP/2 is offered through ALPN.
- **Custom domains.** `POST /api/sandboxes/custom-domain` binds an extra hostname to an active sandbox. The control plane validates the FQDN, adds a `Host` ACL for it on both frontends and redeploys the configuration. The domain's DNS record must point at the VIP's public address, and HTTPS for it needs a certificate that covers it.
