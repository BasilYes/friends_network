# Tasks

## 1. Private prefix generation

- [x] 1.1 Update `RandomPrefixes` to generate the IPv4 `/24` inside `10.0.0.0/8` and the IPv6 `/64` inside `fd00::/8`; verify with `go test ./internal/provider -run TestRandomPrefixesStayInPrivateRanges -count=1`
- [x] 1.2 Add regression coverage for prefix lengths, private-range containment, canonical network addresses, and IPv4 randomization; verify the test passes
- [x] 1.3 Document the private prefix ranges in `docs/provider.md`; verify with `go test ./docs -count=1`

## 2. Verification

- [x] 2.1 Run `go test ./... -count=1` and `go vet ./internal/provider ./internal/apiv1 ./docs`; verify both pass
- [x] 2.2 Confirm existing stored networks are left unchanged by the change (no migration or renumbering added)

## Workflow follow-up

- Verify the implemented change with the OpenSpec verify workflow before archiving.
- Archive the change once the project's review requirements are satisfied.
