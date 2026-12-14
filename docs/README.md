# friendsnet documentation

Four doors, one fact per page, links everywhere else.

| Door | For | Start with |
| --- | --- | --- |
| [units/](units/) | Reference for one component: what it is, how it runs, what it stores, every call it owns. | [units/fnd/](units/fnd/), [units/fnl/](units/fnl/), [units/fn/](units/fn/) |
| [processes/](processes/) | End-to-end flows with Mermaid sequence diagrams. | [processes/claim.md](processes/claim.md), [processes/enrollment.md](processes/enrollment.md) |
| [shared/](shared/) | Wire formats, crypto, addressing, error codes, and the call index. | [shared/api.md](shared/api.md) |
| [user/](user/) | Task-oriented journeys for operators. | [user/getting-started.md](user/getting-started.md) |

## Where to start

- **Operator deploying a mesh:** [user/getting-started.md](user/getting-started.md),
  then the provider, lighthouse, and agent setup pages. Every built-in default
  is collected in [user/defaults.md](user/defaults.md).
- **Integrator or implementer:** [shared/api.md](shared/api.md) for every call,
  [shared/framing.md](shared/framing.md) for the two framings, and the owner page
  for the interface you are implementing.
- **Contributor:** [units/](units/) for component boundaries and
  [shared/project/test-catalog.md](shared/project/test-catalog.md) for the test
  tiers. Release gates are in
  [shared/project/release-checklist.md](shared/project/release-checklist.md).

## Units

| Unit | Binary | Pages |
| --- | --- | --- |
| Provider | `fnd` | [README](units/fnd/README.md), [setup](units/fnd/setup.md), [state](units/fnd/state.md), [CLI](units/fnd/calls/cli.md), [admin HTTP](units/fnd/calls/admin-http.md), [relay reply](units/fnd/calls/relay-reply.md) |
| Lighthouse | `fnl` | [README](units/fnl/README.md), [setup](units/fnl/setup.md), [state](units/fnl/state.md), [container](units/fnl/deploy-docker.md), [CLI](units/fnl/calls/cli.md), [admin HTTP](units/fnl/calls/admin-http.md), [claim](units/fnl/calls/claim.md), [tunnel](units/fnl/calls/tunnel.md), [transfer](units/fnl/calls/transfer.md) |
| Device agent | `fn` | [README](units/fn/README.md), [setup](units/fn/setup.md), [state](units/fn/state.md), [CLI](units/fn/calls/cli.md) |

## Processes

- [claim](processes/claim.md) — lighthouse binds a provider network.
- [enrollment](processes/enrollment.md) — device redeems an invite.
- [state-publication](processes/state-publication.md) — revisioned cache updates and host fetch.
- [renewal](processes/renewal.md) — provider-push renewal and expiry recovery.
- [revocation](processes/revocation.md) — host, invite, and lighthouse revocation.
- [ca-rotation](processes/ca-rotation.md) — trust-bundle rollover.
- [identity-rotation](processes/identity-rotation.md) — control-plane key rotation.
- [reconciliation](processes/reconciliation.md) — device apply loop.
- [exposure](processes/exposure.md) — device-owned firewall exposure.
- [activity-reporting](processes/activity-reporting.md) — observed fetch activity.

## Rules

- A call page lives with the unit that owns the socket; callers link to it.
- Payload schemas live in [shared/](shared/); a call page carries transport and
  admission only.
- Mermaid diagrams exist only under [processes/](processes/) and always follow a
  short plain-text lead-in.
- Documentation describes the current state only. There is no changelog.
- `docs/layout_test.go` enforces the index, call/process links, and relative
  links. `docs/docs_test.go` parses the fixtures under
  [examples/](examples/).
