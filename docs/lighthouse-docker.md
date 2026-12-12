# Lighthouse container

The release bundle runs the public lighthouse as one container. It embeds `fnl`
and the pinned official Nebula binary, initializes itself once on an empty state
volume, prints the claim URL, and then serves. No source build, Docker socket,
host networking, or TUN device is required.

The bundle is produced per architecture by `make dist-lighthouse` and contains:

- `friendsnet-lighthouse-<version>-linux-<arch>.tar` — loadable image archive
- `compose.yml` — the service definition below
- `lighthouse.env.example` — environment template with the matching image tag
- `provider.md`, `agent.md`, `lighthouse.md` — the provider, device, and native
  lighthouse guides
- `lighthouse-docker.md` — this guide
- `SHA256SUMS`

## Image contents

- `fnl`, built with the release version stamped into the binary.
- `nebula` 1.12.0, copied from the digest-pinned official `nebulaoss/nebula`
  image at build time. The container never downloads Nebula at runtime.
- Debian `bookworm-slim` runtime with `ca-certificates` and **no** `curl`; the
  health check uses `fnl health`.
- A fixed non-root user, UID/GID `10001`, and a pre-created state directory at
  `/var/lib/friendsnet/lighthouse` owned by that user.

Verify the loaded image:

```bash
docker run --rm --entrypoint fnl   <image> version
docker run --rm --entrypoint nebula <image> -version
docker run --rm --entrypoint id     <image>
```

## Environment

| Variable | Default | Purpose |
| --- | --- | --- |
| `FNL_IMAGE` | `friendsnet/fnl:latest` | Image tag to run. The bundle template sets the release tag. |
| `FNL_PUBLIC_HOST` | — | Hostname or IP providers and devices use to reach the lighthouse. Required on first start. |
| `FNL_NAME` | `lighthouse` | Instance name shown by `fnl status`. |
| `FNL_CLAIM_PORT` | `9443` | Claim/tunnel TCP port; host and container numbers are identical. |
| `FNL_TRANSFER_PORT` | `20000` | Single transfer TCP port for this lighthouse's one provider. |
| `FNL_UDP_PORT` | `4242` | Nebula discovery UDP port. |
| `FNL_AUTO_INIT` | `1` | Set to `0` to refuse first-run initialization. |
| `FNL_CONTAINER_NAME` | `friendsnet-lighthouse` | Compose container name. |
| `FNL_DIR` | `/var/lib/friendsnet/lighthouse` | State directory inside the container; set in the image. |

The image entrypoint initializes only when `state.json` is absent. An initialized
volume is never re-initialized, even after `docker compose up -d` recreates the
container.

## First run

```bash
docker load -i friendsnet-lighthouse-<version>-linux-<arch>.tar
cp lighthouse.env.example .env
$EDITOR .env                    # set FNL_PUBLIC_HOST and ports
docker compose up -d
docker compose logs lighthouse | grep 'friendsnet-lighthouse://'
docker compose exec lighthouse fnl health
```

The claim URL is single-use and expires after one hour. Treat it as a secret and
share it with the provider administrator over a trusted channel. Initialization
also prints the instance ID and the claim TLS pin.

Once claimed, the provider publishes the network configuration and the
lighthouse starts its Nebula child process. See [provider.md](provider.md),
[lighthouse.md](lighthouse.md), and [agent.md](agent.md) for the remaining
provider, claim, invite, and device steps.

## Explicit initialization

Set `FNL_AUTO_INIT=0` when automatic initialization could target an unintended
volume. The entrypoint then exits with instructions instead of serving an empty
instance:

```bash
docker compose run --rm lighthouse fnl init \
  --dir /var/lib/friendsnet/lighthouse \
  --name "$FNL_NAME" --public-host "$FNL_PUBLIC_HOST" \
  --claim-addr "0.0.0.0:$FNL_CLAIM_PORT" --claim-port "$FNL_CLAIM_PORT" \
  --transfer-start "$FNL_TRANSFER_PORT" --transfer-end "$FNL_TRANSFER_PORT" \
  --udp-port "$FNL_UDP_PORT" --yes --no-service
docker compose up -d
```

`fnl init` refuses a directory that already has `state.json`. The
`--yes --no-service` flags keep the explicit init deterministic inside the
container: no prompts, no systemd user service.

## Claim URL retrieval and rotation

The claim URL is printed at first start and stored only as a code hash. Retrieve
a fresh URL from the running container while no provider is bound:

```bash
docker compose exec lighthouse fnl claim-code
```

Rotation invalidates the previous code and expiry immediately; a provider still
presenting the old code is rejected. After a provider is bound, the command
rotates the code that a future claim would use, so run it only when you intend to
invalidate the current invitation.

Approve or reject a pending claim from inside the container:

```bash
docker compose exec lighthouse fnl claim ls
docker compose exec lighthouse fnl claim accept claim_...
docker compose exec lighthouse fnl claim reject claim_...
```

## Admin access

The operator admin endpoint binds `127.0.0.1:9444` inside the container and is
never published. Use `docker compose exec`:

```bash
docker compose exec lighthouse fnl status
docker compose exec lighthouse fnl status --json
docker compose exec lighthouse fnl revoke
```

Do not add a `9444` port mapping. Publishing it would expose unauthenticated
operator actions to the host network.

## Non-root runtime and volume ownership

The image declares `USER 10001:10001` and pre-creates
`/var/lib/friendsnet/lighthouse` with that ownership, so a fresh named volume is
writable without host preparation. Compose also sets `user: "10001:10001"` and
`read_only: true` with a writable `/tmp` tmpfs.

A bind mount keeps the host's ownership. Prepare it before the first start:

```bash
sudo install -d -m 0700 -o 10001 -g 10001 /srv/friendsnet/lighthouse
```

If the directory is not writable by UID 10001, initialization fails with a
permission error. The entrypoint never falls back to root.

## Health

`fnl health` queries the loopback admin `/status` endpoint and exits zero only
on a successful response. It does not read local state, so it reports a dead
`serve` process as unhealthy. The compose health check is:

```yaml
healthcheck:
  test: ["CMD", "fnl", "health"]
```

Check it manually with `docker compose exec lighthouse fnl health` or
`docker inspect --format '{{.State.Health.Status}}' friendsnet-lighthouse`.

## Published ports

The service publishes exactly three mappings with identical host and container
numbers:

| Purpose | Protocol | Default |
| --- | --- | --- |
| Claim/tunnel | TCP | `9443` |
| Transfer (host state, enrollment) | TCP | `20000` |
| Nebula discovery | UDP | `4242` |

The transfer address and the Nebula underlay are derived from the configured
port numbers, which is why the mapping cannot be remapped independently. One
transfer port is enough because one lighthouse instance serves one provider.

The admin port is not published.

## Firewall

Docker publishes container ports through its own iptables chains. `ufw allow`
alone does **not** filter traffic that Docker DNATs to a published port, so do not
rely on it. Use one of:

- **Cloud firewall / security group (preferred).** Allow inbound TCP `9443`,
  TCP `20000`, and UDP `4242` from anywhere, and nothing else. The admin port is
  not published, so it needs no rule.
- **`DOCKER-USER` chain** when you filter on the host itself. Insert explicit
  accept rules for the three ports before Docker's rules and scope any drop rule
  so it does not affect unrelated containers:

  ```bash
  sudo iptables -I DOCKER-USER -p tcp --dport 9443  -j ACCEPT
  sudo iptables -I DOCKER-USER -p tcp --dport 20000 -j ACCEPT
  sudo iptables -I DOCKER-USER -p udp --dport 4242  -j ACCEPT
  ```

  `DOCKER-USER` rules are not persisted across reboots; save them with your
  distribution's mechanism or reapply them from a unit.

Verify from a machine outside the host that all three ports are reachable and
that `9444` is not.

## UDP source addresses and NAT

Nebula's UDP discovery depends on seeing a peer's real source address. Docker's
userland proxy can rewrite the source of published UDP traffic, which breaks
hole punching for peers behind NAT. If two devices cannot establish an overlay
through the container:

1. Disable the userland proxy and restart Docker:

   ```json
   // /etc/docker/daemon.json
   { "userland-proxy": false }
   ```

   ```bash
   sudo systemctl restart docker
   ```

2. If the overlay still fails, run the service with host networking as the
   documented data-plane fallback:

   ```yaml
   services:
     lighthouse:
       network_mode: host
   ```

   With host networking, remove the `ports` block and open the same three ports
   in the host firewall directly.

The control plane (claim and transfer TCP) works in both modes. Validate UDP with
two devices behind different NATs before relying on the container in production.

## IPv6

The default mapping publishes IPv4. On an IPv6-only host, publish the same
container ports on the IPv6 wildcard, for example with an override file:

```yaml
services:
  lighthouse:
    ports:
      - "[::]:${FNL_CLAIM_PORT:-9443}:${FNL_CLAIM_PORT:-9443}/tcp"
      - "[::]:${FNL_TRANSFER_PORT:-20000}:${FNL_TRANSFER_PORT:-20000}/tcp"
      - "[::]:${FNL_UDP_PORT:-4242}:${FNL_UDP_PORT:-4242}/udp"
```

Set `FNL_PUBLIC_HOST` to the IPv6 address or an AAAA hostname. Providers and
devices must be able to reach that address.

## Multiple instances

One lighthouse instance serves one provider/network. To run more than one on the
same host, give each a distinct project name, volume, and port triple:

```bash
docker compose -p fnl-alice --env-file alice.env up -d
docker compose -p fnl-bob   --env-file bob.env   up -d
```

```dotenv
# alice.env
FNL_NAME=alice-family
FNL_CLAIM_PORT=9443
FNL_TRANSFER_PORT=20000
FNL_UDP_PORT=4242

# bob.env
FNL_NAME=bob-lab
FNL_CLAIM_PORT=9543
FNL_TRANSFER_PORT=20100
FNL_UDP_PORT=4342
```

Capacity is bounded by the ports you allocate. Choose a transfer port that is
free on the host; if it is already in use, Docker fails startup with a
`port is already allocated` error rather than running without a transfer port.
Change `FNL_TRANSFER_PORT` and recreate the service.

## Upgrade and backup

Upgrade:

```bash
docker load -i friendsnet-lighthouse-<new-version>-linux-<arch>.tar
# set FNL_IMAGE in .env to the new tag
docker compose up -d
docker compose exec lighthouse fnl health
```

The state volume, port mappings, and provider association persist across the
upgrade. Roll back by setting the previous image tag and running
`docker compose up -d`.

Back up the named volume from a helper image (the runtime image has no `tar`):

```bash
docker compose stop lighthouse
docker run --rm \
  -v friendsnet-lighthouse_lighthouse-state:/state:ro \
  -v "$PWD":/backup \
  alpine tar czf /backup/lighthouse-$(date +%F).tar.gz -C /state .
sudo chown "$(id -u):$(id -g)" lighthouse-*.tar.gz   # the helper runs as root
docker compose start lighthouse
```

The state files are mode `0600` owned by UID 10001, so the helper must run as
root (or UID 10001) to read them. Adjust the archive ownership afterwards so a
non-root operator can move it.

Restore into a fresh volume:

```bash
docker compose down
docker volume create friendsnet-lighthouse_lighthouse-state
docker run --rm \
  -v friendsnet-lighthouse_lighthouse-state:/state \
  -v "$PWD":/backup \
  alpine sh -c 'tar xzf /backup/lighthouse-<date>.tar.gz -C /state && chown -R 10001:10001 /state'
docker compose up -d
```

The volume name is `<compose-project>_lighthouse-state`; confirm it with
`docker volume ls`.

## Security notes

- No Docker socket is mounted, so the container cannot start or control sibling
  containers.
- All capabilities are dropped. Every listener is above 1024 and the embedded
  Nebula has TUN disabled, so no network privilege is required.
- `read_only: true`, `no-new-privileges`, `init: true`, and a 15-second stop
  grace period are set. `docker stop` reaches `fnl` as `SIGTERM`; it closes its
  listeners and stops the Nebula child before exiting.
- Treat the claim URL as a secret. Rotate it with `fnl claim-code` if it leaks.
