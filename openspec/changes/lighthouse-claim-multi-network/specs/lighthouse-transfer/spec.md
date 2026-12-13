# Spec Delta

## MODIFIED Requirements

### Requirement: Reverse tunnel and port allocation

The lighthouse SHALL authenticate each provider tunnel, resolve the binding it serves, allocate or reserve a public transfer port from the configured range for that binding, and persist the binding-to-port mapping across lighthouse restarts and provider reconnects. A port conflict MUST be refused rather than shared.

#### Scenario: Port is reserved for a provider

- **WHEN** a provider first connects to a lighthouse
- **THEN** the lighthouse assigns a public port to that binding and returns the transfer endpoint

#### Scenario: Mapping survives reconnects

- **WHEN** a provider reconnects after an address change or lighthouse restart
- **THEN** the lighthouse restores the same public port for that binding

#### Scenario: Port conflict is refused

- **WHEN** the requested port is already assigned to another binding
- **THEN** the lighthouse refuses the assignment and reports the conflict

#### Scenario: Same provider receives distinct ports

- **WHEN** one provider registers the same lighthouse for two networks
- **THEN** each binding receives a distinct transfer port

### Requirement: Provider authorization and revocation

The lighthouse SHALL bind each transfer port to the provider identity and network established during enrollment. A revoked or replaced binding MUST lose its transfer port, and the lighthouse SHALL apply connection and rate limits to public endpoints.

#### Scenario: Revoked provider loses its endpoint

- **WHEN** a lighthouse operator revokes one binding
- **THEN** only that binding's transfer port is closed and further connections there are rejected

#### Scenario: Unknown provider cannot claim a port

- **WHEN** a provider without a completed claim attempts to use a transfer port
- **THEN** the lighthouse rejects the tunnel

#### Scenario: Other bindings remain available

- **WHEN** one binding is revoked
- **THEN** the other bindings' transfer endpoints continue serving

### Requirement: Provider-offline behavior

When one binding's provider tunnel is not connected, the lighthouse SHALL serve that binding's latest provider-published state to authorized hosts and refuse invitation enrollment for that binding until the provider reconnects. Other bindings MUST remain unaffected. No provider API path exists to cache or replay. Existing Nebula tunnels between devices MUST remain unaffected.

#### Scenario: Provider tunnel is down

- **WHEN** an authorized host requests state while that binding's provider tunnel is down
- **THEN** the lighthouse returns the latest cached revision and encrypted state for that binding

#### Scenario: Invitation enrollment waits for the provider

- **WHEN** a host accepts an invitation while that binding's provider is not connected
- **THEN** the lighthouse returns an unavailable result and does not consume the invite

#### Scenario: Other bindings keep serving

- **WHEN** one provider tunnel is down
- **THEN** hosts on other bindings continue fetching state and enrolling

#### Scenario: Existing overlay traffic continues

- **WHEN** the provider is offline but devices hold valid certificates
- **THEN** existing Nebula tunnels continue until certificate expiry

### Requirement: Multiple providers per lighthouse

A lighthouse SHALL be able to serve multiple independent providers and networks. Each binding MUST have a distinct transfer port, UDP port, Nebula instance, overlay identity, and state cache. One binding's failure MUST NOT affect another.

#### Scenario: Two providers share a lighthouse host

- **WHEN** two providers register with the same lighthouse
- **THEN** each receives a distinct transfer port, UDP port, and independent tunnel

#### Scenario: One provider registers multiple networks

- **WHEN** one provider registers the same lighthouse for two networks
- **THEN** the lighthouse keeps two independent bindings and Nebula instances

#### Scenario: One provider fails

- **WHEN** one binding's tunnel fails
- **THEN** the other bindings' transfer endpoints remain available

#### Scenario: One binding is revoked

- **WHEN** one binding is revoked
- **THEN** its transfer port and Nebula instance are closed and the other bindings keep serving

## ADDED Requirements

### Requirement: Per-binding tunnel routing

The provider SHALL identify the network when it opens a tunnel. The lighthouse SHALL route the tunnel to the binding for that provider certificate and network, and MUST reject a tunnel whose certificate or network does not match a binding.

#### Scenario: Tunnel routes by network

- **WHEN** a provider opens a tunnel for one of its registered networks
- **THEN** the lighthouse associates the tunnel with that network's binding

#### Scenario: Unknown network is rejected

- **WHEN** a provider opens a tunnel naming a network that is not bound to its certificate
- **THEN** the lighthouse rejects the tunnel

#### Scenario: Certificate mismatch is rejected

- **WHEN** a provider opens a tunnel whose control-plane certificate does not match the binding
- **THEN** the lighthouse rejects the tunnel

#### Scenario: Unambiguous legacy tunnel is accepted

- **WHEN** a provider opens a tunnel without a network and exactly one binding matches its certificate
- **THEN** the lighthouse routes the tunnel to that binding
