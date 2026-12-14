# Design

## Context

See `proposal.md` - Why. Constraints that shape the approach:

- `AGENTS.md` treats `docs/` as part of the contract, and `docs/docs_test.go`
  parses `docs/examples/` (it hardcodes `filepath.Join("examples", name)`).
  `go test ./docs` is a release gate.
- Nothing in Go code, the Makefile's `dist` target, or the scripts references a
  doc path *except* `make dist-lighthouse`, which copies `docs/provider.md`,
  `docs/agent.md`, `docs/lighthouse.md`, and `docs/lighthouse-docker.md` flat
  into the offline bundle and lists those four names in `SHA256SUMS`.
- Call topology is bipartite, not unit-local: `fn -> fnl` (transfer),
  `fnd -> fnl` (claim, tunnel), `fnl -> fnd` (relay stream opened by fnl), and
  `fnl` reports `host_observed` on the tunnel it owns.
- `fnd` subcommands open the SQLite database and `master.key` directly
  (`cmd/fnd/main.go:121`), independent of `fnd serve`. The provider therefore has
  two admin surfaces over one state directory.
- `fn` has no listener of any kind (`net.Listen` appears nowhere in
  `internal/agent` or `cmd/fn`); its interface is its CLI plus files.
- No file in `docs/` uses Mermaid today; `context/nebula.md` is the only design
  reference and uses prose plus ASCII.
- There are two distinct framings, and `api-v1.md` currently presents one of them
  as if it were universal. `internal/hostwire` frames a 4-byte big-endian length
  with `MaxMessage = 8 << 20` (host <-> transfer endpoint <-> provider relay);
  `internal/tunnel` frames a 13-byte header (type, stream ID, length) with
  `MaxFrameSize = 1 << 20` (the `fnd` <-> `fnl` HTTP/2 tunnel), which is
  undocumented today. `shared/framing.md` must describe both by name.

## Goals / Non-Goals

**Goals:**

- One canonical home per fact, with links everywhere else, enforced structurally
  by a test.
- A reader can answer "what does fnl do with a claim" or "which unit terminates
  this call" in one hop from the index.
- Every addressable interface becomes documented: 3 CLIs, the provider's 19 admin
  routes, the lighthouse's 6 admin endpoints (plus its catch-all), and both
  on-disk state layouts.
- Mermaid flows for every cross-unit process, each readable as text too.
- Docs describe only the current state.

**Non-Goals:**

- No behavioral change to `fnd`, `fnl`, or `fn`; no spec delta (`skip_specs`).
- No generated documentation, no doc site, no MkDocs/Docusaurus, no link checker
  beyond the in-repo test.
- No prose-quality rules (tone, voice) and no automated detection of duplicated
  *prose* - only duplicated *structure* is caught.
- Not rewriting `docs/examples/` fixtures or `docs/docs_test.go`.

## Decisions

**D1. Four doors plus an index; orphans get a subfolder.** `units/`,
`processes/`, `shared/`, `user/`, with `docs/README.md` as the only entry point.
`integration-tests.md` and `release-checklist.md` are neither unit, process,
format, nor user guide, so they go to `shared/project/`. Alternative: a fifth
`dev/` door - rejected because it invites a sixth and because both files are
small. Alternative: leaving them flat at `docs/` root - rejected because the root
then has no rule.

**D2. A call is owned by the unit that owns its socket.** The owner page carries
transport, authentication, admission, sequencing, and failure modes. Every other
unit links to it. Alternative: owner = caller - rejected, because
`state`/`enroll` would then live in `units/fn/` and duplicate the listener's
admission rules with `claim`. Alternative: owner = payload author - rejected,
because provider-authored state is served by fnl and the page would claim fnl
authors it.

**D3. Call pages are two layers: owner-local transport, shared payload.** Any
schema crossing a unit boundary has two writers, so it lives in `shared/`:
`host-auth`, `state-envelope`, `state-document`, `sealed-box`, `invite-token`,
`claim-messages`, `tunnel-messages`, `enrollment-messages`, `framing`, `errors`,
`overlay-addressing`, `expose-format`. Alternative: a complete contract per call
page - rejected because the 8 MiB frame limit, the preamble, and the error
taxonomy would be restated six times.

**D4. `transfer` is one page with two `purpose` sections.** State and enroll
share one listener, one preamble, one nonce cache, and one five-minute window;
splitting them duplicates admission. `purpose` selects the section.

**D5. Enrollment has two call pages because it has two byte-level owners.**
`units/fnl/calls/transfer.md` covers fnl's admission and its
never-parse, never-store relay (including `InviteRelayHeader` and the opaque copy).
`units/fnd/calls/relay-reply.md` covers the fnd-terminated reply
(`EnrollmentReply`, `EnrollmentResult`, invite deletion). `processes/enrollment.md`
links both. Alternative: one `enroll.md` under fnl - rejected because it would
document a contract fnl is contractually forbidden to parse.

**D6. `host_observed` is a tunnel message type, not its own call.** It rides
fnl's `CONNECT /tunnel`, so it is documented in
`units/fnl/calls/tunnel.md` and in `shared/tunnel-messages.md`; the provider-side
binding rules ("apply only within the tunnel's network") live in
`units/fnd/README.md` and `processes/activity-reporting.md`.

**D7. Each unit page set is `README` + `setup` + `state` + `calls/`.** `README`
is identity and boundaries; `setup` is the folder-1 install/init/run guide;
`state` is the on-disk layout. `fnl` additionally gets `deploy-docker.md`
(container-specific, still unit-specific). Only `fnd` and `fnl` have databases;
`units/fn/state.md` documents files and modes (`config.json`, key files `0600`,
`expose.yaml`, TUN), not tables. Because `fnd`'s CLI and admin HTTP both write
the same database, `units/fnd/state.md` is explicitly the contract *between*
`calls/cli.md` and `calls/admin-http.md`, and must state how concurrent access
behaves.

**D8. Mermaid only in `processes/`, always with a text lead-in.** Each sequence
diagram is preceded by a three-to-five line plain-text flow so the page is
usable in a terminal or a plain viewer. One diagram per scenario; failure
branches get their own small diagram rather than a 30-message monolith. Target
<= 12 messages per diagram; past that it is two processes. Unit pages carry no
diagrams - they carry tables.

**D9. Current state only.** Pages are overwritten, never appended. No changelog,
no "previously"/"legacy", no roadmap. `units/fnd/state.md` describes the
post-migration schema; migration order and versions stay in
`internal/provider/migrations.go`. Behavior that exists for compatibility but is
current (fnl accepting a missing `X-Friendsnet-Network` header when exactly one
binding matches) is stated as a rule, not as history.

**D10. `docs/layout_test.go` enforces structure only.** Assertions: (a) every
page named in `shared/api.md` exists; (b) every `units/*/calls/*.md` on disk is
named in `shared/api.md`; (c) if `processes/P.md` links `units/U/calls/C.md`,
then `C.md`'s `Processes:` line names `P.md`, and vice versa; (d) every relative
link under `docs/` resolves. Explicitly *not* asserted: "every process links at
least one call" (`exposure` and `reconciliation` legitimately have none), and no
content scanning for restated constants - that would be brittle and would fail
on legitimate examples.

**D11. `docs_test.go` and `docs/examples/` do not move.** Both hardcode each
other; keeping them avoids touching a release gate. `shared/api.md` links to
`../examples/*.json` for the fixtures instead of relocating them.

**D12. Old files are deleted, not stubbed.** `api-v1.md`, `provider.md`,
`lighthouse.md`, `lighthouse-docker.md`, `agent.md`, `certificate-lifecycle.md`,
and `exposure.md` are removed once their content is redistributed. `AGENTS.md`
lines 10 and 59 and the `README.md` doc list are rewritten to name the new homes.
Alternative: keep `api-v1.md` as a redirect stub - rejected because a stub is
neither a call nor a format and would violate the owner rule; the in-repo
references are the only consumers and they are updated in the same change.

**D13. `make dist-lighthouse` ships the docs tree instead of four flat files.**
The offline bundle exists for hosts without internet access, so it must carry the
whole doc set: copy `docs/` (excluding `*_test.go`) into `$$dir/docs/` and hash
the copied tree in sorted order rather than naming four files.

Page inventory (47 pages):

```
docs/README.md

units/fnd/  README setup state         calls/cli admin-http relay-reply
units/fnl/  README setup state deploy-docker  calls/cli admin-http claim tunnel transfer
units/fn/   README setup state         calls/cli

processes/  enrollment claim state-publication renewal revocation
            ca-rotation identity-rotation reconciliation exposure activity-reporting

shared/     api framing host-auth errors overlay-addressing invite-token
            sealed-box state-envelope state-document claim-messages
            tunnel-messages enrollment-messages expose-format
shared/project/  test-catalog release-checklist

user/       getting-started join-a-device
```

## Risks / Trade-offs

- [Mermaid does not render in terminals or some viewers] -> every diagram has a
  text lead-in; unit pages stay diagram-free.
- [47 pages drift faster than 10] -> canonical-home rule, `shared/api.md`, and
  the bidirectional link test. Prose duplication remains unenforced and is
  accepted as a review responsibility.
- [Deleting `api-v1.md` breaks a reference we cannot see] -> all in-repo
  references are updated in the same change and the release bundle now ships the
  full tree; if an external consumer surfaces later, a redirect page can be added
  then.
- [`make dist-lighthouse` is only exercisable with Docker] -> the copy and
  `SHA256SUMS` logic is verified by inspecting the produced directory; the task
  does not require running the image build.
- [Link test produces false positives on links inside fenced code or fixtures] ->
  the test parses markdown links only, skips fenced blocks, external URLs, and
  `examples/` payloads.
- [Restating a shared constant in a call page is easier than linking] -> the
  review checklist names `framing`, `host-auth`, `errors`, and port tables as
  link-only.
- [Two admin surfaces over one database is undocumented behavior today] ->
  `units/fnd/state.md` must state the concurrency behavior rather than omit it;
  if that behavior is undefined in code, the doc says so plainly and the gap is
  recorded as a follow-up rather than invented.

## Migration Plan

1. `shared/` format pages first (leaf facts that call pages link to), then
   `shared/api.md` as the growing index.
2. Call pages in owner folders; populate `shared/api.md` as each lands.
3. Unit `README`/`setup`/`state` pages.
4. `processes/` with Mermaid, linking calls.
5. `user/`.
6. `docs/README.md`, then `README.md`, `AGENTS.md`, and the `Makefile`
   `dist-lighthouse` copy block.
7. Delete the seven superseded files.
8. Add `docs/layout_test.go`; run `go test ./docs` and `make test`.

Rollback: single revert. No runtime artifact, no binary, and no deployment
changes; the only external-facing effect is the release bundle's doc layout.
