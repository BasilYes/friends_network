# lighthouse-transfer Specification

## Purpose

Defines the public lighthouse as the host-facing state and invitation-relay endpoint, using provider-initiated reverse tunnels for publication and encrypted per-host state instead of a provider device path.

## Requirements

### Requirement: Stable public transfer endpoint

A lighthouse SHALL expose a public TCP transfer endpoint that serves host state and relays invitation acceptance over a tunnel initiated by the provider. The provider MUST NOT need a public inbound address, a static IP, or a device-facing listener.

#### Scenario: Provider behind NAT is reachable

- **WHEN** a provider with no public address connects outbound to a lighthouse
- **THEN** a host can accept an invitation and retrieve state through the lighthouse without connecting to the provider

#### Scenario: No inbound provider port

- **WHEN** a provider registers with a lighthouse
- **THEN** no inbound device port is opened on the provider's network

#### Scenario: Invitation uses one lighthouse

- **WHEN** an invite is created for a network with multiple lighthouses
- **THEN** the invite carries only the designated lighthouse's transfer endpoint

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

### Requirement: Endpoint lists and failover

A provider SHALL be able to register more than one lighthouse. The provider SHALL advertise the full transfer endpoint list in state, and the agent SHALL try the endpoints in order for state sync until one serves the cache. Enrollment SHALL use only the single endpoint carried in the invite.

#### Scenario: Multiple lighthouses are advertised

- **WHEN** a provider registers two lighthouses
- **THEN** state contains both transfer endpoints for later sync failover

#### Scenario: First lighthouse fails

- **WHEN** the first advertised endpoint cannot serve state
- **THEN** the agent tries the next endpoint before reporting failure

#### Scenario: Enrollment stays on the designated lighthouse

- **WHEN** the designated enrollment endpoint cannot relay acceptance
- **THEN** the agent reports failure without trying a different lighthouse

### Requirement: Provider-offline behavior

When a provider's tunnel is not connected, the lighthouse SHALL serve the latest provider-published state to authorized hosts. It SHALL refuse invitation enrollment until the provider reconnects, because the provider must decrypt and decide. No provider API path exists to cache or replay. Existing Nebula tunnels between devices MUST remain unaffected.

#### Scenario: Provider tunnel is down

- **WHEN** an authorized host requests state while the provider tunnel is down
- **THEN** the lighthouse returns the latest cached revision and encrypted state

#### Scenario: Invitation enrollment waits for the provider

- **WHEN** a host accepts an invitation while the provider is not connected
- **THEN** the lighthouse returns an unavailable result and does not consume the invite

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
