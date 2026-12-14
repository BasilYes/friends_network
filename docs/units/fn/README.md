# Device agent (`fn`)

`fn` holds device and Nebula keys, joins independent providers, reconciles typed
state from a lighthouse cache into per-membership Nebula instances, renders
device-owned exposure, and keeps health local. It targets Linux with systemd.

## Boundaries

- **The only privileged component.** It creates TUN devices and signals Nebula
  units, so the installed agent runs as a root-owned system service. The provider
  and lighthouse run unprivileged.
- **No listener.** `fn` binds no socket and exposes no remote API. Its interface
  is its CLI plus the files in its directory.
- **Key custody.** The device Ed25519 key and every membership Nebula private key
  are generated locally and never leave the device. Only public keys travel.
- **No provider contact.** The agent talks to lighthouse transfer endpoints. It
  never dials the provider and never requests renewal; renewals arrive as newer
  cached revisions.
- **Device-owned policy.** Provider exposure hints are recorded but never applied
  without a local edit; `expose.yaml` is authoritative.

## Pages

- [setup.md](setup.md) — install, join, boot service, guardrails, leave.
- [state.md](state.md) — filesystem layout, configuration, key permissions.
- [calls/cli.md](calls/cli.md) — every `fn` command.

Enrollment is shown in [../../processes/enrollment.md](../../processes/enrollment.md),
reconciliation in
[../../processes/reconciliation.md](../../processes/reconciliation.md), and
exposure in [../../processes/exposure.md](../../processes/exposure.md).
