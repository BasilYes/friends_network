# Defaults reference

Every built-in default in one place: paths, ports, expiries, timeouts, limits,
guardrails, and wire values. A value is a fallback when the flag, config field,
or environment variable is omitted.

## Paths and environment

| Item | Default |
| --- | --- |
| Provider state directory | `$FND_DIR`, else `$XDG_DATA_HOME/friendsnet/provider`, else `$HOME/.local/share/friendsnet/provider`, else `./data/provider` |
| Lighthouse state directory | `$FNL_DIR`, else `$XDG_DATA_HOME/friendsnet/lighthouse`, else `$HOME/.local/share/friendsnet/lighthouse`, else `./data/lighthouse` |
| Agent state directory | `$FN_DIR`, else `./data/fn`; the installed unit uses `/var/lib/friendsnet/agent` |
| Provider files | `config.json`, `provider.db` (plus WAL/SHM), `master.key`; directory mode `0700`, files `0600` |
| Lighthouse files | `config.json`, `state.json`, `nebula/<binding>/`, `data/`; directory mode `0700`, files `0600` |
| Agent files | `config.json`, `expose.yaml`, `keys/device.key`, `memberships/<key>/`; directory mode `0700`, files `0600` |
| Systemd user unit directory | `$XDG_CONFIG_HOME/systemd/user`, else `$HOME/.config/systemd/user` |
| System-wide opt-in directories | `/var/lib/friendsnet/provider`, `/var/lib/friendsnet/lighthouse`, `/var/lib/friendsnet/agent` |
| Provider master key | `master.key` or `FRIENDSNET_MASTER_KEY`; 32 raw bytes (or base64 in the env var) |
| `deploy/install.sh` | `PREFIX=/usr/local`, `UNITDIR=/etc/systemd/system`, `SRC=dist`, `SYSTEM_WIDE=0` |

## Ports, listeners, and addresses

### Provider (`fnd`)

| Item | Default |
| --- | --- |
| Admin HTTP listener | `127.0.0.1:8444` (loopback only) |
| Device-facing listener | None; the provider never accepts inbound host connections |
| Outbound lighthouse tunnel | `10s` dial timeout, `60s` claim provisioning timeout |
| Provider display name | `friendsnet` |
| Default network group catalog | `admin`, `family`, `friends` (the starter list is `admin`, `friends`, `family` and is stored sorted and deduplicated) |

### Lighthouse (`fnl`)

| Item | Default |
| --- | --- |
| Claim/tunnel TCP port | `9443` |
| Claim listener address | `0.0.0.0:<claim-port>`, so `0.0.0.0:9443` |
| Admin HTTP listener | `127.0.0.1:9444` (loopback only) |
| Transfer TCP port range | `20000-20100` (one port per binding) |
| Nebula UDP port range | `6001-6016` (one port per binding) |
| Claim URL port fallback | `9443` when a claim link omits the port |
| Instance name | `lighthouse` |
| Nebula binary | `nebula` |
| Nebula supervision mode | `auto`; a user service install forces `child` |
| Claim approval | Auto-accept (`claim_require_approval: false`) |

### Device agent (`fn`)

| Item | Default |
| --- | --- |
| Listeners | None; the agent owns no socket |
| Nebula listen | `0.0.0.0:0` (Nebula chooses a dynamic port) |
| Nebula TUN device | First free `fnN`, starting at `fn0` |
| Nebula MTU | `1300` |
| Nebula local control socket | `memberships/<key>/control.sock` |
| Membership service name | `friendsnet-nebula@<providerID>-<networkID>.service` |

### Overlay addressing

| Item | Default |
| --- | --- |
| IPv6 prefix | Random `/64` ULA inside `fd00::/8` (56 random bits) |
| IPv4 prefix | Random `/24` inside `10.0.0.0/8` (16 random bits) |
| Unique-prefix attempts | `32` |
| Lighthouse host numbers | IPv4 `.1`, IPv6 `::1` reserved for the first lighthouse |
| Device host numbers | Start at `2` in each family |
| IPv4 allocation ceiling | Hosts `2..254`; when exhausted a device gets IPv6 only |
| Host-name normalization | Lowercase, non-`a-z0-9-` collapsed to `-`, trimmed, fallback `host`, max `63` characters |

## Timing and expiry

### Provider (`fnd`)

| Item | Default |
| --- | --- |
| Host/lighthouse certificate lifetime | `90` days (`cert_lifetime_days`) |
| CA expiry | `3650` days / 10 years (`ca_expiry_days`) |
| Certificate expiry warning window | `14` days (`expiry_warn_days`) |
| Host stale threshold | `7200` seconds / 2 hours (`stale_after_seconds`) |
| Control-plane certificate lifetime | `5` years |
| Certificate backdate | `1` minute (`NotBefore`) |
| Renewal threshold | Remaining lifetime at or below 50% of total lifetime |
| Maintenance tick | `1` minute |
| Invite default validity | `7` days (`fnd invite create --days`, console default) |
| Invite one-shot console display window | `10` minutes |
| Admin session lifetime | `12` hours |
| Console claim-job retention | `10` minutes |
| Console claim deadline | `6` minutes |
| Lighthouse tunnel reconnect polling | Every `2` seconds |
| Lighthouse tunnel reconnect backoff | Starts at `1` second, doubles up to `30` seconds |
| Lighthouse periodic re-provision/certificate check | Every `6` hours |
| Provider-to-lighthouse dial timeout | `10` seconds |
| Claim HTTP client timeout | `5` minutes |
| Lighthouse revocation call timeout | `15` seconds |
| Identity-rotation invite deletion timeout | `10` seconds |
| Tunnel control response timeout | `30` seconds |
| Admin HTTP read-header timeout | `10` seconds |
| Admin HTTP shutdown grace | `5` seconds |
| SQLite busy lock timeout | `5000` ms |

### Lighthouse (`fnl`)

| Item | Default |
| --- | --- |
| Claim code TTL | `1` hour (`fnl claim code --ttl 1h`) |
| Pending claim operator wait | `5` minutes |
| Invite/claim sweep tick | `1` minute |
| Host transfer connection deadline | `30` seconds |
| Host request replay cache TTL | `10` minutes (`2 ×` clock skew) |
| Self-signed claim TLS certificate lifetime | `1` year, backdated `1` minute |
| Child Nebula graceful stop timeout | `10` seconds before `SIGKILL` |
| Child Nebula restart backoff | Starts at `1` second, doubles up to `30` seconds |
| Child stable period resetting backoff | `10` seconds |
| Nebula config test timeout | `20` seconds |
| Nebula start/reload/stop command timeout | `30` seconds |
| Provisioning command context | `30` seconds |
| Claim HTTP read-header timeout | `10` seconds |
| Admin/HTTP shutdown grace | `3` seconds |
| Duplicate tunnel replacement grace | `5` seconds |
| Revoke reply delay before teardown | `100` ms |
| Health check client timeout | `5` seconds |

### Device agent (`fn`)

| Item | Default |
| --- | --- |
| Daemon reconcile interval | `60` seconds (`--interval`) |
| All-unreachable backoff cap | `15` minutes (doubles each failed pass) |
| Certificate expiry warning window | `14` days (`guardrails.expiry_warn_days`) |
| Renewal threshold | Remaining lifetime at or below 50% of total lifetime |
| Lighthouse request timeout | `30` seconds |
| Provider endpoint dial timeout | `10` seconds |
| Nebula config test timeout | `20` seconds |
| Reload/restart command timeout | `30` seconds |
| Status command timeout | `15` seconds |
| Nebula local API timeout | `2` seconds |

### Deployed units and container

| Item | Default |
| --- | --- |
| Generated user unit `RestartSec` | `3` seconds |
| Agent system unit restart | `Restart=on-failure`, `RestartSec=5` |
| Nebula template unit restart | `Restart=on-failure`, `RestartSec=3` |
| Nebula template reload | `ExecReload=/bin/kill -HUP` |
| Compose stop grace period | `15` seconds |
| Container health check | Interval `15s`, timeout `5s`, retries `5`, start period `20s` |

## Limits, quotas, and guardrails

### Provider (`fnd`)

| Item | Default |
| --- | --- |
| Admin login rate limit | `10` attempts per minute per IP |
| Admin password minimum length | `8` characters |
| Password hash | Argon2id, 64 MiB memory, 2 iterations, 2 threads, 32-byte key, 16-byte salt |
| TOTP | 6 digits, 30-second step, ±1 step clock tolerance |
| Console audit window | Latest `200` entries (store fallback `100`) |
| Backup archive mode | `0600`; contains `provider.db`, `master.key`, `config.json` |
| Restore per-file read cap | `128` MiB |
| Database connection pool | 1 open connection per process; WAL + foreign keys |
| Master key length | `32` bytes |

### Lighthouse (`fnl`)

| Item | Default |
| --- | --- |
| Claim/enrollment rate limit | `10` attempts per `60` seconds per remote IP |
| Pending-claim ceiling | `8` (approval mode) |
| Concurrent transfer connections | `128` per instance |
| Claim request body cap | `1` MiB |
| Hostwire message cap | `8` MiB |
| Tunnel frame payload cap | `1` MiB |
| Mode values | `auto`, `child`, `systemd` |

### Device agent (`fn`)

| Item | Default |
| --- | --- |
| `guardrails.allowed_ports` | Empty (no port allowlist restriction) |
| `guardrails.denied_ports` | Empty (no ports denied) |
| `guardrails.warn_ip_forwarding` | `true` when omitted |
| `guardrails.config_test_path` | `nebula` |
| `guardrails.reload_command` | `systemctl reload-or-restart %s` |
| `guardrails.restart_command` | `systemctl restart %s` |
| `guardrails.status_command` | `systemctl is-active %s` |
| `guardrails.handshake_command` | Unset; uses the Nebula local control socket |
| Exposure protocol default | `tcp`; also accepts `udp`, `any`, `icmp` |
| Exposure port range | `1-65535` |
| Exposure allow requirement | At least one group or `host:<name>` entry |

## Rendered Nebula defaults

| Item | Default |
| --- | --- |
| Lighthouse discovery interval | `60` seconds (both lighthouse and device configs) |
| Lighthouse TUN | `tun.disabled: true` |
| Device TUN | `dev: <fnN>`, `mtu: 1300` |
| Device listen | `0.0.0.0:0` |
| Firewall base policy | Inbound drop, outbound drop |
| Firewall outbound rules | Allow `any`/`any` to any host |
| Firewall inbound rules | Allow ICMP from any host, plus device-owned exposure rules |
| Lighthouse logging | Level `info`, format `text` |
| Lighthouse static host map | Built from the network's lighthouses and underlays |

## Crypto, wire, and API defaults

| Item | Default |
| --- | --- |
| API version | `1` (`apiv1.Version`) |
| Claim URL scheme | `friendsnet-lighthouse://claim?host=...&port=...&pin=...&code=...` |
| Invite URL scheme | `friendsnet://join#<base64url JSON>` |
| Invite token | 32 random bytes (256 bits), base64url; only its SHA-256 hex hash is stored |
| Invite scope | Exactly one designated lighthouse |
| Claim code | 16 characters from a generated token; single-use, rotated on each mint, stored only as a hash |
| Host-auth scheme | `FNHOST1` |
| Host-auth clock skew | `5` minutes |
| Host-auth nonce | 16 random bytes, base64url |
| Host-auth replay window | `10` minutes |
| IDs | `<prefix>_<24 hex characters>` (12 random bytes) |
| Transport TLS minimum | TLS `1.3` |
| TLS pin | `sha256:<hex>` SPKI fingerprint |
| Master-key encryption | AES-256-GCM with key `SHA-256(master)`, envelope version `1`, AAD `friendsnet-key-v1` |
| Sealed box | X25519 + HKDF-SHA256 + AES-256-GCM, 32-byte keys, info `friendsnet-box-v1` |
| State identifier | Hex SHA-256 of the state ciphertext |
| Tunnel framing | 13-byte header; frame types open/data/close/control/ping |
| Host wire framing | 4-byte big-endian length prefix, JSON decoded strictly |

## Deployment and packaging defaults

| Item | Default |
| --- | --- |
| Provider user unit | `friendsnet-provider.service`, runs `fnd serve --dir <dir>`, `UMask=0077`, `NoNewPrivileges=true`, `PrivateTmp=true` |
| Lighthouse user unit | `friendsnet-lighthouse-<name>.service`, runs `fnl serve --dir <dir> --nebula-mode child` with the same hardening |
| Default `deploy/install.sh` install | Installs `fnd`, `fn`, `fnl` and the two agent system units only |
| System-wide opt-in | `SYSTEM_WIDE=1` installs root provider/lighthouse units and the legacy `friendsnet` user |
| Lighthouse container | Non-root UID/GID `10001`, read-only root filesystem, `/tmp` tmpfs, state at `/var/lib/friendsnet/lighthouse` |
| Container env defaults | `FNL_IMAGE=friendsnet/fnl:latest`, `FNL_NAME=lighthouse`, `FNL_CLAIM_PORT=9443`, transfer `20000-20100`, UDP `6001-6016`, `FNL_AUTO_INIT=1`, `FNL_CONTAINER_NAME=friendsnet-lighthouse` |
| Container Nebula binary | `nebulaoss/nebula:1.12.0` at a pinned digest |
| Release build defaults | Version from `VERSION`; `linux/amd64` and `linux/arm64`; binaries `fnd`, `fn`, `fnl` |
| Release artifacts | `bin/` for local builds, `dist/` for tarballs and lighthouse bundles |

## Where the values are configured

- Provider: `config.json` (`admin_addr`, `cert_lifetime_days`, `ca_expiry_days`,
  `expiry_warn_days`, `stale_after_seconds`) and CLI flags documented in
  [../units/fnd/calls/cli.md](../units/fnd/calls/cli.md).
- Lighthouse: `config.json` (ports, UDP range, Nebula mode, approval, rate and
  connection limits) documented in
  [../units/fnl/setup.md](../units/fnl/setup.md#configuration).
- Agent: `config.json` `guardrails` and `expose.yaml` documented in
  [../units/fn/setup.md](../units/fn/setup.md#guardrails) and
  [../shared/expose-format.md](../shared/expose-format.md).
- Paths and file modes: [../units/fnd/state.md](../units/fnd/state.md),
  [../units/fnl/state.md](../units/fnl/state.md), and
  [../units/fn/state.md](../units/fn/state.md).
- Container environment: [../units/fnl/deploy-docker.md](../units/fnl/deploy-docker.md#environment).
