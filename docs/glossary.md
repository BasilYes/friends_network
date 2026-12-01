# Glossary — friends_network

One entry per term. Alphabetical. Nebula-native terms are marked **[nebula]**; project terms are ours. A term used in a requirement or spec but absent here is a spec defect.

## Blocklist

**[nebula]** A signed CA artifact listing revoked or blocked certificate fingerprints. A host that trusts a blocklist rejects peers on it. Revocation in this project means publishing a new blocklist, not editing a database row.

## Bootstrap token

**project** The short-lived string the lighthouse prints on first start, carrying its public key, the network name, and an expiry. It is not a permission — the lighthouse holds no authority to grant one. Its value comes from the owner carrying it by hand from the VPS console to his PC. Distinct from an *invite*; the CLI must never accept one where the other is expected.

## CA (certificate authority)

**[nebula]** A CA certificate plus its private key. The certificate is trusted by every host; the private key signs host certificates and must stay offline. Not to be confused with *lighthouse* — the CA issues identity, the lighthouse provides discovery.

## Device

**project** A physical or virtual machine a person uses: laptop, desktop, phone, server. One device holds one or more *hosts* (one per network it joins). A device is identified by the person who owns it plus a stable name.

## Firewall (host firewall)

**[nebula]** Nebula's own packet filter, evaluated inside the tunnel against certificate security groups, not against IP addresses. Distinct from any OS firewall on the host. Rules are per-network and live in the host config.

## Host

**[nebula]** A single node in one Nebula network, identified by a signed host certificate carrying its name, overlay IP, and groups. One device joining two networks is two hosts.

## Host certificate

**[nebula]** The signed statement of a host's identity: name, overlay IP, groups, validity window. Immutable once signed; changing any field means issuing a new certificate.

## Invite

**project** A short-lived (15 minute), single-use permission issued by a network owner that lets one device enrol into one network with fixed groups and a fixed overlay IP. Carries the lighthouse address and port, the CA fingerprint, and an opaque token. Distinct from a *bootstrap token*.

## Lighthouse

**[nebula]** A host that helps other hosts discover each other's addresses and assists NAT traversal. At least one per network, reachable at a stable address. Not a relay for traffic — data flows peer-to-peer once discovered.

## Listener

**project** The single public port on the lighthouse. One listener serves every unauthenticated inbound purpose, with a distinct method per purpose — lighthouse bootstrapping, invitation redemption. Not a second port; adding one doubles the internet-facing surface for no gain.

## Network

**project / [nebula]** One overlay with its own CA trust, address range, lighthouses, and membership. "Multiple network connection" means one device holding host certificates in several networks simultaneously. Not to be confused with *the* network (the physical LAN).

## Overlay IP

**[nebula]** The address a host holds inside the overlay, assigned at certificate signing time. Independent of the host's real address, which may change with every network it joins.

## Policy (host policy)

**project** The inbound allow rules belonging to one host, owned by that host's person. Deny-all until a rule exists; each rule names a security group, a protocol and a port. Not to be confused with *security group*, which is an identity label the CA signs — a policy matches groups, it does not create them.

## Rotation

**project** Replacing a host's certificate and key before expiry, with no loss of connectivity and no change to the host's identity in the network. Distinct from *revocation*, which removes trust immediately.

## Security group

**[nebula]** A label inside a host certificate that firewall rules match on. The project's authorization model: a person's access is expressed as groups, and groups are only real once the CA has signed them into a certificate.

## Signing

**project** The act of the CA private key producing a host certificate. Auditable, explicit, and the only moment authority is granted in this system.
