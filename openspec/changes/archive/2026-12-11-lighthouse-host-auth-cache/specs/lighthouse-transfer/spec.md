# Spec Delta

## MODIFIED Requirements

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

## REMOVED Requirements

### Requirement: End-to-end control-plane encryption

**Reason**: The provider no longer exposes a device API or a provider TLS path. Hosts never connect to the provider.

**Migration**: Host state is provider-signed and encrypted to the host's Nebula key. Invitation acceptance is encrypted with a one-time per-invite key. The lighthouse relays ciphertext and cannot read either payload.
