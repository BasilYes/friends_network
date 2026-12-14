# Framing

Two length-prefixed framings exist. They are not interchangeable, and each is
confined to the interfaces named below.

## `hostwire`

Used between a host and a lighthouse transfer endpoint, and between the
lighthouse and the provider over one invitation-relay stream.

- Header: one 4-byte big-endian unsigned length.
- Payload: exactly that many bytes.
- Limit: `MaxMessage = 8 << 20` (8 MiB) per message.
- JSON documents are strict-decoded: unknown fields and trailing data are
  rejected.
- Blobs (sealed boxes, opaque acceptance frames) use the same header without a
  JSON layer.

A connection carries a sequence of messages in each direction. There is no
versioning, multiplexing, or keepalive at this layer.

## `tunnel`

Used only inside the HTTP/2 `CONNECT /tunnel` stream between a provider and a
lighthouse.

- Header: 13 bytes.
  - 1 byte frame type
  - 8 bytes stream ID, big-endian
  - 4 bytes payload length, big-endian
- Limit: `MaxFrameSize = 1 << 20` (1 MiB) per frame payload.
- Frame types: `open` (1), `data` (2), `close` (3), `control` (4), `ping` (5).
- Each side allocates stream IDs in increments of two from its own counter,
  starting at 2. The `open` frame is what tells the peer to attach a stream.
- `control` frames carry one leading byte: `0` request, `1` response. Control
  exchanges are serialized per tunnel and time out after 30 seconds.
- A relay stream is a byte stream inside the mux; the bytes a provider and a
  lighthouse exchange on it are `hostwire` messages.

## Which interface uses which

| Interface | Framing |
| --- | --- |
| Host ↔ transfer endpoint (`state`, `enroll`) | `hostwire` |
| Transfer endpoint ↔ provider relay stream | `hostwire` inside a `tunnel` stream |
| Provider ↔ lighthouse `CONNECT /tunnel` | `tunnel` frames |
| Provider ↔ lighthouse `/v1/claim` | ordinary HTTP/JSON |
| Lighthouse admin HTTP, provider admin HTTP | ordinary HTTP/JSON |
| CLI surfaces | none; a command calls a loopback admin endpoint or opens the state directory directly |

See [host-auth.md](host-auth.md) for the preamble carried in the first
`hostwire` message, and [tunnel-messages.md](tunnel-messages.md) for the control
payloads carried in `tunnel` control frames.
