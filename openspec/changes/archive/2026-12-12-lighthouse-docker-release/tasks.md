# Tasks

## 1. Lighthouse supervision and configuration

- [x] 1.1 Add supervision selection to the lighthouse instance: configured
      `nebula_*_command` values win, then a running systemd init delegates
      supervision, otherwise the instance supervises Nebula itself. Expose the
      systemd probe as a package-level function replaced in tests. Verify with
      unit tests covering all three branches.
- [x] 1.2 Implement the native child supervisor: start `nebula -config` only
      after config validation, `SIGHUP` on updates, `SIGTERM` with timeout on
      revoke and shutdown, and capped exponential restart after unexpected exit.
      Verify with a fake Nebula binary that records signals and exits, covering
      start, reload, stop, shutdown, and restart-backoff cases.
- [x] 1.3 Write the final `nebula/config.yml` through the atomic writer before
      starting or reloading Nebula. Verify with a test that an invalid update
      leaves the previous configuration byte-for-byte unchanged.
- [x] 1.4 Cancel the serve context on `SIGTERM`/`SIGINT` in `cmd/fnl` and stop
      the supervised child from `Close`. Verify with an instance test that
      cancelling the context stops the fake Nebula child before returning.
- [x] 1.5 Update `docs/lighthouse.md` for the supervision precedence, the
      container fallback, and the warning when systemd owns Nebula but no
      commands are configured. Verify the documented commands match the
      implemented flags and behavior.

## 2. Image, entrypoint, and health

- [x] 2.1 Rework `deploy/docker/Dockerfile.fnl`: copy `/nebula` from the
      digest-pinned `nebulaoss/nebula` build stage, stamp `VERSION` into the
      binary and OCI labels, create UID/GID 10001, pre-create the state directory
      with that ownership, drop `curl`, and set the entrypoint. Verify
      `docker build` succeeds and `fnl version`, `nebula -version`, and `id`
      report the expected values.
- [x] 2.2 Add the container entrypoint: initialize once when `state.json` is
      absent using the public-host and port environment, print the claim URL,
      and `exec fnl serve`; refuse with an actionable error when the host is
      missing or `FNL_AUTO_INIT=0`. Verify with an empty volume, an initialized
      volume, and a missing-host run.
- [x] 2.3 Add `fnl health`: query the loopback admin `/status`, exit zero only
      on success, print the connection error otherwise, and never fall back to
      local state. Verify with tests for the up and down cases and a compose
      healthcheck using the command.
- [x] 2.4 Write `docs/lighthouse-docker.md` covering image contents,
      environment variables, first-run and explicit initialization, claim URL
      retrieval and rotation, `docker compose exec` admin access, non-root and
      bind-mount ownership, health, and upgrade/backup. Verify every command
      against a locally built image.

## 3. Compose and published ports

- [x] 3.1 Replace `deploy/compose/lighthouse.yml` with an image-only bridge
      compose service using the environment-driven claim, transfer, and UDP
      mappings, the named state volume, non-root user, `read_only`, `/tmp`
      tmpfs, `cap_drop`, `no-new-privileges`, `init`, stop grace period, and the
      `fnl health` check. Verify `docker compose config` parses the file and the
      service starts on a clean host.
- [x] 3.2 Add `deploy/compose/lighthouse.env.example` with the public host,
      claim port, single transfer port, UDP port, instance name, and auto-init
      switch. Verify the example interpolates into `docker compose config`.
- [x] 3.3 Verify the published surface: claim, transfer, and UDP are reachable
      on the host with identical port numbers; the admin port is not published;
      operator commands work through `docker compose exec`; a transfer-port
      collision fails startup with a clear error.
- [x] 3.4 Finish `docs/lighthouse-docker.md` with firewall guidance
      (cloud firewall or `DOCKER-USER`, not `ufw` alone), the UDP/NAT caveat and
      host-network fallback, IPv6 mapping, multi-instance ports, and transfer
      port selection. Verify the documented firewall commands on a test host.

## 4. Release image and bundle

- [x] 4.1 Add a Make target that builds the lighthouse image per architecture
      with `buildx --output type=docker` and the version build argument. Verify
      each archive loads with `docker load` and reports the expected version.
- [x] 4.2 Add a `dist-lighthouse` target that assembles
      `dist/friendsnet-lighthouse-<version>-linux-<arch>/` with the image
      archive, compose file, environment example, enrollment guide, and
      checksums, then creates the tarball. Verify extraction, checksum
      verification, and that `docker load` works from the extracted archive.
- [x] 4.3 Keep `make dist` Docker-free and confirm it still produces the binary
      archives and `SHA256SUMS` on a host without Docker.
- [x] 4.4 Update `docs/release-checklist.md` with the image build, bundle
      checksum, non-root startup, health, and container smoke gates. Verify every
      checklist command runs as written.

## 5. Enrollment guide

- [x] 5.1 Write `docs/enrollment-guide.md` covering the VPS and firewall
      prerequisites, bundle load, lighthouse initialization and claim, provider
      initialization, network and CA fingerprints, the claim approval, invite
      creation, interactive and scripted device join, overlay verification,
      exposure, renewal, revocation, backup, upgrade, a second network, and a
      troubleshooting table. Verify the commands against a local stack and the
      shipped compose and environment files.
- [x] 5.2 Link the container and enrollment guides from `README.md` and
      `docs/deployment.md`, and reconcile `docs/quickstart.md` so it is the
      guest-facing path rather than a competing full walkthrough. Verify no
      command or path is duplicated with conflicting values.
- [x] 5.3 Verify the documented trust-anchor flow: `fn join --yes` requires both
      expected fingerprints, and the guide shows where to obtain each.

## 6. Container smoke test

- [x] 6.1 Add `scripts/smoke-lighthouse-image.sh` that builds or loads the
      image, starts it on an empty named volume, asserts non-root ownership,
      checks `fnl health`, rotates the claim code, restarts, and verifies state
      persistence and the absence of a Docker socket and added capabilities.
- [x] 6.2 Extend the script to exercise the bridge port contract and admin
      privacy, and to assert that container stop terminates within the grace
      period. Add a `make test-lighthouse-image` target and verify it passes on a
      clean Docker host.

## 7. Integration verification

- [x] 7.1 Run `go test ./... -count=1` and `go vet ./...`; all tests pass.
- [x] 7.2 Run `scripts/smoke.sh` and `scripts/smoke-lighthouse-image.sh`; both
      complete against clean temporary directories.
- [x] 7.3 Run `make test-e2e-docker`; when `/dev/net/tun` and `NET_ADMIN` are
      available, also run `make test-e2e-nebula`. Record any environment
      limitation instead of marking the task done.
- [x] 7.4 Run `openspec validate lighthouse-docker-release --strict` and
      resolve any spec warnings before archiving.

## Workflow follow-up

- Perform a fresh-VPS acceptance using only the release bundle and the
  enrollment guide; record the result as the deployment sign-off described in
  `docs/release-checklist.md`.
- Archive the change after review and verify the archived specs and docs.
