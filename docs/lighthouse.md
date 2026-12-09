# Lighthouse and transfer node

`fnl` runs on a stable public host. It waits for a provider to claim it, then
forwards control-plane TCP streams to that provider, allocates a public transfer
port, and runs a Nebula lighthouse instance for the enrolled network. It cannot
terminate or read the provider's control-plane TLS.

## Initialize

```bash
sudo install -d -m 0700 -o friendsnet -g friendsnet /var/lib/friendsnet/lighthouse/lh1
sudo -u friendsnet fnl init \
  --dir /var/lib/friendsnet/lighthouse/lh1 \
  --name lh1 \
  --public-host lh1.example.net \
  --claim-port 9443 \
  --transfer-start 20000 --transfer-end 20100 \
  --udp-port 4242
```

The command prints a single-use, one-hour claim URL containing the lighthouse's
claim TLS pin and code. Only the code hash is stored. Share the URL with the
provider administrator over a trusted channel.

## Run

```bash
fnl serve --dir /var/lib/friendsnet/lighthouse/lh1
```

Public listeners:

- claim/tunnel TCP `9443` (mutual TLS; providers connect outbound)
- transfer TCP range `20000-20100` (one port per provider)
- Nebula UDP `4242` (discovery; must be reachable by members)

The operator admin endpoint is loopback-only (`127.0.0.1:9444`).

## Approve a claim

While the provider runs `fnd lighthouse claim`, the lighthouse shows the pending
provider and control-plane fingerprint:

```bash
fnl claim ls
fnl claim accept claim_...
fnl claim reject claim_...
fnl status
```

On approval, the lighthouse allocates a transfer port, returns the endpoint and
public Nebula underlay, receives the signed Nebula certificate, CA bundle,
blocklist, and typed configuration over the tunnel, validates it, writes it
atomically, and starts the Nebula instance. Provider-supplied firewall rules are
rejected; the rendered firewall is default-deny with optional ICMP only.

If the provisioned configuration fails validation, the previous configuration
is kept and the error is returned to the provider.

The public listeners apply configurable limits: `claim_rate_limit` attempts per
`claim_rate_window_seconds`, `max_pending_claims`, and
`max_transfer_connections`. Set `nebula_stop_command` in the instance config so
revocation can stop the Nebula process:

```json
{
  "nebula_stop_command": "systemctl stop friendsnet-lighthouse-nebula@lh1"
}
```

## Persistence, renewal, and revocation

The provider association, transfer port, Nebula key, certificate, and
configuration persist across restarts. After enrollment the provider reconnects
with its control-plane identity; no new claim code is needed. Certificate
renewal and configuration updates arrive over the tunnel and use the same
hot-reload/restart rules as a host.

Either side can revoke. The lighthouse closes the transfer port, stops the
Nebula instance, and issues a new claim code. The provider removes the
registration, stops advertising the endpoint, and signals the lighthouse over
the tunnel when it is running:

```bash
fnl revoke                      # operator revocation
fnd lighthouse revoke --id lh_...   # provider revocation
```

## Multiple instances

Run one `fnl` instance per provider/network on a host, each with its own
directory, claim port, transfer range, and Nebula UDP port. One instance failing
does not affect another:

```bash
fnl init --dir /var/lib/friendsnet/lighthouse/lh2 --name lh2 \
  --public-host lh1.example.net --claim-port 9543 \
  --transfer-start 20200 --transfer-end 20250 --udp-port 4342
```

## Deployment

See `deploy/systemd/friendsnet-lighthouse@.service` and
`deploy/compose/lighthouse.yml`. Open the claim/tunnel TCP port, the transfer
TCP range, and the Nebula UDP port in the host firewall. Do not expose the admin
listener.

The Nebula process is owned by the deployment unit. Configure
`nebula_start_command` and `nebula_reload_command` in the instance config (for
example `systemctl restart friendsnet-lighthouse-nebula@lh1`) so provisioning
can start or reload it. `nebula -test` is run automatically when a `nebula`
binary is present; otherwise structural validation is performed.
