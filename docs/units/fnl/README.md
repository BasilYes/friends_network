# Lighthouse (`fnl`)

`fnl` runs on a stable public host. It waits for providers to claim it, then
serves the network's host-facing control plane: it authenticates devices, serves
provider-published encrypted state from a latest-only cache, relays invitation
acceptance over the provider's outbound tunnel, and runs one Nebula lighthouse
instance per binding.

## Boundaries

- **Loopback-only admin.** The operator endpoint binds `127.0.0.1:9444` and has
  no authentication. It must never be exposed; use an SSH forward.
- **Public listeners are exactly three.** Claim/tunnel TCP, the transfer TCP
  range, and the Nebula UDP range. Nothing else is bound publicly.
- **One binding, one Nebula process.** Each provider/network binding owns a
  transfer port, a UDP port, a cache, an invite table, observations, a
  configuration directory, a Nebula process, and a tunnel.
- **No plaintext and no tokens.** The lighthouse stores and serves opaque
  provider-signed, host-encrypted envelopes. It never decrypts state and never
  parses or stores an invite token.
- **Unprivileged by default.** It runs as an ordinary user from
  `$XDG_DATA_HOME/friendsnet/lighthouse`; the release bundle installer writes the
  systemd user unit. Configuration is a hand-written `config.json`, and the first
  `fnl serve` creates `state.json`. Its Nebula processes are children of the
  user service, so no root unit and no `nebula_*_command` are needed.

## Pages

- [setup.md](setup.md) — install, configure, run, firewall.
- [state.md](state.md) — on-disk layout, bindings, Nebula material, cache.
- [deploy-docker.md](deploy-docker.md) — raw Lighthouse Docker image archives and compose/env fetched by the bootstrap script.
- [calls/cli.md](calls/cli.md) — every `fnl` command.
- [calls/admin-http.md](calls/admin-http.md) — the seven loopback admin routes.
- [calls/claim.md](calls/claim.md) — provider claim admission.
- [calls/tunnel.md](calls/tunnel.md) — the provider control stream.
- [calls/transfer.md](calls/transfer.md) — host state and enrollment.

The binding lifecycle is shown in
[../../processes/claim.md](../../processes/claim.md) and
[../../processes/enrollment.md](../../processes/enrollment.md).
