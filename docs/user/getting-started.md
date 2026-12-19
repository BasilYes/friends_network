# Getting started

Calls: units/fnl/calls/cli.md, units/fnd/calls/cli.md, units/fn/calls/cli.md

This page is a route, not a reference. Each step points at the page that owns
the detail.

## 1. Decide the three roles

- **Provider (`fnd`)** — yours, self-hosted, unprivileged. Owns networks, CAs,
  invites, and host inventory.
- **Lighthouse (`fnl`)** — a public host with a stable address. Serves cached
  state and relays enrollment.
- **Device (`fn`)** — each Linux machine that joins. The only privileged
  component.

## 2. Fetch and install the components

From a fresh dedicated directory, use the project's bootstrap script to
download and verify the latest release files for the shape you need:

```bash
./get-friendsnet.sh systemd
# or, on a Lighthouse Docker host:
./get-friendsnet.sh lighthouse-docker
```

With no selection on a terminal the script shows a menu; off a terminal pass
`systemd` or `lighthouse-docker`. It detects `amd64`/`arm64` from `uname -m`
(override with `--arch amd64|arm64`), verifies release assets against the
release-wide `SHA256SUMS`, stages the files flat in the current directory, and
prints the next commands. The script itself never runs `install.sh`,
`systemctl`, `sudo`, or `docker`.

For the Systemd shape, the script stages `fnd`, `fn`, `fnl`, `install.sh`, and
`systemd/` flat in the current directory. Select the components you need:

```bash
./install.sh fnd fnl    # unprivileged user services, enabled but not started
./install.sh fn         # device agent, enabled and started; asks for sudo only for the system phase
```

`install.sh` with no arguments on a terminal offers a component picker, and
positional names or `--components` work in scripts. Alternatively, extract the
binary release bundle manually:

```bash
tar xzf friendsnet-linux-amd64.tar.gz
cd friendsnet-linux-amd64
./install.sh fnd fnl
./install.sh fn
```

The binary bundle contains the binaries, the installer, and the systemd unit
templates; no source checkout is required. Installation details are in
[../units/fnd/setup.md](../units/fnd/setup.md),
[../units/fnl/setup.md](../units/fnl/setup.md), and
[../units/fn/setup.md](../units/fn/setup.md).

For the Lighthouse Docker shape, the script stages the raw
`friendsnet-lighthouse-linux-<arch>.tar` image archive, `compose.yml`, and
`lighthouse.env.example` in the current directory. Continue with `docker load
-i`, copy `lighthouse.env.example` to `.env`, edit `FNL_PUBLIC_HOST` and ports,
then `docker compose up -d`; claim and health steps are in
[../units/fnl/deploy-docker.md](../units/fnl/deploy-docker.md#first-run).

## 3. Initialize the provider

```bash
fnd init
```

Save the provider ID, control-plane fingerprint, admin password, and TOTP secret.
Then start the installed user unit:

```bash
systemctl --user start friendsnet-provider.service
```

The provider's admin console listens on the configured admin address
(`127.0.0.1:8444` by default) and serves HTTPS with a self-signed certificate by
default. `fnd serve` prints the URL, certificate fingerprint, and SANs; verify
the fingerprint before accepting the certificate in a browser. Plain HTTP is
limited to loopback or to a non-loopback listener behind an HTTPS reverse proxy
configured with `admin_public_url`. See
[../units/fnd/setup.md](../units/fnd/setup.md).

## 4. Create a network

```bash
fnd network create --name family
```

This picks random dual-stack prefixes and an active CA. The command and its
output are documented in [../units/fnd/calls/cli.md](../units/fnd/calls/cli.md);
addressing rules are in
[../shared/overlay-addressing.md](../shared/overlay-addressing.md).

## 5. Start the lighthouse and claim it

On the public host:

```bash
# config.json in ~/.local/share/friendsnet/lighthouse:
# {"public_host": "lh1.example.net"}
systemctl --user start friendsnet-lighthouse-lh1
fnl claim code
```

The first `fnl serve` creates `state.json` from the hand-written config; there is
no separate initialization command.

On the provider:

```bash
fnd lighthouse claim --network family '<claim-url>'
```

The claim binds the network to that lighthouse and allocates its ports. The
sequence is [../processes/claim.md](../processes/claim.md); setup is
[../units/fnl/setup.md](../units/fnl/setup.md).

## 6. Create an invite

```bash
fnd invite create --network family --name alice-laptop --days 7
```

The printed link is single-use and scoped to the designated lighthouse. Keep it
out of logs and chat history. Format and semantics are in
[../shared/invite-token.md](../shared/invite-token.md); the operator workflow is
[join-a-device.md](join-a-device.md).

## 7. Join the first device

```bash
sudo fn join 'friendsnet://join#...'
# or non-interactively, with both pins:
sudo fn join "$URL" --yes --expected-cp sha256:... --expected-ca ...
```

Interactive join shows the provider, network, both fingerprints, and endpoints
before enrolling. Non-interactive join requires both pins. The installer already
enabled and started `friendsnet-agent.service`, and the join automatically
enables and starts the membership's
`friendsnet-nebula@<provider>-<network>` unit; no manual `systemctl start` or
`systemctl enable` is required. See
[../units/fn/setup.md](../units/fn/setup.md) and
[../processes/enrollment.md](../processes/enrollment.md).

## 8. Verify

```bash
fn status
fnd host ls --network family
```

`fn status` shows the membership, certificate expiry, revision, instance state,
and effective exposure. `fnd host ls` shows the host as active after its first
state fetch and reports the applied revision. Health details stay local.

## 9. Expose a service when needed

```bash
sudo fn expose add --network family --service ssh --port 22 --proto tcp --allow friends
```

Exposure is device-owned and local; no provider approval is involved. See
[../processes/exposure.md](../processes/exposure.md) and
[../shared/expose-format.md](../shared/expose-format.md).

## 10. Operate it

- Provider backup: [../units/fnd/setup.md](../units/fnd/setup.md#backup).
- Provider on-disk state: [../units/fnd/state.md](../units/fnd/state.md).
- Lighthouse state and backup: [../units/fnl/state.md](../units/fnl/state.md).
- Renewal, revocation, rotation:
  [../processes/renewal.md](../processes/renewal.md),
  [../processes/revocation.md](../processes/revocation.md),
  [../processes/ca-rotation.md](../processes/ca-rotation.md).
- Every interface: [../shared/api.md](../shared/api.md).
