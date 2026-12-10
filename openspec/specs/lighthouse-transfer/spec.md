# lighthouse-transfer Specification

## Purpose

Defines the public lighthouse as the host-facing state and invitation-relay endpoint, using provider-initiated reverse tunnels for publication and encrypted per-host state instead of a provider device path.

## Requirements

### Requirement: Stable public transfer endpoint

A lighthouse SHALL expose a public TCP transfer endpoint that forwards connections to a provider over a tunnel initiated by that provider. The provider MUST NOT need a public inbound address or a static IP.

#### Scenario: Provider behind NAT is reachable

- **WHEN** a provider with no public address connects outbound to a lighthouse
- **THEN** devices can reach the provider through the lighthouse's public transfer endpoint

#### Scenario: No inbound provider port

- **WHEN** a provider registers with a lighthouse
- **THEN** no inbound port is opened on the provider's network

### Requirement: Reverse tunnel and port allocation

The lighthouse SHALL authenticate the provider's tunnel, allocate or reserve a public transfer port from a configured range, and persist the provider-to-port mapping across lighthouse restarts and provider reconnects. A port conflict MUST be refused rather than shared.

#### Scenario: Port is reserved for a provider

- **WHEN** a provider first connects to a lighthouse
- **THEN** the lighthouse assigns a public port and returns the transfer endpoint

#### Scenario: Mapping survives reconnects

- **WHEN** the provider reconnects after an address change or lighthouse restart
- **THEN** the lighthouse restores the same public port for that provider

#### Scenario: Port conflict is refused

- **WHEN** the requested port is already assigned to another provider
- **THEN** the lighthouse refuses the assignment and reports the conflict

### Requirement: End-to-end control-plane encryption

The lighthouse SHALL forward the provider's control-plane TLS stream without terminating it. The agent MUST verify the provider's pinned control-plane certificate, and the lighthouse MUST NOT be able to read enrollment tokens or state contents.

#### Scenario: Lighthouse forwards encrypted bytes

- **WHEN** an agent connects to a provider through the transfer endpoint
- **THEN** TLS is established end to end between the agent and provider

#### Scenario: Lighthouse cannot forge a provider

- **WHEN** a lighthouse presents its own certificate instead of the provider's
- **THEN** the agent rejects the connection because the pinned provider fingerprint does not match

#### Scenario: Tokens are not exposed to the lighthouse

- **WHEN** an enrollment request passes through the lighthouse
- **THEN** the lighthouse cannot read the token or state body

### Requirement: Endpoint lists and failover

A provider SHALL be able to register more than one lighthouse. The provider SHALL advertise the resulting transfer endpoint list in invites and state, and the agent SHALL try the endpoints in order until one reaches the provider.

#### Scenario: Multiple lighthouses are advertised

- **WHEN** a provider registers two lighthouses
- **THEN** invites and state contain both transfer endpoints

#### Scenario: First lighthouse fails

- **WHEN** the first advertised endpoint cannot reach the provider
- **THEN** the agent tries the next endpoint before reporting failure

### Requirement: Provider-offline behavior

When a provider's tunnel is not connected, the lighthouse SHALL refuse or close transfer connections and MUST NOT serve cached or fabricated content. Existing Nebula tunnels between devices MUST remain unaffected.

#### Scenario: Provider tunnel is down

- **WHEN** an agent connects to a transfer endpoint while the provider is offline
- **THEN** the lighthouse refuses or closes the connection and the agent reports the provider as unreachable

#### Scenario: Existing overlay traffic continues

- **WHEN** the provider is offline but devices hold valid certificates
- **THEN** existing Nebula tunnels continue until certificate expiry

### Requirement: Provider authorization and revocation

The lighthouse SHALL bind each transfer port to the provider identity established during enrollment. A revoked or replaced provider MUST lose its transfer port, and the lighthouse SHALL apply connection and rate limits to public endpoints.

#### Scenario: Revoked provider loses its endpoint

- **WHEN** a lighthouse operator revokes a provider
- **THEN** the provider's transfer port is closed and further connections are rejected

#### Scenario: Unknown provider cannot claim a port

- **WHEN** a provider without a completed claim attempts to use a transfer port
- **THEN** the lighthouse rejects the tunnel

### Requirement: Multiple providers per lighthouse

A lighthouse SHALL be able to serve multiple independent providers, each with a distinct transfer port and, when it also serves as a Nebula lighthouse, a distinct Nebula instance and overlay identity.

#### Scenario: Two providers share a lighthouse host

- **WHEN** two providers register with the same lighthouse
- **THEN** each receives a distinct transfer port and independent tunnel

#### Scenario: One provider fails

- **WHEN** one provider's tunnel fails
- **THEN** the other provider's transfer endpoint remains available
