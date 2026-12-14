# Tasks

## 1. Shared framing, authentication, and error facts

- [x] 1.1 Write `docs/shared/framing.md` naming both framings: `hostwire`
  (4-byte big-endian length, `MaxMessage = 8 << 20`) and `tunnel` (13-byte
  header: type, 8-byte stream ID, 4-byte length; `MaxFrameSize = 1 << 20`).
  Verify the sizes and header layout against `internal/hostwire/hostwire.go`
  and `internal/tunnel/tunnel.go`, and that the page states which interfaces use
  which.
- [x] 1.2 Write `docs/shared/host-auth.md`: every `apiv1.HostAuth` field, the
  `FNHOST1` signing preimage, `purpose` and `invite_hash` rules, the five-minute
  window, and nonce replay rejection. Verify every field in `apiv1.HostAuth`
  appears and the rules match `validateHostAuth` in
  `internal/lighthouse/host.go` plus `signing.MaxClockSkew`.
- [x] 1.3 Write `docs/shared/errors.md` with the full `apiv1.Code*` set and the
  `incompatible_version` shape including `supported_version`. Verify the page
  lists exactly the same codes as the `Code*` constants in
  `internal/apiv1/types.go`, no more and no fewer.
- [x] 1.4 Write `docs/shared/overlay-addressing.md` covering per-network overlay
  prefix allocation (IPv4 and IPv6), host overlay addresses, and
  collision/overlap rejection. Verify against `NetworkPrefixes`,
  `PrefixOverlaps`, and `RandomPrefixes` in `internal/provider`.
- [x] 1.5 Confirm `go test ./docs` is still green and that no page other than
  `shared/framing.md` states a byte limit or header size.

## 2. Shared payload and crypto formats

- [x] 2.1 Write `docs/shared/invite-token.md`: `friendsnet://join#` link shape,
  base64url fragment, every invite field, one-time token and expiry semantics.
  Verify against `apiv1.Invite`, `invite.Validate`, and
  `docs/examples/invite.json`.
- [x] 2.2 Write `docs/shared/sealed-box.md`: the `SealedBox`/`InviteAcceptance`
  construction, HKDF-SHA256, AES-256-GCM, and the exact associated-data inputs.
  Verify the AD list matches the sealing code in the invite/enrollment path.
- [x] 2.3 Write `docs/shared/state-envelope.md`: ephemeral X25519, HKDF,
  AES-256-GCM, the canonical signed form, and every binding (provider, network,
  host, device key, revision, `state_id`). Verify against the provider's
  envelope code and `docs/examples/state.json`.
- [x] 2.4 Write `docs/shared/state-document.md`: the network-scoped `State`
  contents and the invariant that no device-local field exists. Verify the field
  groups match `apiv1.State` and the exclusion list matches the AGENTS.md
  invariant; link `../examples/state.json`.
- [x] 2.5 Write `docs/shared/claim-messages.md` (`ClaimRequest`,
  `ClaimResponse`, approval mode, per-network single binding). Verify against the
  `apiv1` claim types and `docs/examples/claim-response.json`, including
  instance-ID identity.
- [x] 2.6 Write `docs/shared/tunnel-messages.md` (`provision`, `revoke`,
  `cache_update` with `delta`/`snapshot`, `host_observed`), atomic apply,
  revision ordering, and equal-revision `state_id` conflict. Verify against the
  tunnel message types and the cache apply path; link from
  `units/fnl/calls/tunnel.md` rather than restating.
- [x] 2.7 Write `docs/shared/enrollment-messages.md` (`InviteRelayHeader`,
  `EnrollmentReply`, `EnrollmentResult`) and the rule that the relay never parses
  the acceptance. Verify each type exists in `internal/apiv1`.
- [x] 2.8 Write `docs/shared/expose-format.md` for `expose.yaml` syntax, rule
  forms, and guardrails. Verify against `agentconfig.Exposure` and the render
  path exercised by `docs_test.go`; link `../examples/expose.yaml`.
- [x] 2.9 Move `docs/integration-tests.md` and `docs/release-checklist.md` to
  `docs/shared/project/`, keeping their content and fixing internal links.
  Verify both files exist at the new paths and no link still points at the old
  paths.

## 3. Call pages in owner folders

- [x] 3.1 Write `docs/units/fnl/calls/claim.md` with `Owner: fnl`,
  `Callers: [fnd]`, and `Processes:` links; mTLS, `/v1/claim`, request and
  response summary, approval mode, duplicate-network refusal, and port
  allocation. Verify against `internal/lighthouse/server.go` route registration
  and the claim handler.
- [x] 3.2 Write `docs/units/fnl/calls/tunnel.md`: `CONNECT /tunnel`, the
  `X-Friendsnet-Network` header rule including the single-binding fallback,
  provision `listen_port` equality check, and `host_observed`. Verify against the
  tunnel handler and `internal/lighthouse/provision.go`; payload detail links to
  `shared/tunnel-messages.md`.
- [x] 3.3 Write `docs/units/fnl/calls/transfer.md` covering both `purpose`
  values in one page: preamble admission, nonce replay, enrollment rate limiting,
  the state reply, and the never-parse/never-store relay. Verify against
  `handleHostConn`, `serveState`, and `relayEnrollment` in
  `internal/lighthouse/host.go`; link `shared/host-auth.md`,
  `shared/state-envelope.md`, `shared/invite-token.md`, `shared/sealed-box.md`.
- [x] 3.4 Write `docs/units/fnl/calls/admin-http.md` with one row per handler:
  method, path, parameters, response, status codes, loopback-only. Verify the
  table has exactly 7 rows matching the `mux.HandleFunc` calls in
  `internal/lighthouse/admin.go`.
- [x] 3.5 Write `docs/units/fnl/calls/cli.md`: every `fnl` command and
  subcommand, flags, positional arguments, output shape, and exit behavior.
  Verify the command list matches the switch in `cmd/fnl/main.go`, including the
  `claim code|ls|accept|reject` group.
- [x] 3.6 Write `docs/units/fnd/calls/relay-reply.md`: the stream fnl opens,
  fnd's terminal handling, `EnrollmentReply` outcomes, invite deletion only after
  success, and publication of the new host entry plus invite deletion. Verify
  against the provider relay handler and link `shared/enrollment-messages.md`.
- [x] 3.7 Write `docs/units/fnd/calls/admin-http.md` with one row per route:
  method, path, form fields, response, session requirement. Verify the table has
  exactly 19 rows matching the `mux.HandleFunc` calls in
  `internal/provider/admin.go`.
- [x] 3.8 Write `docs/units/fnd/calls/cli.md`: `init`, `serve`, `network`,
  `invite`, `host`, `ca`, `lighthouse`, `identity`, `audit`, `backup`,
  `restore`, `version` with flags, output, and exit behavior; state explicitly
  that subcommands open the database directly instead of calling `serve`. Verify
  the command tree matches the switches in `cmd/fnd/main.go` and that the
  direct-open claim matches `open`/`provider.Open` usage.
- [x] 3.9 Write `docs/units/fn/calls/cli.md`: `join`, `status`, `provider`,
  `sync`, `daemon`, `leave`, `expose`, `version`, marking which commands reach
  the network. Verify the command list matches `cmd/fn/main.go` and that `join`
  documents the required `--expected-cp` and `--expected-ca` flags.
- [x] 3.10 Write `docs/shared/api.md` as the call index: one row per call with
  owner page, caller(s), and processes. Verify all 10 rows resolve to files that
  exist.

## 4. Unit reference pages

- [x] 4.1 Write `docs/units/fnd/README.md`: what the provider is, its boundaries
  (no device listener), and links out to setup, state, and calls. Verify the
  boundary statements match the AGENTS.md invariants.
- [x] 4.2 Write `docs/units/fnd/setup.md`: install, `fnd init`, systemd user
  unit, `fnd serve`, environment (`FND_DIR`, `FRIENDSNET_MASTER_KEY`), and the
  backup expectation. Verify every quoted command exists in
  `units/fnd/calls/cli.md` and the defaults match `localpath.DefaultDir`.
- [x] 4.3 Write `docs/units/fnd/state.md`: the 10 tables with purpose and key
  relationships, `master.key`, encrypted CA and control-plane keys, WAL, why a
  database-only backup is unusable, and how concurrent `serve` plus CLI access
  behaves. Verify the table list equals the `CREATE TABLE` set in
  `internal/provider/migrations.go` and that backup semantics match
  `provider.Backup`/`provider.Restore`.
- [x] 4.4 Write `docs/units/fnl/README.md`: role, loopback-only admin, public
  listeners (claim/tunnel, transfer range, Nebula UDP), and one Nebula process
  per binding. Verify against the listener setup in `internal/lighthouse` and the
  AGENTS.md lighthouse invariants.
- [x] 4.5 Write `docs/units/fnl/setup.md`: install, `fnl init`, user service,
  `fnl serve`, config keys, and firewall/port publication. Verify quoted commands
  exist in `units/fnl/calls/cli.md` and ports match `units/fnl/state.md`.
- [x] 4.6 Write `docs/units/fnl/state.md`: lighthouse database tables, binding
  allocations (transfer port, UDP port), `nebula/<binding>/` material, and admin
  session state. Verify against the lighthouse migrations and config types.
- [x] 4.7 Move `docs/lighthouse-docker.md` to
  `docs/units/fnl/deploy-docker.md`, restructured under the new page conventions
  and linking setup/state rather than repeating them. Verify the port and
  firewall tables appear only here or in `units/fnl/state.md`, never both.
- [x] 4.8 Write `docs/units/fn/README.md`: the agent as the only privileged
  component, no listener, key custody, and links out. Verify the "no listener"
  claim against `internal/agent` and `cmd/fn`.
- [x] 4.9 Write `docs/units/fn/setup.md`: install, `fn join`, boot service,
  guardrails, and `fn leave`. Verify quoted commands exist in
  `units/fn/calls/cli.md` and that join shows trust anchors before enrolling.
- [x] 4.10 Write `docs/units/fn/state.md` as a filesystem layout: `$FN_DIR`
  contents, `config.json`, key files at `0600`, `expose.yaml`, TUN device, and
  what is never provider-controlled. Verify the file list matches the agent's
  actual layout code and the exclusion list matches AGENTS.md.

## 5. Process narratives with Mermaid

- [x] 5.1 `docs/processes/enrollment.md`: text lead-in, Mermaid happy path,
  separate diagrams for invite expired, provider tunnel down, and provider
  rejection; links to `units/fnl/calls/transfer.md`,
  `units/fnd/calls/relay-reply.md`, and `shared/invite-token.md`. Verify every
  diagram is preceded by prose and no diagram exceeds 12 messages.
- [x] 5.2 `docs/processes/claim.md`: provider initiates a claim, approval mode,
  allocation of transfer and UDP ports, and binding persistence; links
  `units/fnl/calls/claim.md` and `units/fnd/calls/cli.md`. Verify against the
  claim handler flow.
- [x] 5.3 `docs/processes/state-publication.md`: revisioned publication,
  `delta`/`snapshot`, failover across transfer endpoints, and host fetch; links
  `units/fnl/calls/tunnel.md` and `units/fnl/calls/transfer.md`.
- [x] 5.4 `docs/processes/renewal.md`: provider-push renewal, host application,
  and expiry recovery; links the tunnel and transfer call pages plus
  `units/fn/state.md`.
- [x] 5.5 `docs/processes/revocation.md`: host, invite, and lighthouse
  revocation paths, what the lighthouse is told, and what a host observes.
- [x] 5.6 `docs/processes/ca-rotation.md`: `fnd ca rotate`/`retire`, overlap
  window, and the state change hosts receive.
- [x] 5.7 `docs/processes/identity-rotation.md`: provider identity rotation, the
  affected trust anchors, and the re-enrollment consequence.
- [x] 5.8 `docs/processes/reconciliation.md`: the agent loop from fetched state
  to certificates, TUN, and firewall, with no remote calls beyond state fetch.
- [x] 5.9 `docs/processes/exposure.md`: `fn expose` edits, local validation,
  render, and guardrails; explicitly notes that no remote call is involved.
- [x] 5.10 `docs/processes/activity-reporting.md`: `host_observed` from tunnel
  receipt to provider-side application, including the binding restriction.

## 6. User journeys

- [x] 6.1 Write `docs/user/getting-started.md`: zero to a working mesh in
  ordered steps, each linking to a unit `setup` page or a process page instead of
  restating it. Verify every step links somewhere and every command appears in a
  CLI page.
- [x] 6.2 Write `docs/user/join-a-device.md`: operator-facing onboarding with
  invite issuance, host-side join, verification, and what to do on failure;
  links `processes/enrollment.md` and `units/fn/setup.md`.

## 7. Root wiring

- [x] 7.1 Write `docs/README.md`: the four doors, who each is for, and where to
  start for operator, integrator, and contributor. Verify every path it names
  exists.
- [x] 7.2 Rewrite the documentation list in `README.md` to point at
  `docs/README.md` and the four doors. Verify no link in `README.md` targets a
  removed file.
- [x] 7.3 Update `AGENTS.md`: the API v1 contract sentence and the docs-change
  rule now name `docs/shared/api.md`, the call pages, and `docs/layout_test.go`,
  while keeping the docs-are-contract invariant. Verify the wording matches the
  actual paths.
- [x] 7.4 Update the `dist-lighthouse` target in `Makefile` to copy the `docs/`
  tree (excluding `*_test.go`) into `$$dir/docs/` and hash it in sorted order
  instead of naming four files. Verify by running the copy and `sha256sum` steps
  into a temporary directory and confirming the tree and manifest.
- [x] 7.5 Delete `api-v1.md`, `provider.md`, `lighthouse.md`,
  `lighthouse-docker.md`, `agent.md`, `certificate-lifecycle.md`, and
  `exposure.md`. Verify `grep -rn` finds no reference to any of those paths
  outside `openspec/changes/`.

## 8. Structural enforcement

- [x] 8.1 Add `docs/layout_test.go` asserting: every page named in
  `shared/api.md` exists; every `units/*/calls/*.md` is named there; process and
  call `Processes:`/`Calls:` links are bidirectional; every relative link under
  `docs/` resolves, skipping fenced code, external URLs, and `examples/`
  payloads. Verify `go test ./docs -run TestLayout` passes.
- [x] 8.2 Verify the test actually bites: remove one row from `shared/api.md`
  and one `Processes:` entry, confirm each failure is reported, then restore.
  Verify with two consecutive test runs, one failing and one passing.

## 9. Integration verification

- [x] 9.1 Run `go vet ./...` and `make test`; confirm `go test ./docs` passes
  with the fixtures unchanged.
- [x] 9.2 Walk `docs/units/fn/setup.md`, `docs/user/join-a-device.md`, and the
  provider and lighthouse setup pages as written against fresh `t.TempDir`-style
  state, confirming the commands exist and the referenced pages answer every
  follow-up question without leaving `docs/`.

## Workflow follow-up

- Archive the change once review requirements are satisfied.
- Verify the archived result and that `openspec validate` reports no issues.
