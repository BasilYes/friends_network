# Call index

Every addressable interface between components and operators, with the page that
owns it. A call page lives with the unit that owns the socket; callers link to
it. Payload schemas live under `shared/`.

| Call | Owner page | Callers | Processes |
| --- | --- | --- | --- |
| Claim | [fnl/calls/claim.md](../units/fnl/calls/claim.md) | fnd | [claim](../processes/claim.md) |
| Provider tunnel | [fnl/calls/tunnel.md](../units/fnl/calls/tunnel.md) | fnd | [state-publication](../processes/state-publication.md), [renewal](../processes/renewal.md), [revocation](../processes/revocation.md), [ca-rotation](../processes/ca-rotation.md), [activity-reporting](../processes/activity-reporting.md) |
| Transfer: state | [fnl/calls/transfer.md](../units/fnl/calls/transfer.md) | fn | [state-publication](../processes/state-publication.md), [renewal](../processes/renewal.md), [revocation](../processes/revocation.md) |
| Transfer: enroll | [fnl/calls/transfer.md](../units/fnl/calls/transfer.md) | fn | [enrollment](../processes/enrollment.md) |
| Enrollment reply | [fnd/calls/relay-reply.md](../units/fnd/calls/relay-reply.md) | fnl | [enrollment](../processes/enrollment.md) |
| Lighthouse admin HTTP | [fnl/calls/admin-http.md](../units/fnl/calls/admin-http.md) | operator | [claim](../processes/claim.md), [revocation](../processes/revocation.md) |
| Lighthouse CLI | [fnl/calls/cli.md](../units/fnl/calls/cli.md) | operator | [claim](../processes/claim.md), [revocation](../processes/revocation.md) |
| Provider admin HTTP | [fnd/calls/admin-http.md](../units/fnd/calls/admin-http.md) | operator | [claim](../processes/claim.md), [ca-rotation](../processes/ca-rotation.md), [identity-rotation](../processes/identity-rotation.md), [revocation](../processes/revocation.md) |
| Provider CLI | [fnd/calls/cli.md](../units/fnd/calls/cli.md) | operator | [claim](../processes/claim.md), [ca-rotation](../processes/ca-rotation.md), [identity-rotation](../processes/identity-rotation.md), [revocation](../processes/revocation.md) |
| Agent CLI | [fn/calls/cli.md](../units/fn/calls/cli.md) | operator | [enrollment](../processes/enrollment.md), [exposure](../processes/exposure.md), [reconciliation](../processes/reconciliation.md) |

## Shared formats

| Format | Page |
| --- | --- |
| Framing | [framing.md](framing.md) |
| Host authentication | [host-auth.md](host-auth.md) |
| Error envelope and codes | [errors.md](errors.md) |
| Overlay addressing | [overlay-addressing.md](overlay-addressing.md) |
| Invite token and link | [invite-token.md](invite-token.md) |
| Sealed boxes | [sealed-box.md](sealed-box.md) |
| State envelope | [state-envelope.md](state-envelope.md) |
| State document | [state-document.md](state-document.md) |
| Claim messages | [claim-messages.md](claim-messages.md) |
| Tunnel messages | [tunnel-messages.md](tunnel-messages.md) |
| Enrollment messages | [enrollment-messages.md](enrollment-messages.md) |
| Exposure format | [expose-format.md](expose-format.md) |

## Test fixtures

The machine-readable examples stay in [`../examples/`](../examples/) and are
parsed by `docs/docs_test.go`:

- [`invite.json`](../examples/invite.json)
- [`state.json`](../examples/state.json)
- [`claim-response.json`](../examples/claim-response.json)
- [`agent-config.json`](../examples/agent-config.json)
- [`expose.yaml`](../examples/expose.yaml)

## API version

All components speak API version `1` (`apiv1.Version`). A peer that speaks
another version receives `incompatible_version` with `supported_version`; see
[errors.md](errors.md).
