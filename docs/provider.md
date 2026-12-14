# Provider administration

`fnd` is the self-hosted provider. It owns per-network CAs, invite tokens, host
inventory, renewal, revocation, CA rotation, audit, and lighthouse registrations.
It has no device-facing listener: only the loopback administration interface is
bound locally, and hosts reach it only through a lighthouse relay. The provider
is a publish-only peer that connects outbound to lighthouses on demand.

The provider runs as an ordinary user. Its default state lives in
`$XDG_DATA_HOME/friendsnet/provider`, normally
`~/.local/share/friendsnet/provider`.

## Install and initialize

Install the binary:

```bash
install -m 0755 fnd ~/.local/bin/fnd
```

On a terminal, `fnd init` walks through the setup and installs a systemd user
service:

```bash
fnd init
```

It prompts for the provider name, data directory, loopback admin address, and
whether to generate an admin password. It then writes
`~/.config/systemd/user/friendsnet-provider.service`, reloads the user manager,
enables and starts the service, and tries to enable linger so the provider starts
at boot without an interactive login.

Save the printed provider ID, control-plane fingerprint, admin password, and TOTP
secret. The master key is written to `master.key` with mode `0600`; it is not
stored in the database. You can instead supply it at startup with
`FRIENDSNET_MASTER_KEY=<base64 32-byte key>`.

Non-interactive and scripted setup uses flags and never prompts:

```bash
fnd init --yes --name "Alice" --password "$ADMIN_PASSWORD" --no-service
```

| Flag | Meaning |
| --- | --- |
| `--dir DIR` | State directory; defaults to `$FND_DIR` or the XDG path. |
| `--name NAME` | Provider display name. |
| `--password PASSWORD` | Admin password; generated when omitted. |
| `--admin-addr ADDR` | Loopback admin listener, default `127.0.0.1:8444`. |
| `--yes` | Never prompt, even on a terminal. |
| `--service` | Install and start the user service without asking. |
| `--no-service` | Do not write a unit or run any systemd command. |

Running `fnd init` again against an existing provider keeps its identity: once
the directory resolves, it skips the admin-address and password prompts and
only offers to refresh or install the user service. It cannot reprint the
admin password or TOTP secret because they are not stored in plaintext.

Installing the service refuses to overwrite a `friendsnet-provider.service`
user unit that already points at a different data directory; remove that unit
or initialize its directory instead.

If the user manager cannot be reached, `fnd init` keeps the generated unit file,
prints the `systemctl --user` and `loginctl` commands to run, and still reports a
successful initialization.

The default listener is `http://127.0.0.1:8444` (loopback only). There is no
device API listener and no inbound host port.

## Run

The generated user unit runs:

```bash
fnd serve --dir ~/.local/share/friendsnet/provider
```

Without a user service, run that command in the foreground. On startup the
provider reconnects every registered lighthouse outbound, publishes a full
per-host snapshot, and keeps a tunnel while an invitation is pending. It
publishes revisioned deltas as hosts, invites, renewals, and network-wide state
change, and receives lighthouse observations and invitation-relay streams over
the same tunnel. The provider may remain connected when idle; the contract only
requires it to be connected while an invite is pending. Use SSH or a private VPN
for remote administration; the admin UI is never exposed through a transfer
endpoint.

After initialization, the printed next steps are:

```bash
fnd network create --name family
fnd invite create --network family
# on the device:
fn join <invite-url> --expected-cp <control-plane-fingerprint> --expected-ca <ca-fingerprint>
sudo systemctl enable --now friendsnet-agent
```

The provider-side steps above (network and invite creation) can also be done
from the admin console in a browser.

## Admin UI

The admin console is the loopback web interface at `http://127.0.0.1:8444`.
Sign in with the admin password and a current TOTP code. The listener binds
loopback only and is never exposed through a lighthouse transfer endpoint;
for remote administration, forward the port over SSH. The console serves its
own templates, stylesheet, script, and fonts from the provider itself, so it
renders fully without internet access, adapts to dark color schemes and small
viewports, and sends restrictive security headers (same-origin content
security policy, no framing, no referrer) on every response.

The console is a single page: a guided next step and inventory counts on
top, one expandable section per network (its CAs, lighthouses, hosts,
invites, and delete form), then the audit log and provider settings. A sticky
topbar carries a section index that highlights the section currently in
view, and every object is an expandable row reachable at a stable in-page
anchor: `#network-<name>`, `#host-<id>`, `#lighthouse-<id>`, and
`#invite-<id>`. Mutations are plain form POSTs that reload the page
positioned at the affected object's anchor with the outcome message shown
next to it.

Route map:

| Route | Purpose |
| --- | --- |
| `GET /` | The single-page console: guided step, counts, per-network sections, audit, settings |
| `GET /` (any other path) | Not-found page |
| `GET /claims/{id}/status` | Same-origin claim status: progress, rejection message, or claimed lighthouse id |
| `POST /networks` | Create a network; lands at the new network's section anchor |
| `POST /networks/{name}/delete` | Typed-confirmation deletion (refused while hosts exist) |
| `POST /networks/{name}/ca/rotate`, `POST /networks/{name}/ca/retire` | CA lifecycle |
| `POST /lighthouses/claim` | Start an asynchronous claim; progress polls in place |
| `POST /lighthouses/{id}/revoke` | Confirmed lighthouse revocation |
| `POST /hosts/{id}/groups` | Group change with certificate reissue |
| `POST /hosts/{id}/revoke` | Confirmed host revocation |
| `POST /invites` | Create an invite; the one-shot link panel shows on that load |
| `POST /invites/{id}/revoke` | Confirmed invite revocation |
| `POST /settings/identity/rotate` | Typed identity rotation |
| `POST /settings/sessions/{id}/revoke` | Session revocation (self-revocation signs out) |
| `GET /login`, `POST /login`, `POST /logout`, `GET /assets/{file...}` | Sign-in, sign-out, console assets (stylesheet, script, embedded fonts) |

Every console form that changes provider state carries a token bound to
the signed-in session; requests without it — or carrying a foreign `Origin` —
are rejected, so the console cannot be driven cross-site. Sign-in itself has
no session yet and is origin-checked and rate-limited instead.

### One-shot invite links

Creating an invite in the console reloads the page at the new invite's
anchor, where a panel inside the network's invites area shows the full join
link once, with a copy button and its expiry. Only a hash of the token is
stored, so the link **cannot be shown again**: refreshing the page or
opening the invite's row later shows identity, expiry, proposed name,
groups, and status but never the link. Copy the link before leaving the
page.

### Asynchronous lighthouse claims

Claiming a lighthouse from the console runs in the background because the
claim dials out and can take minutes when the lighthouse requires approval.
Submitting the form starts a job and reloads the page at the network's
section, where a progress panel polls in place; on success it swaps to the
claimed lighthouse's expanded row, and on rejection it shows the actionable
error with the submitted network and link preserved for retry. Only one
pending claim per network is allowed. Claim progress is kept in memory only
and is never persisted:

- If the provider restarts mid-claim, the progress panel is gone and the
  lighthouse area shows only stored registrations. Check whether the claim
  actually landed with `fnd lighthouse ls`; the claim code is single-use, so
  a retry with the same link may be rejected — ask the lighthouse operator
  for a fresh link if needed.
- A claim stuck longer than ten minutes is dropped from memory; start it
  again from the network's claim form.

## Networks and CAs

```bash
fnd network create --name family --groups admin,friends,family
fnd network ls
fnd network show --name family
fnd ca ls --network family
fnd ca rotate --network family
fnd ca retire --network family
```

A network gets a random IPv6 ULA `/64` inside `fd00::/8` and a random IPv4
`/24` inside `10.0.0.0/8` at creation.
Invites are refused until the network has at least one registered lighthouse.
Deleting a network with active hosts is refused.

CA rotation creates a successor, keeps the predecessor in the trust bundle, and
signs new certificates with the successor. Retirement is refused while a live
host certificate is signed by the predecessor and lists the dependent hosts.

## Invites

```bash
fnd invite create --network family --name alice-laptop --groups friends --days 7
fnd invite ls --network family
fnd invite revoke --id inv_...
```

Only the SHA-256 hash of the token is stored. Each invite is scoped to exactly
one designated lighthouse and contains only that transfer endpoint. The printed
URL carries the provider ID, control-plane fingerprint and Ed25519 signing key,
CA fingerprint, network, token, a fresh per-invite X25519 encryption public key,
and optional proposed name/groups. The provider retains the matching private key
encrypted with the master key until the invite is consumed, revoked, or expires.
The hash and expiry are published to the designated lighthouse before the URL is
returned. The provider stays connected to that lighthouse while the invite is
pending.

## Hosts

```bash
fnd host ls --network family
fnd host ls --json
fnd host groups --id host_... --groups friends,admin
fnd host revoke --id host_...
```

Changing groups reissues the certificate with the same public key and addresses
and publishes the updated encrypted entry to every lighthouse. Revocation adds
the certificate fingerprint to that network's blocklist only, deletes the cached
entry, and publishes the new blocklist to the remaining hosts.

Certificates renew at 50 percent of lifetime and expired certificates are
reissued without a new invite. Renewals are pushed to the lighthouse cache; the
agent applies the newer revision without asking the provider.

The provider receives only lighthouse observations: last successful state-fetch
time and applied revision. It never receives Nebula instance state, handshake
details, or agent health payloads. A host is shown as stale after
`stale_after_seconds` without an observation (default `7200`). Set it in the
provider `config.json` alongside `cert_lifetime_days`, `ca_expiry_days`, and
`expiry_warn_days`.

## Lighthouse management

```bash
fnd lighthouse claim --network family 'friendsnet-lighthouse://claim?host=lh1.example.net&port=9443&pin=sha256%3A...&code=...'
fnd lighthouse ls
fnd lighthouse status --id lh_...
fnd lighthouse endpoint --network family
fnd lighthouse revoke --id lh_...
```

The claim command connects outbound, verifies the lighthouse's TLS pin, submits
the one-time code, signs the lighthouse's Nebula certificate, and provisions it
over the tunnel. A valid claim completes without operator confirmation unless the
lighthouse has `claim_require_approval` enabled, in which case the provider waits
for the operator's decision and records the binding only after approval.

Each registration stores two identifiers:

- a provider-local **registration ID** (`lh_...`) used by `fnd lighthouse`
  commands, invite foreign keys, and tunnel management;
- the lighthouse's stable **instance ID**, used on the wire in transfer
  endpoints, host state, and host-authentication audiences.

`fnd lighthouse claim` prints both, and `fnd lighthouse ls` shows the local ID
with `instance=...`. `fnd lighthouse status --id` returns both fields. Revoke by
the local registration ID; the provider then signals only that binding.

A provider can register multiple lighthouses, and it can register the same
lighthouse instance for two of its networks. Each registration has its own local
ID, transfer endpoint, underlay, UDP port, certificate, and outbound tunnel. On
each tunnel the provider names the network, so the lighthouse routes it to the
matching binding. Duplicate registration of one lighthouse instance for one
network is refused.

All advertised endpoints appear in state for sync failover, while each invite
carries exactly one designated endpoint. Host preambles continue to use the
lighthouse instance ID, so existing agents and invites remain valid after the
provider upgrades.

### Rollback caveat

The provider migration adds `lighthouses.instance_id`, backfills it from `id`, and
enforces one registration per `(network_id, instance_id)`. New claims store a
local ID distinct from the instance ID. An older provider binary would advertise
the local ID as the wire audience and cannot safely read such registrations, so
roll back only together with the pre-upgrade provider database backup. Restore a
backup; do not run old and new provider binaries against the same database.

## Audit and versioning

```bash
fnd audit
```

Audit entries include actor, time, target, and result for logins, networks, CAs,
invites, enrollments, renewals, revocations, and lighthouse claims. Private key
material is never written to audit or invitations.

The API version is carried in invites and state. Incompatible agents receive
`incompatible_version` with the supported version from the lighthouse or relay.

## Backup and upgrade

```bash
fnd backup --out ~/provider-$(date +%F).tar.gz
fnd restore --dir ~/.local/share/friendsnet/provider-restored --in ~/provider-2026-12-08.tar.gz
```

The archive contains the SQLite database (checkpointed), the master key, and the
config. Treat it as a secret; a database-only copy cannot decrypt CA keys.
Restoring on a clean host preserves networks, CAs, host inventory, and lighthouse
registrations.

To upgrade, stop the user service with `systemctl --user stop friendsnet-provider`,
replace the binary, and start it again (`systemctl --user start
friendsnet-provider`). Migrations run automatically in `fnd serve`. Roll back by
restoring the previous binary and, if necessary, a backup.

## System-wide deployment

The default install is user-owned. Operators who want the legacy root-owned
shape can opt in during installation:

```bash
SYSTEM_WIDE=1 sudo deploy/install.sh
```

That path installs `deploy/systemd/system-wide/friendsnet-provider.service`,
creates the `friendsnet` system user and `/var/lib/friendsnet` directories, and
requires `fnd init --dir /var/lib/friendsnet/provider` as before.
