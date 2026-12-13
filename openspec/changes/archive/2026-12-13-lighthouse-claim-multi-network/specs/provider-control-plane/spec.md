# Spec Delta

## MODIFIED Requirements

### Requirement: Lighthouse registration

An administrator SHALL be able to claim a lighthouse for a network by presenting its one-time claim code. The provider MUST connect outbound to the lighthouse, authenticate the claim, establish a transfer tunnel, register a public transfer endpoint, and record the lighthouse's instance ID, transfer endpoint, and public Nebula underlay for that network. A valid claim SHALL complete without operator confirmation unless the lighthouse requires approval.

#### Scenario: Claim a lighthouse

- **WHEN** an administrator runs the lighthouse claim command with a valid code
- **THEN** the provider connects to the lighthouse, establishes the tunnel, and records the binding's transfer endpoint and underlay

#### Scenario: Claim waits when approval is required

- **WHEN** the lighthouse requires approval for a claim
- **THEN** the provider waits for the operator's decision and records the binding only after approval

#### Scenario: Invalid or expired claim

- **WHEN** the claim code is invalid, expired, or already used
- **THEN** the provider refuses the claim and reports the reason

#### Scenario: Multiple lighthouses

- **WHEN** a provider registers more than one lighthouse
- **THEN** it records one transfer endpoint per lighthouse registration and advertises the list to agents

#### Scenario: Same lighthouse for a second network

- **WHEN** an administrator claims one lighthouse instance for another network
- **THEN** the provider records a second registration with its own transfer endpoint, underlay, certificate, and tunnel

#### Scenario: Duplicate network registration is refused

- **WHEN** a registration already exists for the same lighthouse instance and network
- **THEN** the provider refuses the duplicate claim without disturbing the existing registration

### Requirement: Outbound transfer tunnels

The provider SHALL connect outbound to each registered lighthouse binding and MUST NOT require the lighthouse to connect inbound. It SHALL identify the network when opening the tunnel, connect on demand, remain connected to the designated binding while its invitation is pending, and reconnect to publish state changes and renewals. The provider MUST NOT expose a device API listener.

#### Scenario: Provider reconnects after an address change

- **WHEN** the provider's public IP changes
- **THEN** it reconnects the outbound tunnel and the lighthouse restores the same public transfer port for that binding

#### Scenario: Lighthouse restarts

- **WHEN** a lighthouse restarts
- **THEN** the provider reconnects each binding and publishes its full per-host snapshot without changing the invite

#### Scenario: Provider is offline

- **WHEN** the provider is not connected to one binding
- **THEN** that binding's lighthouse serves cached state and refuses invitation enrollment until the provider reconnects

#### Scenario: Provider connects on demand

- **WHEN** an invite is created, a host state changes, or a renewal is due
- **THEN** the provider connects to the relevant lighthouse bindings and publishes the update

#### Scenario: Provider remains connected while an invite is pending

- **WHEN** an invitation is valid
- **THEN** the provider keeps an outbound tunnel to that invitation's designated binding so acceptance can be relayed

#### Scenario: One provider opens two tunnels to one lighthouse

- **WHEN** the provider has two networks registered on the same lighthouse instance
- **THEN** it opens one tunnel per network and identifies the network on each tunnel

#### Scenario: One tunnel failure is isolated

- **WHEN** one binding's tunnel fails
- **THEN** the provider keeps reconnecting it without stopping the other bindings' tunnels

### Requirement: Lighthouse provisioning

The provider SHALL sign each claimed binding's Nebula certificate for its selected network, assign its overlay addresses and groups, and send the CA bundle, binding configuration, and blocklist over that binding's established transfer tunnel. The lighthouse MUST validate the configuration before starting that binding's Nebula process.

#### Scenario: Lighthouse receives its network identity

- **WHEN** a provider claims a lighthouse for a network
- **THEN** the provider signs the binding certificate and sends a configuration with the binding's assigned UDP port and lighthouse mode enabled

#### Scenario: Each network gets a separate configuration

- **WHEN** one lighthouse instance is registered for two networks
- **THEN** each binding receives its own certificate, CA bundle, overlay addresses, and Nebula configuration

#### Scenario: Invalid lighthouse configuration

- **WHEN** the provisioned configuration fails Nebula's config test on the lighthouse
- **THEN** the lighthouse refuses to start that binding's instance and reports the validation error to the provider

### Requirement: Observed activity ingestion

The provider SHALL accept lighthouse observations containing a device key, host ID, served revision, and observation time. It SHALL update last-seen and applied revision from those observations and MUST NOT require or store host health payloads.

#### Scenario: Observation updates last-seen

- **WHEN** the provider receives a host observation from a lighthouse
- **THEN** it records the observation time and served revision for that binding's network

#### Scenario: Observations batch while offline

- **WHEN** hosts fetch state while the provider is disconnected
- **THEN** the lighthouse retains the latest observations and delivers them on reconnect

#### Scenario: Observations are binding-scoped

- **WHEN** one provider has two network bindings on one lighthouse
- **THEN** observations arriving on one binding are applied only to that binding's network

#### Scenario: No health payload is accepted

- **WHEN** the provider processes lighthouse observations
- **THEN** it does not receive Nebula instance state, handshake details, or agent health reports

## ADDED Requirements

### Requirement: Lighthouse registration identity

The provider SHALL store a local registration identifier and the lighthouse's stable instance identifier for each claimed network. It MUST use the local identifier for its own records and tunnel management, and the instance identifier in transfer endpoints, host state, and host-authentication audiences.

#### Scenario: Two registrations share an instance ID

- **WHEN** one lighthouse instance is registered for two networks
- **THEN** both registrations store the same instance identifier and distinct local identifiers

#### Scenario: Wire identity is the instance ID

- **WHEN** the provider advertises a transfer endpoint or builds host state
- **THEN** it uses the lighthouse instance identifier, not the local registration identifier

#### Scenario: Local identity is unique

- **WHEN** the provider stores multiple lighthouse registrations
- **THEN** each registration's local identifier is unique
