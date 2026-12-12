# Spec Delta

## MODIFIED Requirements

### Requirement: Random prefix generation

The provider SHALL generate a random IPv6 ULA prefix inside `fd00::/8` and a random IPv4 prefix inside `10.0.0.0/8` when creating a network. The system MUST NOT use a fixed global default such as `10.42.0.0/24` for every network or generate prefixes from public address space.

#### Scenario: Independent networks get distinct prefixes

- **WHEN** two providers create networks independently
- **THEN** their IPv6 and IPv4 prefixes are generated independently and are not derived from a shared fixed default

#### Scenario: Generated prefixes stay private

- **WHEN** the provider creates a network
- **THEN** its IPv6 prefix is inside `fd00::/8` and its IPv4 prefix is inside `10.0.0.0/8`
