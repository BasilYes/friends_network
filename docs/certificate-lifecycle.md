# Certificate lifecycle

## Host renewal

- Default host lifetime: 90 days.
- Renewal threshold: 50 percent remaining.
- The provider schedules the renewal and re-signs the same public key, name,
  addresses, and groups without a host request.
- `NotBefore` is skewed one minute into the past; `NotAfter` is capped by the CA.
- The provider publishes the renewed encrypted entry to every lighthouse; the
  agent applies the newer cached revision.
- The agent stages and validates the new certificate, swaps files, and reloads
  the instance. Existing tunnels survive when addresses and curve are unchanged;
  an address-family change triggers a restart and an interruption report.
- No renewal request reaches the provider.

## Expiry recovery

The provider owns the host's public key and does not need a host request. An
expired host certificate is reissued and published to the lighthouse cache
without a new invite. This covers laptops that were offline longer than the
certificate lifetime; they recover when they fetch the newer cached revision.

## Revocation

```bash
fnd host revoke --id host_...
```

The certificate fingerprint is added to the blocklist of that membership's
network only. The agent writes it into that membership's config; other
memberships are unchanged. There is no central kill switch: a lost device must be
revoked at every provider it joined, or the certificates expire.

## CA rotation

```bash
fnd ca rotate --network family
fnd ca ls --network family
fnd ca retire --network family
```

1. A successor CA is generated.
2. The trust bundle contains both the predecessor and successor.
3. New and renewed host certificates are signed by the successor.
4. Retirement is blocked while a live certificate is signed by the predecessor
   and reports the dependent hosts.

Nebula has no intermediate CA chaining; rotation is a trust-bundle rollover. The
bundle is limited to the active and predecessor CA in v1.

## CA key protection

CA private keys are encrypted at rest with AES-256-GCM using a key derived from
the provider master key. The master key is a separate file (or environment
value), never the database. A database-only copy cannot decrypt a CA key. An
expired CA refuses new signatures.

## Lighthouse certificates

A lighthouse is a normal host in the network. The provider signs its Nebula
certificate and delivers renewal and configuration over the established tunnel.
No new claim code is required. If the lighthouse rejects a renewal or
configuration it keeps the last known good state and reports the failure without
closing the transfer tunnel.

## Visibility

`fnd host ls` shows expiry and lighthouse-observed last-seen time for every
host and flags the configurable warning window (default 14 days). `fn status`
shows each membership's certificate expiry and warns before it expires; the
provider does not receive host health details.
