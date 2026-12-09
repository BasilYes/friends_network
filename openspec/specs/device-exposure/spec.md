# device-exposure Specification

## Purpose

Defines device-owned firewall exposure, how provider groups map to inbound rules, and the guardrails that keep a provider from controlling local services.

## Requirements

### Requirement: Local exposure source of truth

The device SHALL own an exposure policy per membership. The local configuration and local CLI are the only interfaces that SHALL change it, and provider-supplied exposure hints MUST NOT be applied automatically.

#### Scenario: Provider cannot add exposure

- **WHEN** a provider state contains an inbound firewall rule
- **THEN** the agent ignores the rule and keeps the device's local exposure policy

#### Scenario: Owner accepts a hint

- **WHEN** the device owner applies a provider's exposure hint
- **THEN** the local exposure policy is updated explicitly and the generated rules reflect it

### Requirement: Default-deny baseline

Each membership's generated firewall SHALL default to dropping inbound and outbound traffic, then allow overlay outbound traffic and inbound ICMP before adding the device's exposure rules.

#### Scenario: No exposure configured

- **WHEN** a membership has no exposure entries
- **THEN** only inbound ICMP is allowed and all other inbound traffic is dropped

#### Scenario: Unknown inbound traffic

- **WHEN** a peer sends traffic to a port with no matching exposure rule
- **THEN** the packet is dropped

### Requirement: Exposure by group or host

The device SHALL be able to allow a service to named provider groups, specific host names, or both as alternatives. The agent MUST validate group names against the provider's catalog and host names against the network's known hosts.

#### Scenario: Group-based exposure

- **WHEN** the owner exposes port 22000 to group friends
- **THEN** the agent renders an inbound rule requiring the friends group

#### Scenario: Host-based exposure

- **WHEN** the owner exposes port 22 to host alice-laptop
- **THEN** the agent renders an inbound rule matching that host name

#### Scenario: Unknown group

- **WHEN** the owner references a group that is not in the provider's catalog
- **THEN** the agent rejects the exposure and reports the unknown group

### Requirement: Per-membership isolation

Exposure rules MUST apply only to the membership's Nebula instance. A rule for one network MUST NOT appear in another network's generated configuration.

#### Scenario: SSH exposed on one network only

- **WHEN** the owner exposes SSH on provider A's family network
- **THEN** the provider B instance has no SSH rule

### Requirement: Local guardrails

The agent SHALL reject provider-supplied firewall rules, file paths, TUN devices, listen ports, DNS settings, unsafe routes, and hooks. The agent MUST enforce fixed local paths and SHALL support a local allowed or denied port list.

#### Scenario: Malicious provider state is rejected

- **WHEN** a provider sends a firewall rule, path, or hook in its state
- **THEN** the agent rejects the state and reports the unsupported field

#### Scenario: Locally denied port

- **WHEN** the owner attempts to expose a port on the local denied list
- **THEN** the agent refuses to render the rule and explains why

### Requirement: Effective policy reporting

The agent SHALL report the effective exposure rules for each membership to the device owner. A provider MUST see only the effective rules for its own membership and MUST NOT see other memberships' rules.

#### Scenario: Owner sees all memberships

- **WHEN** the owner runs the status command
- **THEN** the agent lists every membership's effective exposures

#### Scenario: Provider sees only its membership

- **WHEN** a provider queries host status
- **THEN** it receives only the effective rules for its own network
