# Enrollment guide

This guide takes a network from zero to enrolled devices: a public lighthouse
container, a private provider at home, a claimed association, an invite, and a
joined device. It matches the container bundle produced by
`make dist-lighthouse` and the `fnd`/`fn` binaries produced by `make dist`.

For the container reference, see [`lighthouse-docker.md`](lighthouse-docker.md).
For joining a network that someone else already runs, see
[`quickstart.md`](quickstart.md).

## What you need

- A public VPS (lighthouse) with a stable hostname or IP.
- A private host for the provider (home server, NAS, or laptop). It needs no
  inbound port.
- A Linux device to enroll.
- Docker Engine with the Compose v2 plugin on the lighthouse.
- The release bundle for the lighthouse architecture on the VPS, and the binary
  release (`fnd`, `fn`, `fnl` if you also run a native lighthouse) on the other
  hosts.

The provider and device agents run as native binaries in v1.

## 1. Prepare the lighthouse host

On the VPS:

```bash
docker --version
docker compose version
```

Open the claim/tunnel TCP port, the transfer TCP port, and the Nebula UDP port in
the cloud firewall or security group. The defaults are `9443/tcp`, `20000/tcp`,
and `4242/udp`. Do not open the admin port; it is not published.

Docker publishes through its own iptables chains, so `ufw allow` alone does not
filter these ports. Use the cloud firewall, or `DOCKER-USER` rules as described
in [`lighthouse-docker.md`](lighthouse-docker.md#firewall).

## 2. Load the bundle

```bash
tar xzf friendsnet-lighthouse-<version>-linux-<arch>.tar.gz
cd friendsnet-lighthouse-<version>-linux-<arch>
sha256sum -c SHA256SUMS
docker load -i friendsnet-lighthouse-<version>-linux-<arch>.tar
```

The extracted directory contains `compose.yml`, `lighthouse.env.example`,
`enrollment-guide.md`, `lighthouse-docker.md`, and the image archive. The
environment example already names the loaded image tag.

## 3. Configure and start the lighthouse

```bash
cp lighthouse.env.example .env
$EDITOR .env
```

Set at least `FNL_PUBLIC_HOST`. Keep the default ports unless they are taken.

```dotenv
FNL_PUBLIC_HOST=lh1.example.net
FNL_NAME=lh1
FNL_CLAIM_PORT=9443
FNL_TRANSFER_PORT=20000
FNL_UDP_PORT=4242
FNL_AUTO_INIT=1
```

Start it and read the claim URL from the logs:

```bash
docker compose up -d
docker compose logs lighthouse | grep 'friendsnet-lighthouse://'
docker compose exec lighthouse fnl health
```

The first line is a single-use claim URL containing the lighthouse's claim TLS
pin and code. It expires after one hour. Treat it as a secret and send it to the
provider administrator over a trusted channel. Do not post it in a group chat or
commit it.

If the volume is not empty and no provider is bound, retrieve a fresh URL:

```bash
docker compose exec lighthouse fnl claim-code
```

## 4. Initialize the provider

On the provider host, install `fnd` from the binary release and initialize it:

```bash
sudo install -d -m 0700 -o friendsnet -g friendsnet /var/lib/friendsnet/provider
sudo install -m 0755 fnd /usr/local/bin/fnd
sudo -u friendsnet fnd init --dir /var/lib/friendsnet/provider --name "Alice"
```

Record the printed **control-plane fingerprint**. The admin password and TOTP
secret are shown once. The provider binds only its loopback admin endpoint and
makes outbound connections to lighthouses.

Run it (or install the systemd unit):

```bash
sudo -u friendsnet fnd serve --dir /var/lib/friendsnet/provider
```

Create the network:

```bash
sudo -u friendsnet fnd network create --dir /var/lib/friendsnet/provider \
  --name family --groups admin,friends
```

Record the **CA fingerprint**:

```bash
sudo -u friendsnet fnd network show --dir /var/lib/friendsnet/provider --name family
```

## 5. Claim the lighthouse

```bash
sudo -u friendsnet fnd lighthouse claim --dir /var/lib/friendsnet/provider \
  --network family "$CLAIM_URL"
```

The provider connects over mutual TLS. On the lighthouse host, approve it:

```bash
docker compose exec lighthouse fnl claim ls
docker compose exec lighthouse fnl claim accept claim_...
```

Approval allocates the transfer port, returns the transfer endpoint and Nebula
underlay, receives the signed Nebula certificate and CA bundle, and starts the
lighthouse's Nebula process. Confirm on both sides:

```bash
docker compose exec lighthouse fnl health
docker compose exec lighthouse fnl status
sudo -u friendsnet fnd lighthouse ls --dir /var/lib/friendsnet/provider
```

The provider shows the lighthouse as reachable; the lighthouse shows the
provider binding and `provisioned: true`.

## 6. Create an invite and send it

```bash
sudo -u friendsnet fnd invite create --dir /var/lib/friendsnet/provider \
  --network family --name alice-laptop --groups friends
```

The command prints a `friendsnet://join#...` URL plus the invite ID and expiry.
Send only that URL to the friend over a trusted channel. It is single-use and
expires after seven days by default (`--days N`).

## 7. Join the device

### Interactive

```bash
sudo install -m 0755 fn /usr/local/bin/fn
sudo install -m 0644 friendsnet-nebula@.service friendsnet-agent.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo fn join "$INVITE_URL" --name alice-laptop
```

The agent displays the provider name, network, **control-plane fingerprint**,
**CA fingerprint**, transfer endpoints, proposed host name, and groups. Verify
them before answering `y`. A provider keypair and one Nebula keypair are
generated locally; no private key is sent.

### Scripted

`fn join --yes` requires both expected fingerprints and fails if either is
missing:

```bash
sudo fn join --yes --name alice-laptop \
  --expected-cp "$CONTROL_PLANE_FP" \
  --expected-ca "$CA_FP" \
  "$INVITE_URL"
```

Where to obtain each value:

- `CONTROL_PLANE_FP` — `fnd identity show` on the provider, or the
  `Control-plane pin` line from an interactive join.
- `CA_FP` — `fnd network show --name family` (the `CA ... <fingerprint>` line)
  or `fnd ca ls --network family`.

You can also decode the invite to read both values before joining:

```bash
python3 - "$INVITE_URL" <<'PY'
import base64, json, sys
frag = sys.argv[1].split("#", 1)[1]
d = json.loads(base64.urlsafe_b64decode(frag + "=" * (-len(frag) % 4)))
print(d["control_plane_fingerprint"])
print(d["ca_fingerprint"])
PY
```

The invite itself is not trusted; the fingerprint check is what binds the join to
your provider and CA. An invite that leaks or is substituted still cannot enroll
the device without matching both values.

## 8. Verify the overlay

```bash
sudo fn status
sudo fn provider ls
```

The status lists the provider, network, host name, TUN device, unit, overlay
addresses, groups, certificate expiry, revision, endpoint in use, and effective
exposure.

Ping another enrolled device over the overlay:

```bash
ping  <peer-overlay-ipv4>
ping6 <peer-overlay-ipv6>
```

The addresses come from `fn status`. If pings fail, check the Nebula service and
the UDP path described in the troubleshooting table.

Enable the services at boot:

```bash
sudo systemctl enable --now friendsnet-agent
sudo systemctl enable --now friendsnet-nebula@<provider>-<network>
```

## 9. Expose a service

Exposure is device-owned. The provider may suggest rules, but only
`expose.yaml` on the device is authoritative.

```bash
sudo fn expose add --network family --service ssh --port 22 --proto tcp --allow friends
sudo fn expose ls
```

Only the named groups or hosts can reach the port. Remove it with:

```bash
sudo fn expose rm --network family --service ssh
```

## 10. Renewal and revocation

Certificates renew before expiry through the provider; the agent retries with
backoff while the provider is offline. Check expiry with `fn status`.

Remove one membership from a device:

```bash
sudo fn leave alice/family
```

Revoke a device from the provider (it is added to the network blocklist):

```bash
sudo -u friendsnet fnd host ls --dir /var/lib/friendsnet/provider --network family
sudo -u friendsnet fnd host revoke --dir /var/lib/friendsnet/provider --id <host-id>
```

Revoke the provider association from either side:

```bash
docker compose exec lighthouse fnl revoke          # lighthouse side
sudo -u friendsnet fnd lighthouse revoke --dir /var/lib/friendsnet/provider --id lh_...
```

Either action stops the lighthouse Nebula process, closes the transfer port, and
issues a new claim code.

## 11. Backup and upgrade

Provider:

```bash
sudo -u friendsnet fnd backup --dir /var/lib/friendsnet/provider \
  --out /secure/provider-$(date +%F).tar.gz
```

The backup needs the master key; a database-only copy cannot decrypt CA keys.
Restore into a clean directory with `fnd restore`.

Lighthouse state volume:

```bash
docker compose stop lighthouse
docker run --rm \
  -v friendsnet-lighthouse_lighthouse-state:/state:ro \
  -v "$PWD":/backup \
  alpine tar czf /backup/lighthouse-$(date +%F).tar.gz -C /state .
docker compose start lighthouse
```

Upgrade the lighthouse by loading the new image, updating `FNL_IMAGE` in `.env`,
and running `docker compose up -d`. Upgrade `fnd`/`fn` by stopping the service,
replacing the binary, and restarting. Memberships, keys, and port mappings
persist.

## 12. A second network

One lighthouse instance serves one provider/network. Run another instance on the
same VPS with a distinct project name, volume, and port triple:

```bash
docker compose -p fnl-lab --env-file lab.env up -d
```

```dotenv
# lab.env
FNL_NAME=bob-lab
FNL_PUBLIC_HOST=lh1.example.net
FNL_CLAIM_PORT=9543
FNL_TRANSFER_PORT=20100
FNL_UDP_PORT=4342
```

Then create the network on the provider, claim the new instance with its own
claim URL, and approve it through `docker compose -p fnl-lab exec lighthouse
fnl claim accept ...`.

## Troubleshooting

| Symptom | Likely cause | Fix |
| --- | --- | --- |
| Container exits: `FNL_PUBLIC_HOST is not set` | Empty volume and no public host | Set `FNL_PUBLIC_HOST` in `.env` and `docker compose up -d`. |
| Container exits with an init command | `FNL_AUTO_INIT=0` | Run the printed `fnl init` command, then restart. |
| `fnl health` fails while the container runs | `serve` is dead or the admin handler is unhealthy | `docker compose logs lighthouse`; do not rely on `fnl status`, which can fall back to disk state. |
| Initialization fails with permission denied | Bind mount owned by another user | `sudo chown -R 10001:10001 <dir>` or use a named volume. |
| Claim rejected as invalid or expired | Code rotated or older than one hour | `docker compose exec lighthouse fnl claim-code` and re-claim. |
| `fn join` reports a fingerprint mismatch | Wrong network, rotated identity, or substituted invite | Compare against `fnd identity show` and `fnd network show`; reissue the invite. |
| Enrollment says `unavailable` | Provider is offline | Start `fnd serve`, then retry; the invite is not consumed. |
| Port already allocated at startup | Host transfer port in use | Change `FNL_TRANSFER_PORT` (and recreate the service) or free the port. |
| Devices cannot discover each other | Docker rewrites UDP source addresses or the UDP port is blocked | Set `userland-proxy: false`, open UDP `4242`, or use host networking. |
| Cannot reach the admin endpoint | It is loopback-only by design | Use `docker compose exec lighthouse fnl ...`. |
| Provider shows the lighthouse but the overlay is down | Provisioning failed validation | `docker compose logs lighthouse`; the previous configuration is kept and the error is returned to the provider. |
