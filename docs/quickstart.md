# Friend quickstart

This assumes a provider (Alice) and a public lighthouse (lh1) are already
running, and Alice has sent you an invite link. To set up the provider and
lighthouse yourself, use the [enrollment guide](enrollment-guide.md); for a
container lighthouse, see the [container guide](lighthouse-docker.md).

## 1. Install the agent

Download the `fn` binary for your architecture and install it:

```bash
sudo install -m 0755 fn /usr/local/bin/fn
sudo install -m 0644 friendsnet-nebula@.service friendsnet-agent.service /etc/systemd/system/
sudo systemctl daemon-reload
```

## 2. Join

```bash
sudo fn join 'friendsnet://join#...'
```

The agent shows the provider, network, CA fingerprint, control-plane
fingerprint, transfer endpoints, proposed host name, and groups. Confirm with
`y`. For scripts, pass `--yes` plus `--expected-cp` and `--expected-ca`.

A provider keypair and one Nebula keypair are generated locally. No private key
is sent.

## 3. Check status

```bash
sudo fn status
sudo fn provider ls
```

The status lists every provider and transfer endpoint, then each membership's
provider, network, host name, TUN device, unit, addresses, groups, certificate
expiry, revision, instance state, endpoint in use, and effective exposure.

## 4. Expose a service

```bash
sudo fn expose add --network family --service ssh --port 22 --proto tcp --allow friends
sudo fn expose ls
```

Only the named groups or hosts can reach the port. The provider cannot add
exposure rules. To stop exposing it:

```bash
sudo fn expose rm --network family --service ssh
```

## 5. Run the agent at boot

```bash
sudo systemctl enable --now friendsnet-agent
sudo systemctl enable --now friendsnet-nebula@<provider>-<network>
```

The agent reconciles on a loop; the Nebula units are supervised by systemd. If
your provider is offline, existing Nebula tunnels keep working with the current
certificate and the agent retries with backoff.

## 6. Leave

```bash
sudo fn leave alice/family
```

Only that membership is removed. Other networks keep running.
