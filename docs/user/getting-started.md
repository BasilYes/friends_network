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

## 2. Install the binaries

Build with `make build`, or use the release tarballs and `deploy/install.sh`.
Installation details are in [../units/fnd/setup.md](../units/fnd/setup.md),
[../units/fnl/setup.md](../units/fnl/setup.md), and
[../units/fn/setup.md](../units/fn/setup.md).

## 3. Initialize the provider

```bash
fnd init
```

Save the provider ID, control-plane fingerprint, admin password, and TOTP secret.
The provider is then reachable only at its loopback console. See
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
fnl init --public-host lh1.example.net
fnl serve
fnl claim code
```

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
sudo systemctl enable --now friendsnet-agent
sudo systemctl enable --now friendsnet-nebula@<provider>-<network>
```

Interactive join shows the provider, network, both fingerprints, and endpoints
before enrolling. Non-interactive join requires both pins. See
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
