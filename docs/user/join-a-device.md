# Join a device

Calls: units/fn/calls/cli.md, units/fnd/calls/cli.md

This is the operator's checklist for adding one device. It links the detail
instead of restating it.

## Before you start

You need:

- a network with at least one registered lighthouse,
- the provider's control-plane fingerprint (`fnd identity show`),
- the network's active CA fingerprint (`fnd ca ls --network family`),
- a device with the agent installed, or the binary available for `sudo`.

## 1. Issue a single-use invite

```bash
fnd invite create --network family --name alice-laptop --groups friends --days 7
```

The command prints the link and its expiry. The invite is scoped to exactly one
designated lighthouse and works once; only its hash is stored, so the link cannot
be shown again. See [../units/fnd/calls/cli.md](../units/fnd/calls/cli.md) and
[../shared/invite-token.md](../shared/invite-token.md).

The console can create the same invite and shows the link once on the page that
created it; copy it before leaving.

## 2. Hand the link over safely

Send the link and the two fingerprints through a channel you trust. The
fingerprints are what make a leaked link insufficient: the device compares them
before it sends anything.

## 3. Join the device

Interactive:

```bash
sudo fn join 'friendsnet://join#...'
```

Confirm the provider, network, control-plane fingerprint, CA fingerprint,
endpoints, proposed name, and groups that it prints.

Non-interactive:

```bash
sudo fn join "$URL" --yes \
  --expected-cp sha256:... \
  --expected-ca 9f2c...
```

Both pins are mandatory with `--yes`. A missing or mismatched pin stops before
any network exchange. The enrollment path is
[../processes/enrollment.md](../processes/enrollment.md); installation and boot
setup are [../units/fn/setup.md](../units/fn/setup.md).

## 4. Confirm the services

The installer already enabled and started `friendsnet-agent.service`, so no
manual `systemctl` start or enable is needed. Applying the join automatically
enables and starts the membership's
`friendsnet-nebula@<provider>-<network>` unit through the configured
`enable_command`. The agent reconciles on a loop; the Nebula unit is the data
plane for that membership. Other memberships are separate units, and `fn leave`
disables and stops only the membership being removed.

## 5. Verify

```bash
fn status
fnd host ls --network family
```

- `fn status` shows the membership, assigned addresses, groups, certificate
  expiry, revision, instance state, endpoint in use, and effective exposure.
- `fnd host ls` shows the host as active and the applied revision after the
  first successful state fetch. A host is stale after the configured threshold
  without an observation.
- `fnl status` on the lighthouse shows the binding, transfer port, UDP port,
  tunnel state, and provisioning state.

## 6. Expose a service (optional)

```bash
sudo fn expose add --network family --service ssh --port 22 --proto tcp --allow friends
```

Only named groups or hosts can reach the port. The provider cannot add rules.
See [../processes/exposure.md](../processes/exposure.md).

## When something fails

| Symptom | Meaning and next step |
| --- | --- |
| `invite expired` | Issue a fresh invite; the old one cannot be revived. |
| `invite not found` or `unavailable` | The hash is not published here or the provider tunnel is down. Wait for the provider, then retry with the same unexpired invite. |
| Control-plane or CA fingerprint mismatch | Stop. The link or the expected pin is wrong; obtain the correct pin out of band. |
| `already has a membership` | The device already joined this provider/network. `fn leave provider/network` first if you intend to re-enroll. |
| Device gets IPv6 only | The agent reported an IPv4 prefix conflict; the membership is valid and IPv6-peers still connect. See [../shared/overlay-addressing.md](../shared/overlay-addressing.md). |
| Enrollment is refused after a provider restart | A used invite cannot be retried. Check whether the host exists with `fnd host ls` before issuing a new invite. |

## Removing a device

Revoke it at the provider:

```bash
fnd host revoke --id host_...
```

The certificate fingerprint enters that network's blocklist and the cached entry
is deleted. Because there is no central kill switch, revoke the device at every
provider it joined. See [../processes/revocation.md](../processes/revocation.md).
