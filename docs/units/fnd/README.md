# Provider (`fnd`)

`fnd` is the self-hosted control plane for one operator's networks. It owns
per-network CAs, invite tokens, host inventory, renewal, revocation, CA rotation,
audit, and lighthouse registrations.

## Boundaries

- **No device listener.** The provider binds exactly one listener: its
  administration console on the configured `admin_addr` (`127.0.0.1:8444` by
  default). It serves HTTPS by default with an auto-generated self-signed
  certificate; explicit plaintext is allowed only on loopback or behind an
  HTTPS reverse proxy identified by `admin_public_url`. There is no host-facing
  API, no inbound host port, and no provider device TLS a device can dial.
- **Publish-only peer.** The provider connects outbound to lighthouses, publishes
  provider-signed, host-encrypted state, and receives only observations and
  invitation-relay streams on those outbound tunnels.
- **Hosts reach it only through a lighthouse.** Enrollment acceptance is relayed
  by the designated lighthouse; cached state is served by any advertised
  lighthouse transfer endpoint.
- **Unprivileged by default.** The provider runs as the invoking user from
  `$XDG_DATA_HOME/friendsnet/provider`; the release bundle installer writes the
  systemd user unit, and `fnd init` only creates state.
- **All secrets are local.** `master.key` unwraps the CA, control-plane, and
  admin TLS private keys. Neither the database nor a backup without the master
  key can sign anything or serve the stored admin TLS identity.

## Pages

- [setup.md](setup.md) — install, initialize, run, environment, backup.
- [state.md](state.md) — directory layout, database tables, key protection,
  concurrency, backup semantics.
- [calls/cli.md](calls/cli.md) — every `fnd` command.
- [calls/admin-http.md](calls/admin-http.md) — the admin console (HTTPS by
  default) and its 19 routes.
- [calls/relay-reply.md](calls/relay-reply.md) — the provider end of enrollment.

The provider's place in the control plane is shown in
[../../processes/state-publication.md](../../processes/state-publication.md) and
[../../processes/enrollment.md](../../processes/enrollment.md).
