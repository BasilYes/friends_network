# Claim messages

A provider claims a lighthouse over mutual TLS at the lighthouse's claim port.
The claim binds one provider network to that lighthouse instance and allocates
the binding's public ports.

## Request

`ClaimRequest` is sent as JSON to `POST /v1/claim` on the claim listener:

| Field | Meaning |
| --- | --- |
| `api_version` | `"1"`. |
| `code` | The operator-minted single-use claim code. |
| `provider_id`, `provider_name` | Provider identity and display name. |
| `control_plane_fingerprint` | Fingerprint of the provider certificate presented on the connection. |
| `network_id`, `network_name` | Network to bind. |
| `groups` | Optional requested groups. |

The connection must present a provider client certificate. The lighthouse takes
the control-plane fingerprint from the peer certificate and requires the request
body to describe a network it can bind.

## Response

`ClaimResponse` is returned only for an approved claim:

| Field | Meaning |
| --- | --- |
| `status` | `approved` on success. The message types also define `pending` and `rejected` for status reporting. |
| `claim_id` | This claim attempt. |
| `lighthouse_id` | The lighthouse's stable instance ID. |
| `lighthouse_name` | Display name. |
| `lighthouse_identity_key` | Base64 Ed25519 identity public key. |
| `lighthouse_nebula_key` | PEM Nebula public key. |
| `transfer_endpoint` | `{lighthouse_id, address, nebula_underlay}` for this binding. |
| `underlay` | The public UDP address assigned to this binding. |
| `udp_port` | The Nebula UDP port assigned to this binding. |
| `message` | Optional human text. |

The example is
[`../examples/claim-response.json`](../examples/claim-response.json).
`lighthouse_id` and `transfer_endpoint.lighthouse_id` are the instance ID, not a
provider-local registration ID.

## Admission

1. The claim listener requires TLS with a provider client certificate and rejects
   a request without one as `unauthorized`.
2. The API version must be `1`; otherwise the response is
   `incompatible_version` with `supported_version`.
3. A claim code must be active and the presented code's hash must match. No
   active code, a wrong code, or an expired code is refused. An expired code is
   cleared when it is noticed.
4. A network ID may be bound at most once per lighthouse instance. A duplicate
   claim is refused as `conflict` without touching the existing binding.
5. In approval mode, the claim becomes a pending claim and the operator decides.
   More than the configured number of pending claims is `rate_limited`.
6. Port allocation takes the first free transfer port and the first free UDP
   port from their configured ranges. Every binding owns both.

On success the claim code is cleared, the binding is persisted, the public
transfer listener starts immediately, and the response carries the new endpoint.

## Approval mode

With `claim_require_approval` enabled, the provider's request waits up to five
minutes while the operator runs `fnl claim accept` or `fnl claim reject`:

- Approval creates the binding and answers with the normal response.
- Rejection clears the claim code and answers `forbidden`.
- An approval-time failure (duplicate network, exhausted ports) is returned to
  the provider as a typed error.
- A timeout answers `unavailable`; the pending claim is discarded.

## Port allocation details

- The transfer port is taken from `transfer_port_start..transfer_port_end` and
  bound on the public interface. The transfer address is
  `<public_host>:<transfer_port>`.
- The UDP port is taken from `udp_port_start..udp_port_end` and is reserved for
  that binding's Nebula instance. The underlay is
  `<public_host>:<udp_port>`.
- Exhaustion is reported as `unavailable`, naming the exhausted range. Widening a
  range requires editing `config.json` and restarting `fnl serve`.

## Two identities

The provider stores a provider-local registration row (`lh_...`) for each claim
and the lighthouse's **instance ID** separately. The registration row is used by
`fnd lighthouse` commands, invite foreign keys, and tunnel management. The
instance ID is the wire audience in transfer endpoints, state's
`lighthouses[].id`, provisioning's static host map, and host-authentication
preambles.
