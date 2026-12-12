# Design

## Context

See `proposal.md` for motivation and `specs/` for the behavioral contract.

Current constraints that shape the implementation:

- `lighthouse.Open` requires `config.json` and `state.json`; the current compose
  runs `fnl serve` on an empty volume and fails.
- `fnl` does not own Nebula. It shells out to `nebula_start_command`,
  `nebula_reload_command`, and `nebula_stop_command` from `config.json`, and
  silently does nothing when they are unset (`internal/lighthouse/provision.go`).
- The final `nebula/config.yml` is written with `os.WriteFile` after the staged
  files are renamed, so a second reader can observe a partial file.
- `fnl status` falls back to reading local state when the admin endpoint is
  unreachable, so it is not a truthful liveness probe.
- The systemd unit owns Nebula and uses `SIGHUP` for reload; the provider and
  device agent remain native.
- The official `nebulaoss/nebula` image is multi-arch and statically linked, and
  its entrypoint is `/nebula -config /config/config.yml`.

## Goals / Non-Goals

**Goals:**

- One image and one per-arch bundle that install offline and boot from an empty
  volume.
- Automatic Nebula lifecycle in the container without config files, shell
  supervisors, or the Docker socket.
- An operator-facing health check that reflects the control plane, not stale
  disk state.
- A bridge-networked compose deployment with a small, explicit port contract.
- An end-to-end enrollment guide that matches the shipped artifacts.

**Non-Goals:**

- Containerizing the provider or device agent.
- Giving the lighthouse Docker API access or starting sibling containers.
- Publishing images to a registry, HA, multi-provider instances, or changing the
  provider/lighthouse wire protocol.
- Supporting Windows or macOS.

## Decisions

### One container with the official Nebula binary

Copy `/nebula` from a digest-pinned `nebulaoss/nebula` image into the runtime
stage rather than downloading a release tarball or running Nebula as a sibling
or child container.

- **Why:** the container is the deployment unit, so one lifecycle and one log
  stream are simpler to operate; the official image provides a reproducible,
  statically linked binary; no Docker socket is needed.
- **Alternatives:** a sibling `nebulaoss/nebula` service needs a watcher and a
  second image; a Docker-socket child container gives the public service
  host-root equivalent access and breaks compose ownership.

### Auto-initialize from environment, with an explicit refusal

The entrypoint initializes only when `state.json` is absent, using
`FNL_PUBLIC_HOST`, `FNL_NAME`, `FNL_CLAIM_PORT`, `FNL_TRANSFER_PORT`, and
`FNL_UDP_PORT`, then `exec fnl serve`. `FNL_AUTO_INIT=0` exits with the explicit
`fnl init` command instead.

- **Why:** `docker compose up -d` is the two-command install promised by the
  bundle; the init is idempotent because it is gated on persisted state.
- **Trade-off:** the claim URL is printed to container logs. It is single-use,
  expires after one hour, and can be invalidated with `fnl claim-code`.
- **Alternatives:** an explicit `compose run init` step keeps the URL out of
  logs but adds a manual step and a second source of truth for port flags; a
  URL file on the volume adds retrieval and permission handling.

### Supervision precedence: commands, then systemd, then child

At startup the instance records whether an external supervisor exists:
`systemctl` is in `PATH` and `/run/systemd/system` is a directory. `runNebula`
then chooses:

1. configured start/reload commands, if present;
2. no child process when systemd owns the host, with an operator warning when
   commands are missing;
3. a supervised child process otherwise.

- **Why:** systemd deployments keep their current contract; the container needs
  no generated config or extra flags; the fallback is observable and testable.
- **Alternatives:** `fnl init` flags require config injection and a second writer;
  a shell supervisor needs a pidfile, a log file, and stale-pid handling; a
  separate Nebula service needs a state watcher.

### Native child lifecycle

The child is started with `nebula -config <dir>/nebula/config.yml`, inheriting
stdout and stderr. The supervisor keeps the `*exec.Cmd` and a desired-running
flag:

- start only after the config test has passed and the desired flag is set;
- `SIGHUP` on a configuration update; restart if the child exits;
- `SIGTERM` with a timeout on revoke and shutdown, then `SIGKILL`;
- restart unexpected exits with exponential backoff (1s doubling to 30s,
  reset after a stable run);
- `cmdServe` uses `signal.NotifyContext` so `docker stop` reaches `Close`.

A child that exits during shutdown is never restarted. A reload is best-effort;
the exit monitor is the recovery path, mirroring the systemd unit.

### Atomic configuration apply

Stage files, validate, promote the cert/key/blocklist with renames, and write the
final `config.yml` through the existing atomic writer before reloading or
starting Nebula. This closes the partial-read window that a separate reader
would hit and is correct for the in-process path as well.

### Bridge networking with a single transfer port

The compose service publishes:

- `${FNL_CLAIM_PORT}:${FNL_CLAIM_PORT}/tcp`
- `${FNL_TRANSFER_PORT}:${FNL_TRANSFER_PORT}/tcp`
- `${FNL_UDP_PORT}:${FNL_UDP_PORT}/udp`

All mappings are 1:1 because the transfer address and Nebula underlay are
derived from the configured numbers. One transfer port is enough because one
lighthouse instance serves one provider; the retainable range remains available
for native deployments. The admin listener stays on container loopback and is
reached with `docker compose exec`.

- **Why:** bridge avoids sharing the host network namespace and keeps the
  published surface explicit.
- **Trade-off:** Docker bypasses `ufw` for published ports, so the guide must use
  the cloud firewall or `DOCKER-USER`; UDP source-address preservation and
  hairpin behavior must be validated with real NAT'd peers.
- **Alternatives:** host networking (simpler firewall and UDP behavior, but the
  user chose bridge) remains the documented data-plane fallback.

### Non-root, hardened runtime

The image creates UID/GID 10001 and pre-creates the state directory with that
ownership before declaring the volume, so an empty named volume inherits it. The
container runs with `user`, `read_only`, a `/tmp` tmpfs, `cap_drop: ALL`,
`no-new-privileges`, `init: true`, and a 15-second stop grace period.

- **Why:** every bound port is above 1024 and Nebula has its TUN disabled, so no
  capability is needed; a fixed UID makes the named-volume contract reliable.
- **Trade-off:** bind mounts need a documented `chown`; the entrypoint cannot
  repair ownership without root.

### Truthful health via `fnl health`

Add a command that queries the admin `/status` endpoint and exits non-zero on a
connection error or non-200 response, without the `fnl status` disk fallback. The
healthcheck uses `CMD fnl health`; `curl` is not part of the runtime image.

- **Why:** `fnl status` can report healthy while `serve` is dead.
- **Alternative:** a TCP-only check proves the socket exists but not that the
  admin handler works.

### Per-arch image archives and a bundle

Build each architecture with `buildx --output type=docker` and a version build
argument that sets the binary version and OCI labels. A `dist-lighthouse` target
assembles `friendsnet-lighthouse-<version>-linux-<arch>/` with the image archive,
compose file, environment example, enrollment guide, and checksums, then tars it.
`make dist` remains binary-only and Docker-free.

- **Why:** per-arch `type=docker` archives load with `docker load` across classic
  and containerd daemons; a bundle is the only thing an operator copies to a VPS.
- **Alternative:** a multi-arch OCI archive requires a containerd-backed store and
  is less predictable for offline installs.

## Risks / Trade-offs

- **UDP source masking breaks NAT traversal** → validate with two devices behind
  different NATs; document `userland-proxy: false` and host networking as
  fallbacks. The control plane is unaffected.
- **Docker bypasses `ufw`** → the guide requires the cloud firewall or explicit
  `DOCKER-USER` rules; do not claim `ufw allow` is sufficient.
- **Claim URL in logs** → single-use, one-hour expiry, and `fnl claim-code`
  rotation; the guide says to treat it as a secret.
- **Auto-init on an unintended volume** → `FNL_AUTO_INIT=0` for strict
  deployments; initialization requires an explicit public host.
- **Restart storm from a crashing Nebula** → capped exponential backoff and a log
  line per attempt.
- **Supervision test depends on the host environment** → the systemd probe is a
  package-level function replaced in tests; container tests force the child path.
- **Non-root bind mount failures** → fail loudly with the expected UID and the
  documented `chown`; never fall back to root.
- **Single transfer port conflicts** → startup fails with the standard Docker
  port-allocation error; the operator changes `FNL_TRANSFER_PORT`.
- **IPv6 underlay** → IPv4 mapping by default; document the `[::]` mapping for
  IPv6-only hosts.

## Migration Plan

- Existing host and systemd installs are unaffected: no commands means no child
  when systemd is present, and the on-disk layout is unchanged.
- A state directory from a native install can be mounted into the container if
  it is owned by UID 10001; the guide documents `chown`.
- Deploy: load the bundle image, create `lighthouse.env`, `compose up -d`, read
  the claim URL, claim from the provider, approve with `compose exec`, verify
  with `fnl health` and `fnl status`.
- Rollback: stop compose, restore the previous image tag and state volume; the
  state format and ports are unchanged.
- `make dist` behavior and artifacts are unchanged; the lighthouse bundle is an
  additive target.
