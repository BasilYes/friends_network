# Proposal

## Why

`docs/` is a flat set of 10 files (1757 lines) with no index, no distinction
between unit reference, process narrative, and shared wire formats, and no link
discipline. `api-v1.md` alone mixes the framing layer, the host-auth preamble,
envelope crypto, invite token, error taxonomy, and six separate calls, so a
reader looking for "what does the lighthouse do with a claim" must read a
contract document end to end. Nothing documents the provider's 19 admin HTTP
routes, the 7 lighthouse admin handlers, or the three CLI surfaces, and nothing
documents either database schema. `AGENTS.md` declares `docs/` part of the
contract, so the absence of structure is a contract defect, not a prose
annoyance.

## What Changes

- Replace the flat layout with four doors: `docs/units/`, `docs/processes/`,
  `docs/shared/`, `docs/user/`, plus a `docs/README.md` index.
- **BREAKING** (internal references): `docs/api-v1.md` is dissolved into call
  pages, shared format pages, and a `docs/shared/api.md` link index.
  `docs/provider.md`, `docs/lighthouse.md`, `docs/agent.md`,
  `docs/certificate-lifecycle.md`, and `docs/exposure.md` are split across the
  four doors. `AGENTS.md` (lines 10 and 59) and `README.md` (nine doc links)
  are reworded to name the new homes.
- Calls live in the folder of the unit that **owns the socket**, never the
  caller's. Every other unit links to the call page. Payload schemas always live
  in `docs/shared/`, so a call page carries transport and admission only.
- `docs/processes/` is the only place sequence diagrams exist, rendered as
  Mermaid.
- Each unit gains the reference material it never had: an on-disk state page
  (the provider's 10-table schema, lighthouse database, and the agent's
  filesystem layout) and a CLI page per binary.
- Documentation describes the **current state only**: no changelog, no history
  language, no roadmap.
- Add `docs/layout_test.go` to enforce the layout: every call page is indexed,
  every process↔call link is bidirectional, and every relative link resolves.

## Capabilities

### New Capabilities

None. This is a documentation-only change: no requirement describes `fnd`,
`fnl`, or `fn` behavior differently after it lands. Per the schema guidance,
the change sets `skip_specs: true` instead of inventing a documentation
requirement.

### Modified Capabilities

None.

## Impact

- `docs/**`: 10 files restructured into roughly 45 pages; `docs/docs_test.go`,
  `docs/examples/`, and the `go test ./docs` gate stay in place unchanged.
- `docs/layout_test.go`: new test file; no non-test Go code changes.
- `README.md`: documentation link list replaced.
- `AGENTS.md`: the API v1 contract sentence and the docs-change rule must name
  the new homes; the `docs/`-is-contract invariant itself is preserved.
- No change to `apiv1` wire types, migrations, binaries, or deployed behavior.
