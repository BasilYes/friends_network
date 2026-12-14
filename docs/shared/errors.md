# Errors

The uniform error envelope is:

```json
{
  "code": "incompatible_version",
  "message": "unsupported API version \"0\"; this provider supports 1",
  "supported_version": "1"
}
```

`supported_version` is present only for `incompatible_version`. `message` is
intended for a human; callers branch on `code`.

## Codes

| Code | Meaning |
| --- | --- |
| `bad_request` | The request could not be decoded or fails a structural rule. |
| `unauthorized` | Authentication failed: preamble, signature, device key, or decryption. |
| `forbidden` | The request is authenticated but not allowed for this provider, network, lighthouse, or operator decision. |
| `not_found` | The named object or cached entry does not exist at this endpoint. |
| `conflict` | The request collides with existing state: duplicate binding, replayed nonce, or an already-consumed invite. |
| `expired` | The named object is expired: invite, claim code, or CA. |
| `used` | The one-time object was already consumed. |
| `incompatible_version` | The peer speaks an API version this component does not support; `supported_version` names what it does. |
| `rate_limited` | A configured attempt or connection limit was reached. |
| `unavailable` | A dependency is not currently reachable, for example the provider tunnel during enrollment. |
| `internal` | The component failed to complete an operation that was otherwise valid. |

## Where the envelope appears

- Host `state` refusals: inside `StateResult.error`.
- Host `enroll` refusals: inside `EnrollmentReply.error`, or inside the sealed
  `EnrollmentResult.error` when the provider made the decision.
- Claim `/v1/claim`: as the HTTP response body with the matching status.
- Tunnel control responses: `ProvisionResult{ok:false, message}` rather than the
  error envelope, because the tunnel carries a control result, not an API
  response.

An agent compares `api_version` against `1` before sending and treats
`incompatible_version` as actionable: it reports the supported version instead
of retrying.
