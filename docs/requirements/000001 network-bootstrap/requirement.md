# 000001 Network bootstrap

Status: draft
Owner: gateway-owner
Opened: 2026-12-01

## Intent

Before any friend can join, one person's machine has to become the root of a network: generate the CA keypair that everything else will be signed by, sign the first host's own certificate, and know the network's identity well enough to hand out invitations later.

This is the step where a mistake is unrecoverable. A CA generated with the wrong name, an unencrypted key left in a synced folder, or a key copied "just for backup" to the wrong machine defines the security of every enrollment that follows. The requirement is therefore as much about *what the tool refuses to do* as what it produces.

## Users and scenarios

- **Owner, first run** — on a fresh machine, creates the network: CA keypair, the first host's certificate, an address plan, and a record of the CA fingerprint. Ends with a CA key he can keep offline and a fingerprint he will quote in every invitation.
- **Owner, returning** — re-runs bootstrap by accident on a machine that already has a CA. The tool must refuse and tell him what exists, not overwrite a live trust root.
- **Owner, verification** — wants to prove, later, that a friend's certificate chains to *his* CA, using only `ca.crt`.

## Acceptance criteria

- **R-001** GIVEN a machine with no network yet WHEN the owner runs the bootstrap command with a network name and address range THEN a CA keypair is created, named after that network, at a path the owner specified, and the command exits 0 having printed the CA fingerprint.
- **R-002** GIVEN the CA keypair exists WHEN its files are inspected THEN the private key is readable only by the owner's user (mode 0600), and no copy exists outside the specified directory.
- **R-003** GIVEN bootstrap completes WHEN the owner runs the fingerprint command on `ca.crt` alone THEN it prints the same SHA-256 fingerprint shown at creation, with no access to `ca.key`.
- **R-004** GIVEN bootstrap completes WHEN the owner lists the network's hosts THEN the first host exists with the name given at bootstrap, the first overlay IP in the range, and the groups requested — and its certificate is signed by the network's CA.
- **R-005** GIVEN the CA keypair already exists at the target path WHEN bootstrap is run again without an explicit replace flag THEN it refuses, exits non-zero, and modifies nothing.
- **R-006** GIVEN bootstrap runs WHEN the machine has no network connectivity THEN it still succeeds — no remote service, registry, or phone-home is required.
- **R-007** GIVEN bootstrap completes WHEN the owner inspects the audit log THEN there is one record per signature (CA creation, first host) with timestamp, subject, and fingerprint, and no key material.
- **R-008** GIVEN the CA private key file WHEN it is referenced anywhere in the repository or docs THEN it is absent; a check in the test suite fails if a `*.key` file with CA contents appears under version control.
- **R-009** GIVEN a bootstrap with an address range WHEN a second, different network is bootstrapped on the same machine THEN both CA keypairs coexist without path collision and neither is readable by the other's config.
- **R-010** GIVEN an existing CA on the PC and no PC host certificate WHEN the service starts THEN it generates the PC's keypair and signs its certificate from the existing CA without touching `ca.key`.
- **R-011** GIVEN the lighthouse service starts with no identity WHEN it initialises THEN it creates a keypair and prints its public IP, port, and a bootstrap token containing its public key, network name, and expiry — and no private key leaves that machine.
- **R-012** GIVEN the owner enters the lighthouse endpoint and bootstrap token on his PC WHEN the PC signs the lighthouse certificate THEN it does so only after the lighthouse proves possession of the matching private key; if it cannot, no certificate is issued.
- **R-013** GIVEN the lighthouse certificate is issued WHEN the certificate reaches the lighthouse THEN it arrives encrypted to the token's public key, and a mismatch in that key aborts delivery.
- **R-014** GIVEN the lighthouse already has a keypair WHEN its bootstrap is re-run THEN it refuses to regenerate and keeps its existing identity and certificate.
- **R-015** GIVEN the bootstrap completes WHEN the CA private key is searched for on the lighthouse THEN it is absent, and no code path copies it there.
- **R-016** GIVEN both hosts are configured WHEN Nebula starts on each THEN the PC and the lighthouse discover each other over the overlay within 60 seconds, with the lighthouse serving as the network's discovery node.
- **R-017** GIVEN bootstrap runs with defaults WHEN the CA keypair is created THEN `ca.key` is written in encrypted form (Argon2 passphrase) and no plaintext key exists at any point on disk.
- **R-018** GIVEN bootstrap is run with encryption explicitly disabled WHEN the CA keypair is created THEN the key is written unencrypted at mode 0600, the tool prints the resulting exposure in plain language, and the audit log records that the protection was declined.
- **R-019** GIVEN an encrypted CA key WHEN a signing operation receives a wrong or missing passphrase THEN it fails before any certificate is produced, writes nothing, and reports an authentication failure distinct from an I/O error.
- **R-020** GIVEN no explicit range is supplied WHEN bootstrap creates a network THEN it inspects every network this machine already participates in and picks a random `10.x.y.0/24` that overlaps none of them, then records the choice.
- **R-021** GIVEN an explicit range is supplied WHEN bootstrap creates a network THEN that range is used, provided it is inside `10.0.0.0/8`, has a prefix of `/24` or narrower, and overlaps no network this machine already participates in; otherwise bootstrap refuses and names the conflicting network.
- **R-022** GIVEN default durations WHEN the CA and host certificates are created THEN the CA is valid for 1 year and host certificates for 90 days, both recorded with their computed rotation dates (8 months and 60 days respectively).

## Constraints

- `nebula-cert` is the only tool allowed to produce or sign certificates; we invoke it, we do not reimplement its formats.
- The CA private key never leaves the machine that generated it and never travels over a network.
- One network, one CA, one owner. Bootstrap creates exactly one network per invocation.
- **Decided 2026-12-01:** the lighthouse is a separate, always-on VPS. The owner's PC is a normal member host, not the lighthouse.

## Out of scope

- Signing anyone else's host certificate (that is enrollment, `000002`).
- Running or configuring the lighthouse process itself.
- Rotation and revocation.
- Encrypting any key other than the CA key.

## Open questions

- **Decided 2026-12-01:** the lighthouse is a separate, always-on VPS, so bootstrap signs two host certificates — the PC and the lighthouse.
- **Decided 2026-12-01:** the CA key is passphrase-encrypted by default, with an explicit opt-out recorded in the audit log.
- **Decided 2026-12-01:** the CA may be constrained at creation with `-groups` and `-networks`, so a stolen key cannot mint identities outside the declared set.
- **Decided 2026-12-01:** default overlay range is a random `10.x.y.0/24` chosen to avoid every network the machine already joined; an explicit range may be given at creation.
- **Decided 2026-12-01:** CA duration 1 year, rotated at 8 months; host certificates 90 days, rotated at 60. Rotation itself is a later requirement — this one only records the dates.
- **Decided 2026-12-02:** bootstrap token lifetime is 15 minutes.
