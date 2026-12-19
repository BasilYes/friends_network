# Lighthouse container

The release image runs the public lighthouse as one container. It embeds `fnl`
and the pinned official Nebula binary. On an empty state volume it renders
`config.json` from the `FNL_*` environment, then `fnl serve` creates `state.json`
once, logs how to mint a claim URL manually, and serves. One container can host
several providers and networks. No source build, Docker socket, host networking,
or TUN device is required.

`make dist-lighthouse` produces a raw per-architecture Docker image archive at
`dist/friendsnet-lighthouse-linux-<arch>.tar` and publishes it directly as a
release asset (there is no `.tar.gz` wrapper bundle). The loadable archive is
tagged `friendsnet/fnl:latest`. The compose file and environment example are
not release assets; they come from the release tag's repository source at
`deploy/compose/lighthouse.yml` and `deploy/compose/lighthouse.env.example`.

From a dedicated directory on the host, run the project's bootstrap script to
download and verify the raw image archive and fetch the matching compose and
environment files for the resolved release tag:

```bash
./get-friendsnet.sh lighthouse-docker
docker load -i friendsnet-lighthouse-linux-<arch>.tar
cp lighthouse.env.example .env
# edit .env to set FNL_PUBLIC_HOST and any ports, then:
docker compose up -d
```

The bootstrap script verifies the image archive against the release-wide
`SHA256SUMS`, stages `friendsnet-lighthouse-linux-<arch>.tar`, `compose.yml`,
and `lighthouse.env.example` flat in the current directory, and prints the
startup and health commands without running Docker itself. The archive loads
directly with `docker load` and needs no source build or registry pull.

## Image contents

- `fnl`, with the release version stamped into the binary.
- `nebula`, copied from the digest-pinned official `nebulaoss/nebula` image at
  build time. The container never downloads Nebula at runtime.
- Debian `bookworm-slim` with `ca-certificates` and no `curl`; the health check
  uses `fnl health`.
- A fixed non-root user, UID/GID `10001`, and a pre-created state directory at
  `/var/lib/friendsnet/lighthouse` owned by that user.

```bash
docker run --rm --entrypoint fnl   <image> version
docker run --rm --entrypoint nebula <image> -version
docker run --rm --entrypoint id     <image>
```

## Environment

| Variable | Default | Purpose |
| --- | --- | --- |
| `FNL_IMAGE` | `friendsnet/fnl:latest` | Image tag to run; the environment example sets `friendsnet/fnl:latest`. |
| `FNL_PUBLIC_HOST` | — | Hostname or IP providers and devices use. Required on first start. |
| `FNL_NAME` | `lighthouse` | Instance name shown by `fnl status`. |
| `FNL_CLAIM_PORT` | `9443` | Claim/tunnel TCP port; host and container numbers are identical. |
| `FNL_TRANSFER_PORT_START` / `FNL_TRANSFER_PORT_END` | `20000` / `20100` | Transfer TCP range, one port per binding. |
| `FNL_UDP_PORT_START` / `FNL_UDP_PORT_END` | `6000` / `6100` | Nebula UDP range, one port per binding. |
| `FNL_TRANSFER_PORT` | — | Deprecated single-port alias. |
| `FNL_UDP_PORT` | — | Deprecated single-port alias. |
| `FNL_AUTO_INIT` | `1` | Set to `0` to refuse rendering a missing `config.json`; an existing config is still served. |
| `FNL_CONTAINER_NAME` | `friendsnet-lighthouse` | Compose container name. |
| `FNL_DIR` | `/var/lib/friendsnet/lighthouse` | State directory inside the container. |

The entrypoint renders `config.json` from the `FNL_*` variables only when
`config.json` is missing; an existing config is never overwritten and
`fnl serve` initializes state from it when `state.json` is absent. An
initialized state volume is never re-initialized, even after
`docker compose up -d` recreates the container.

## First run

```bash
docker load -i friendsnet-lighthouse-linux-<arch>.tar
cp lighthouse.env.example .env
$EDITOR .env                    # set FNL_PUBLIC_HOST and ports
docker compose up -d
docker compose logs lighthouse | grep 'fnl claim code'
docker compose exec lighthouse fnl claim code
docker compose exec lighthouse fnl health
```

State initialization never mints a claim code. The startup log names the command,
which prints a single-use URL and expiry. Treat the URL as a secret. First serve
also creates the instance identity, Nebula keypair, and self-signed claim TLS
certificate in `state.json`.

Once claimed, the provider publishes the network configuration and the
lighthouse starts that binding's Nebula child process. Provider, invite, and
device steps are in [setup.md](setup.md),
[../../user/getting-started.md](../../user/getting-started.md), and
[../../user/join-a-device.md](../../user/join-a-device.md).

## Explicit configuration

Set `FNL_AUTO_INIT=0` when automatic config rendering could target an unintended
volume. The entrypoint then exits with instructions instead of rendering a
config or serving an empty instance. Provide `config.json` in the state volume
first; `fnl serve` creates `state.json` on the next start:

```bash
docker compose run --rm --no-deps --entrypoint sh lighthouse -c \
  'cat > /var/lib/friendsnet/lighthouse/config.json && chmod 0600 /var/lib/friendsnet/lighthouse/config.json' <<'JSON'
{"public_host": "lh1.example.net"}
JSON
docker compose up -d
```

An existing `config.json` is always preserved, including when `FNL_AUTO_INIT=1`;
missing `config.json` with `FNL_AUTO_INIT=0` refuses to start. State creation is
performed by `fnl serve` in all cases; there is no separate init command.

## Claim code and approval

The container never generates a claim code automatically, including at startup,
restart, or revocation. Mint one explicitly:

```bash
docker compose exec lighthouse fnl claim code
docker compose exec lighthouse fnl claim code --ttl 30m
```

Minting a new code invalidates the previous one immediately. To confirm each
claim, set `claim_require_approval` in the container's `config.json` and restart
the service, then use:

```bash
docker compose exec lighthouse fnl claim ls
docker compose exec lighthouse fnl claim accept claim_...
docker compose exec lighthouse fnl claim reject claim_...
```

## Admin access

The operator endpoint binds `127.0.0.1:9444` inside the container and is never
published. Use `docker compose exec`:

```bash
docker compose exec lighthouse fnl status
docker compose exec lighthouse fnl status --json
docker compose exec lighthouse fnl revoke --id <binding>
docker compose exec lighthouse fnl revoke --all
```

Do not add a `9444` port mapping. Publishing it would expose unauthenticated
operator actions to the host network.

## Non-root runtime and volume ownership

The image declares `USER 10001:10001` and pre-creates the state directory with
that ownership, so a fresh named volume is writable without host preparation.
Compose also sets `user: "10001:10001"` and `read_only: true` with a writable
`/tmp` tmpfs.

A bind mount keeps the host's ownership. Prepare it before the first start:

```bash
sudo install -d -m 0700 -o 10001 -g 10001 /srv/friendsnet/lighthouse
```

If the directory is not writable by UID 10001, initialization fails with a
permission error. The entrypoint never falls back to root.

## Health

`fnl health` queries the loopback admin `/status` endpoint and exits zero only on
a successful response. It does not read local state, so it reports a dead
`serve` process as unhealthy. The compose health check is:

```yaml
healthcheck:
  test: ["CMD", "fnl", "health"]
```

Check it with `docker compose exec lighthouse fnl health` or
`docker inspect --format '{{.State.Health.Status}}' friendsnet-lighthouse`.

## Published ports

The service publishes the same three public listeners documented in
[state.md](state.md), with identical host and container numbers: claim/tunnel
TCP, the transfer TCP range, and the Nebula UDP range. Each binding consumes one
port from each range. Because the transfer address and Nebula underlay are
derived from the configured port numbers, the mappings cannot be remapped
independently; widen both the ranges and the published mappings before adding
many bindings. The admin port is not published.

## Firewall

Docker publishes container ports through its own iptables chains. `ufw allow`
alone does **not** filter traffic that Docker DNATs to a published port. Use one
of:

- **Cloud firewall / security group (preferred).** Allow inbound TCP `9443`,
  TCP `20000-20100`, and UDP `6000-6100` from anywhere, and nothing else. The
  admin port is not published, so it needs no rule.
- **`DOCKER-USER` chain** when filtering on the host. Insert explicit accept rules
  for the three ranges before Docker's rules and scope any drop rule so it does
  not affect unrelated containers:

  ```bash
  sudo iptables -I DOCKER-USER -p tcp --dport 9443        -j ACCEPT
  sudo iptables -I DOCKER-USER -p tcp --dport 20000:20100 -j ACCEPT
  sudo iptables -I DOCKER-USER -p udp --dport 6000:6100   -j ACCEPT
  ```

  `DOCKER-USER` rules are not persisted across reboots; save them with your
  distribution's mechanism or reapply them from a unit.

Verify from a machine outside the host that all three public ports are reachable
and that `9444` is not.

## UDP source addresses and NAT

Nebula's UDP discovery depends on seeing a peer's real source address. Docker's
userland proxy can rewrite the source of published UDP traffic, which breaks
hole punching for peers behind NAT. If two devices cannot establish an overlay:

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

   With host networking, remove the `ports` block and open the same ports in the
   host firewall directly, as [setup.md](setup.md#firewall-and-ports) does for a
   native install.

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
      - "[::]:${FNL_TRANSFER_PORT_START:-20000}-${FNL_TRANSFER_PORT_END:-20100}:${FNL_TRANSFER_PORT_START:-20000}-${FNL_TRANSFER_PORT_END:-20100}/tcp"
      - "[::]:${FNL_UDP_PORT_START:-6000}-${FNL_UDP_PORT_END:-6100}:${FNL_UDP_PORT_START:-6000}-${FNL_UDP_PORT_END:-6100}/udp"
```

Set `FNL_PUBLIC_HOST` to the IPv6 address or an AAAA hostname. Providers and
devices must be able to reach that address.

## Multiple bindings and instances

One container serves multiple providers and networks. Mint a fresh code for each
one; every claim takes the next free transfer and UDP port. Exhaustion is a claim
error. If a configured port is already in use, startup fails rather than running
without that transfer port.

To run separate instances on one host, give each a distinct project name, volume,
and port range:

```bash
docker compose -p fnl-alice --env-file alice.env up -d
docker compose -p fnl-bob   --env-file bob.env   up -d
```

```dotenv
# alice.env
FNL_NAME=alice-family
FNL_CLAIM_PORT=9443
FNL_TRANSFER_PORT_START=20000
FNL_TRANSFER_PORT_END=20010
FNL_UDP_PORT_START=6000
FNL_UDP_PORT_END=6010

# bob.env
FNL_NAME=bob-lab
FNL_CLAIM_PORT=9543
FNL_TRANSFER_PORT_START=20100
FNL_TRANSFER_PORT_END=20110
FNL_UDP_PORT_START=6011
FNL_UDP_PORT_END=6020
```

## Upgrade and backup

Upgrade:

```bash
docker load -i friendsnet-lighthouse-linux-<arch>.tar
# FNL_IMAGE stays friendsnet/fnl:latest; the loaded image replaces the tag
docker compose up -d
docker compose exec lighthouse fnl health
```

The state volume, port mappings, and provider bindings persist across the
upgrade. An older binary cannot read a state written by a newer one; roll back
by loading the previous release image under `latest` only together with the
pre-upgrade state backup.

Back up the named volume from a helper image (the runtime image has no `tar`):

```bash
docker compose stop lighthouse
docker run --rm \
  -v friendsnet-lighthouse_lighthouse-state:/state:ro \
  -v "$PWD":/backup \
  alpine tar czf /backup/lighthouse-$(date +%F).tar.gz -C /state .
sudo chown "$(id -u):$(id -g)" lighthouse-*.tar.gz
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
- Treat the claim URL as a secret. Rotate it with `fnl claim code` if it leaks.
