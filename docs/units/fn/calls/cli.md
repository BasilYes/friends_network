# `fn` CLI

Owner: fn
Callers: operator (root for commands that need TUN or systemd)
Processes: processes/enrollment.md, processes/exposure.md, processes/reconciliation.md

`fn` is the device agent. The agent has no listener and no remote API; its entire
interface is this CLI plus the files under its directory. Commands that touch a
membership may reach the network; the rest are local.

The default directory is `$FN_DIR` when set, else `/var/lib/friendsnet/agent`;
every command accepts `--dir DIR`, which overrides both. The installed system
unit runs with `--dir /var/lib/friendsnet/agent`. `fnd` and `fnl` keep their
user-owned XDG defaults. Errors print `fn: <error>` to stderr and exit `1`.

Configuration changes (`join`, `leave`, `expose add`, and `expose rm`) reload
and merge into the latest files under advisory locks: `config.lock` for
`config.json` and `expose.lock` for `expose.yaml`. `join` allocates the TUN and
rechecks conflicts and duplicates against the fresh config under the config
lock, retrying the render with the next free TUN if a concurrent join claimed
it. This lets CLI commands coexist with a running `fn daemon`. Nebula
configuration rendering, file swaps, and service reload/restart operations stay
per-command and are not serialized across processes.

## `fn join`

```bash
fn join URL [--name NAME] [--yes] [--expected-cp FP] [--expected-ca FP]
```

Redeems an invite through its single designated lighthouse. Interactive join
prints provider, network, control-plane pin, CA fingerprint, transfer endpoints,
proposed name, and proposed groups before asking for confirmation. Non-interactive
join (`--yes`) **requires both** `--expected-cp` and `--expected-ca`; a missing or
mismatched fingerprint stops before any network exchange. The command reports the
assigned host name, addresses, groups, endpoint, and any advisory exposure hints
(which are recorded but not applied).

Reaches the network: yes, the lighthouse transfer endpoint only.

## `fn status`

```bash
fn status [--json]
```

Prints every provider trust anchor (control-plane fingerprint and key, CA
fingerprint, endpoints) and every membership (provider, network, host name, TUN,
service, addresses, groups, certificate expiry with warning, revision, instance
state, endpoint in use, effective exposure rules). Warnings include expiring
certificates and enabled IP forwarding.

Local only: it reads configuration, the local service status command, and the
membership's Nebula control socket.

## `fn provider ls`

```bash
fn provider ls
```

Prints each provider record's name, network, ID, control-plane fingerprint, CA
fingerprint, and transfer endpoints.

Local only.

## `fn sync`

```bash
fn sync [--membership KEY]
```

Asks each advertised transfer endpoint in order for the membership's cached
entry, verifies the provider signature and every binding, decrypts the state,
detects conflicts, validates and tests the rendered Nebula configuration, swaps
files atomically, reloads or restarts the instance, and health-checks it. It
reports one line per membership: key, status, revision, and whether it applied.
It never contacts the provider and never requests renewal.

Reaches the network: yes, transfer endpoints only.

## `fn daemon`

```bash
fn daemon [--interval SECONDS]
```

Runs `sync` for every membership on a loop, default 60 seconds. Each pass
reloads the current on-disk configuration and merges its observations under the
config lock, so CLI changes are picked up without overwriting each other. A
pass where every membership is unreachable doubles the wait up to 15 minutes;
any reachable membership resets it to the interval. It runs until interrupted.

Reaches the network: yes, transfer endpoints only.

## `fn leave`

```bash
fn leave PROVIDER/NETWORK
```

Disables and stops that membership's service, removes its directory and state,
and removes its provider record. Other memberships keep running. If the disable
or stop command fails, the membership is left intact.

Local only.

## `fn expose`

```bash
fn expose add --network NET --service NAME --port N [--proto tcp] --allow g1,g2
fn expose ls
fn expose rm --network NET --service NAME
fn expose rm --network NET --port N
```

- `add` reloads the latest `expose.yaml` under `expose.lock`, appends an entry,
  validates it against the provider group catalog, known hosts, and local port
  guardrails, saves atomically, and re-renders only that membership.
- `ls` prints network, service, port/protocol, and allow list.
- `rm` removes matching entries under the same lock and re-renders. Concurrent
  additions for different memberships are preserved.

Reaches the network: only the state already cached locally; exposure is
device-owned and never asks the provider for permission. The format is in
[`../../../shared/expose-format.md`](../../../shared/expose-format.md).

## `fn version`

Prints `fn <version>` with the version stamped at build time.
