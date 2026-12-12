# Deployment

## Shapes

1. **Private provider at home** — `fnd` on a home server or laptop behind NAT.
   It binds only the admin API to loopback, makes outbound mTLS connections to
   lighthouses, and needs no public DNS, TLS terminator, Caddy, or inbound port.
2. **Public lighthouse** — `fnl` on a VPS with a stable address. It listens for
   provider claims/tunnels, allocates one public transfer TCP port per provider,
   and runs a Nebula lighthouse per enrolled provider/network.
3. **Combined host** — both binaries may run on one public VPS, but the default
   and cheapest shape is a home provider plus a shared lighthouse.

## Provider at home

```bash
sudo install -d -m 0700 -o friendsnet -g friendsnet /var/lib/friendsnet/provider
sudo install -m 0755 dist/fnd /usr/local/bin/fnd
sudo install -m 0644 deploy/systemd/friendsnet-provider.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo -u friendsnet fnd init --dir /var/lib/friendsnet/provider --name "Alice"
sudo systemctl enable --now friendsnet-provider
```

The unit runs `fnd serve` with `NoNewPrivileges`, a strict filesystem, and only
the provider state directory writable.

Claim a lighthouse:

```bash
sudo -u friendsnet fnd lighthouse claim --network family "$CLAIM_URL"
# on the lighthouse host:
fnl claim ls
fnl claim accept claim_...
```

Create an invite and send it to the friend:

```bash
sudo -u friendsnet fnd invite create --network family --name alice-laptop --groups friends
```

## Public lighthouse host

The recommended path is the release container bundle; see
[`lighthouse-docker.md`](lighthouse-docker.md) for the image, environment, ports,
hardening, and firewall details. The native install below remains supported when
you want `fnl` and Nebula under systemd.

For the complete provider, lighthouse, invite, and device flow, see
[`enrollment-guide.md`](enrollment-guide.md).

Firewall (adjust ports):

```bash
ufw allow 9443/tcp          # claim/tunnel
ufw allow 20000:20100/tcp   # transfer range
ufw allow 4242/udp          # Nebula discovery
```

Initialize and run:

```bash
sudo install -d -m 0700 -o friendsnet -g friendsnet /var/lib/friendsnet/lighthouse/lh1
sudo -u friendsnet fnl init --dir /var/lib/friendsnet/lighthouse/lh1 \
  --name lh1 --public-host lh1.example.net \
  --claim-port 9443 --transfer-start 20000 --transfer-end 20100 --udp-port 4242
sudo -u friendsnet fnl serve --dir /var/lib/friendsnet/lighthouse/lh1
```

Set `nebula_start_command` / `nebula_reload_command` in
`/var/lib/friendsnet/lighthouse/lh1/config.json` so provisioning can control the
Nebula unit, for example:

```json
{
  "nebula_start_command": "systemctl restart friendsnet-lighthouse-nebula@lh1",
  "nebula_reload_command": "systemctl reload-or-restart friendsnet-lighthouse-nebula@lh1",
  "nebula_stop_command": "systemctl stop friendsnet-lighthouse-nebula@lh1",
  "claim_rate_limit": 10,
  "max_transfer_connections": 128
}
```

See `deploy/systemd/` and `deploy/compose/lighthouse.yml`.

## Agent

```bash
sudo install -m 0755 dist/fn /usr/local/bin/fn
sudo install -m 0644 deploy/systemd/friendsnet-agent.service /etc/systemd/system/
sudo install -m 0644 deploy/systemd/friendsnet-nebula@.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo fn join "$INVITE_URL" --name alice-laptop
sudo systemctl enable --now friendsnet-agent
```

The agent runs as root (or with `CAP_NET_ADMIN`) to create TUN devices and
signal Nebula units.

## Backup and upgrade

```bash
# provider
fnd backup --out /secure/provider-$(date +%F).tar.gz
# restore into a clean directory
fnd restore --dir /var/lib/friendsnet/provider-new --in /secure/provider-2026-12-08.tar.gz
```

Upgrade: stop the service, replace the binary, run `fnd serve` (migrations run
automatically), verify `fnd version` and host status. Roll back by restoring the
previous binary and, if necessary, the backup. Lighthouse rollback: stop `fnl`,
install the previous binary, restart; state and port mappings persist. Client
rollback: reinstall the previous agent binary; memberships and keys persist.

Never back up the provider database without the master key: the database alone
cannot decrypt CA keys.

## Sharing one lighthouse

Run one `fnl` instance per provider/network, each with a distinct directory,
claim port, transfer range, and Nebula UDP port:

```bash
fnl init --dir /var/lib/friendsnet/lighthouse/alice-family --name alice-family \
  --public-host lh1.example.net --claim-port 9443 \
  --transfer-start 20000 --transfer-end 20050 --udp-port 4242
fnl init --dir /var/lib/friendsnet/lighthouse/bob-lab --name bob-lab \
  --public-host lh1.example.net --claim-port 9543 \
  --transfer-start 20100 --transfer-end 20150 --udp-port 4342
```

Capacity is bounded by the transfer port range and UDP ports. Refuse conflicting
port assignments; mappings persist across restarts. The operator sees provider
identities, connection metadata, and Nebula discovery metadata, but not control-
plane payloads. Revoke a provider with `fnl revoke` on its instance.
