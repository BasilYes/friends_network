# Lighthouse and transfer node

`fnl` runs on a stable public host. It waits for a provider to claim it, then
becomes the network's host-facing control point: it authenticates devices,
serves provider-published encrypted state from a latest-only cache, relays
invitation acceptance over the provider's outbound tunnel, and runs a Nebula
lighthouse instance for the enrolled network. It never decrypts host state and
never sees a raw invite token.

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
- transfer TCP range `20000-20100` (one port per provider; hosts fetch state
  and enroll here)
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

## Host control path

Every transfer connection starts with a length-prefixed, Ed25519-signed
`HostAuth` preamble bound to the provider, network, lighthouse, device key,
purpose, timestamp, and nonce. The lighthouse rejects a missing, stale,
replayed, tampered, or wrong-audience preamble before serving anything.

A `state` request is served only when the provider has published a current entry
for that device key. The lighthouse returns the provider-signed, host-encrypted
envelope verbatim; it does not need the plaintext state. A missing, deleted, or
revoked entry is refused. The response is recorded as an observation (device
key, host ID, served revision, time) and reported to the provider.

An `enroll` request is admitted only when the presented invite hash was
published to this lighthouse and has not expired. While the provider tunnel is
connected, the lighthouse opens one provider stream, relays the opaque encrypted
acceptance, and returns the provider's encrypted reply. Concurrent enrollments
use independent streams. The lighthouse never parses the acceptance or stores
the token. While the provider is offline, enrollment is refused with
`unavailable` and the invite is not consumed.

The cache is latest-only: one entry per device key, one invite table, and the
latest observation per host. Updates are revisioned, validated against the
provider/network binding, and applied atomically. An older revision is ignored;
an equal revision with a different state ID rejects the whole update. The cache
survives a provider outage and a lighthouse restart.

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

The provider association, transfer port, Nebula key, certificate,
configuration, host cache, invite table, and latest observations persist across
restarts. After enrollment the provider reconnects with its control-plane
identity; no new claim code is needed. On every connection the provider sends a
full per-host resync, then deltas as state, renewals, invites, blocklists, and
endpoints change. Certificate renewal and configuration updates use the same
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

## Nebula process ownership

`fnl` resolves who runs Nebula at startup, in this order:

1. **Configured commands win.** If `nebula_start_command`,
   `nebula_reload_command`, or `nebula_stop_command` is set in `config.json`,
   `fnl` runs those commands and never starts its own child. systemd deployments
   use this path, for example:

   ```json
   {
     "nebula_start_command": "systemctl restart friendsnet-lighthouse-nebula@lh1",
     "nebula_reload_command": "systemctl reload-or-restart friendsnet-lighthouse-nebula@lh1",
     "nebula_stop_command": "systemctl stop friendsnet-lighthouse-nebula@lh1"
   }
   ```

2. **A running systemd init owns Nebula when no command is set.** `fnl` checks
   for `systemctl` in `PATH` and `/run/systemd/system`, starts no child, and
   logs a one-line warning that the deployment unit is responsible for Nebula.

3. **Otherwise `fnl` supervises Nebula itself.** This is the container path: no
   commands are configured and no systemd init runs. `fnl` starts
   `nebula -config <dir>/nebula/config.yml` as a child process only after
   `nebula -test` accepts the rendered configuration, sends `SIGHUP` when a
   provider publishes an update, and stops the child with `SIGTERM` (escalating
   to `SIGKILL` after a timeout) on revocation and shutdown. An unexpected exit
   is restarted with a 1-second doubling backoff capped at 30 seconds, reset
   after a stable run. The child inherits `fnl`'s stdout and stderr.

`nebula -test` runs automatically when a `nebula` binary is present; otherwise
structural validation is performed. The final `nebula/config.yml` is written
atomically, so a running child always reads a complete file.

## Deployment

See `deploy/systemd/friendsnet-lighthouse@.service` and
`docs/lighthouse-docker.md` for the container bundle. Open the claim/tunnel TCP
port, the transfer TCP range, and the Nebula UDP port in the host firewall. Do
not expose the admin listener.
