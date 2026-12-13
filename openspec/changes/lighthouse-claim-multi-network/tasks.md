# Tasks

## 1. Provider registration identity

- [x] 1.1 Add a provider migration that adds `lighthouses.instance_id`, backfills it from `id`, and creates a unique index on `(network_id, instance_id)`; verify with `go test ./internal/provider -run TestProviderMigrationsUpAndDown -count=1`.
- [x] 1.2 Add `InstanceID` to `LighthouseRecord`, include it in inserts/scans, and keep the local `ID` as the provider's registration key; verify store round-trip tests cover both identifiers.
- [x] 1.3 Use `InstanceID` for `TransferEndpoint.LighthouseID`, `BuildState.Lighthouses[].ID`, `LighthouseConfig.Lighthouses[].ID`, and invite designated-endpoint matching; verify `go test ./internal/provider -count=1`.
- [x] 1.4 Pass the registration into invite relay handling, validate `hdr.LighthouseID == InstanceID` and `inv.LighthouseID == ID`, and send `network_id` on the tunnel dial; verify relay and tunnel tests cover matching and mismatched IDs.
- [x] 1.5 Create a local registration ID on claim while storing the returned instance ID, and show both in `fnd lighthouse claim`/`ls`/`status`; verify the CLI tests and `docs/provider.md` describe the two identifiers.
- [x] 1.6 Document the provider-side multi-network registration behavior and the rollback caveat in `docs/provider.md` and `docs/api-v1.md`; verify `go test ./docs -count=1` still passes.

## 2. Lighthouse binding model

- [x] 2.1 Replace the single `Provider`, `Provisioned`, `LastProvision`, and `Cache` state with `Bindings []*ProviderBinding`, moving provisioned state and cache into each binding; verify `go test ./internal/lighthouse -count=1` compiles and existing single-binding tests are updated.
- [x] 2.2 Migrate legacy state on `Open`: convert `Provider` to one binding with `ID = InstanceID` and the configured single UDP port, move `nebula/` files into the binding directory, clear legacy fields, and save; verify a test loads a legacy state fixture and restores the binding.
- [x] 2.3 Change `Status` to expose `Bindings` with ID, provider/network, fingerprint, transfer port, UDP port, tunnel state, and provisioning state; verify status tests cover zero, one, and multiple bindings.
- [x] 2.4 Make cache, invite, revision, and observation helpers take a binding instead of reading a global provider; verify cache tests prove two bindings with the same device key stay isolated.
- [x] 2.5 Update the admin `/status` JSON and `fnl status` text for the binding list and no-provider guidance; verify the CLI status test and `docs/lighthouse.md`.

## 3. Claim generation and acceptance

- [x] 3.1 Remove claim-code and claim-URL generation from `fnl init`/`InitResult`; verify `Init` stores no code hash and the CLI prints no URL.
- [x] 3.2 Add `fnl claim code [--ttl]`, move `fnl claim-code` to it, remove the old command from help/dispatch, and return the URL plus expiry; verify CLI and admin tests cover the default one-hour TTL and a custom TTL.
- [x] 3.3 Auto-accept a valid claim by default: validate the code, reject a duplicate network, allocate ports, create the binding, clear the code, and return the binding response; verify the claim handler test covers success, expired code, used code, and duplicate network.
- [x] 3.4 Add `claim_require_approval` to config and status; keep the pending queue and accept/reject routes for that mode, with approval returning the created binding or the real failure; verify tests cover auto mode having no pending claims and approval mode accepting/rejecting.
- [x] 3.5 Make binding creation atomic under the state lock so two concurrent claims with one code cannot both bind; verify a race-oriented test binds exactly one provider.
- [x] 3.6 Log guidance at `fnl serve` startup and on code expiry when no binding and no active code exist; verify the log output contains `fnl claim code` and the docs describe the behavior.

## 4. Multi-binding runtime

- [x] 4.1 Carry the binding into each transfer listener and host connection; verify host auth, state reads, enrollment relay, and observations use that binding.
- [x] 4.2 Resolve tunnels by peer certificate plus `network_id`, with an unambiguous single-binding fallback when the parameter is absent; verify tests cover one binding, two networks, unknown network, and certificate mismatch.
- [x] 4.3 Scope cache updates, invite publication, observations, and revision counters to the tunnel's binding; verify a test updates one binding and confirms the other is unchanged.
- [x] 4.4 Build claim and provision responses from the target binding rather than global state; verify a second claim returns its own transfer port, UDP port, and underlay.
- [x] 4.5 Restore every binding on `Run` and keep one binding's listener, tunnel, or Nebula failure from blocking the others; verify a restart test restores two bindings.

## 5. Per-binding Nebula and UDP

- [x] 5.1 Add `udp_port_start`/`udp_port_end` with defaults `6001`/`6016`, accept `--udp-port-start`/`--udp-port-end`, and keep `--udp-port` as a deprecated single-port alias; verify config and init tests cover defaults, a custom range, and the alias.
- [x] 5.2 Allocate a UDP port per binding from the configured range, reject exhaustion, return it in the claim response, and validate the provisioned `ListenPort`; verify tests cover allocation, exhaustion, and mismatch.
- [x] 5.3 Store each binding's Nebula configuration and certificates under `nebula/<binding>/`, migrating the legacy single directory on upgrade; verify `RenderNebulaConfig`, config application, and restart tests use the binding directory.
- [x] 5.4 Key child supervisors by binding, pass `FNL_BINDING` and `FNL_NETWORK` to configured commands, and stop or restart only the affected binding; verify supervision tests cover two children and one-child failure.
- [x] 5.5 Update `deploy/docker/compose.yml`, `lighthouse.env.example`, and the Docker docs to publish the transfer and UDP ranges; verify `scripts/smoke-lighthouse-image.sh` still starts with the published ranges.

## 6. Revocation

- [x] 6.1 Replace the single-provider revoke path with binding-scoped teardown that closes only that binding's listener, tunnel, Nebula process, and cache; verify two-binding revoke tests leave the other binding intact.
- [x] 6.2 Add `fnl revoke --id`, `--network`, and `--all`, requiring a target when more than one binding exists; verify CLI tests cover each selector and the ambiguous-target error.
- [x] 6.3 Make provider-initiated revocation binding-scoped through the tunnel context; verify a provider removing one registration leaves the other tunnel alive.
- [x] 6.4 Update `docs/lighthouse.md`, `docs/lighthouse-docker.md`, and `docs/provider.md` for targeted revocation and no automatic replacement URL; verify `go test ./docs -count=1`.

## 7. Container and first-run behavior

- [x] 7.1 Change the container entrypoint to initialize without a claim URL and log `docker compose exec lighthouse fnl claim code`; verify `scripts/smoke-lighthouse-image.sh` no longer expects a URL in startup logs.
- [x] 7.2 Initialize new containers with the `6001-6016` UDP range and the configured transfer range; verify the compose file publishes both ranges and a first-run container logs the guidance.
- [x] 7.3 Update the container smoke test to mint the claim URL through `fnl claim code`, verify its expiry output, and confirm restart does not mint a new code; verify the smoke script passes.
- [x] 7.4 Update `docs/lighthouse-docker.md` and `docs/lighthouse.md` for manual claim generation, approval mode, multiple networks, and the new port ranges; verify the documented commands match the CLI.

## 8. Integration and release verification

- [x] 8.1 Add an integration test where one lighthouse claims two networks for one provider, both bindings provision, and each cache serves only its own state; verify `go test ./internal/integration -count=1`.
- [x] 8.2 Update `scripts/smoke.sh`, `scripts/docker-e2e.sh`, and `scripts/docker-e2e-nebula.sh` to mint claim codes manually and handle the grouped claim commands; verify `scripts/smoke.sh` passes.
- [x] 8.3 Update `docs/examples/` and `docs/api-v1.md` for the per-binding underlay/UDP and tunnel network identifier; verify `go test ./docs -count=1`.
- [x] 8.4 Run `make test`, `make vet`, `make test-docker`, `make test-e2e-docker`, and `make test-e2e-nebula`; verify all pass and record any environment-limited checks.

## Workflow follow-up

- Archive the change after the release checks pass.
- Update `docs/release-checklist.md` if the port range or claim flow changes the release gate.
