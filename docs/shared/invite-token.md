# Invite token and link

An invite is a single-use trust bootstrap. The provider prints a link, the device
agent parses it locally, and only a hash of the token is ever stored.

## Link shape

```text
friendsnet://join#<base64url(invite json)>
```

The payload is base64url without padding (`base64.RawURLEncoding`) and lives in
the URL fragment, so it is not sent to a web server when the link is opened.
Parsing accepts a bare payload, any link whose fragment carries the payload, or a
URL whose fragment is the payload. The invite scheme itself is a constant
(`friendsnet://join#`), not a real network protocol.

## Payload fields

The payload is a strict-decoded `apiv1.Invite`. Unknown fields make it invalid.

| Field | Meaning |
| --- | --- |
| `api_version` | `"1"`. |
| `token` | The raw single-use token, 32 random bytes encoded base64url (43 characters). |
| `provider_id`, `provider_name` | Provider identity and display name. |
| `network_id`, `network_name` | Target network. |
| `control_plane_fingerprint` | Provider control-plane SPKI fingerprint, shown before enrollment. |
| `control_plane_public_key` | Provider Ed25519 signing key, base64 raw. Pinned by the agent to verify cached state. |
| `ca_fingerprint` | Fingerprint of the network's active CA, shown before enrollment. |
| `invite_encryption_public_key` | One-time X25519 public key for this invite. |
| `transfer_endpoints` | Exactly one endpoint: the designated lighthouse and its address. |
| `proposed_name` | Optional host name suggestion. |
| `proposed_groups` | Optional group suggestions. |
| `expires_at` | Expiry timestamp. |
| `exposure_hints` | Advisory exposure suggestions; never applied automatically. |

The example fixture is [`../examples/invite.json`](../examples/invite.json).

## Validation

`invite.Validate` requires an API version of `1`, a token, provider and network
IDs, both trust fingerprints, the provider signing key, the one-time encryption
key, and exactly one complete transfer endpoint. It rejects an invite whose
expiry has passed. The agent additionally requires its expected fingerprints to
match when they are supplied.

## Token semantics

- The provider generates the token with 256 bits of entropy and stores only its
  hex SHA-256 (`token_hash`). The raw token appears in the link, the invite's
  encrypted acceptance, and nowhere else.
- An invite is scoped to exactly one designated lighthouse and one network. Its
  hash and expiry are published to that lighthouse before the link is returned,
  and the provider only publishes it if the network already has a registered
  lighthouse.
- Enrollment consumes the invite: the provider marks it used and clears the
  encrypted private key only after a successful enrollment. A failed or refused
  enrollment leaves the invite usable until it expires or is revoked.
- An invite is terminal when used, revoked, or expired. A terminal invite's hash
  is deleted from the lighthouse cache; a used invite cannot be replayed.
- Invite creation defaults to seven days; `fnd invite create --days` changes the
  lifetime. Revocation is by invite ID and also deletes the published hash.

## Claim links are different

Lighthouse claim links use `friendsnet-lighthouse://claim?...` with a host, port,
TLS pin, and short claim code. They are operator-to-provider bootstrap links, not
invites, and are documented in
[../units/fnl/calls/claim.md](../units/fnl/calls/claim.md).
