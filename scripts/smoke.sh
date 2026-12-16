#!/usr/bin/env bash
# End-to-end CLI smoke test on a clean temporary directory tree.
# It exercises the provider, lighthouse, invite, join, sync, and exposure CLI paths without
# requiring systemd, TUN, or real Nebula networking.
set -euo pipefail
cd "$(dirname "$0")/.."

ROOT=$(mktemp -d "${TMPDIR:-/tmp}/friendsnet-smoke.XXXXXX")
export ROOT
trap 'kill ${PF:-} ${LF:-} ${CF:-} 2>/dev/null || true; rm -rf "$ROOT"' EXIT

BIN="$ROOT/bin"
mkdir -p "$BIN"
for b in fnd fn fnl; do
  CGO_ENABLED=0 go build -trimpath -o "$BIN/$b" ./cmd/$b
done

read -r PA PC LA TP UDP < <(python3 - <<'PY'
import socket
socks=[]
for _ in range(5):
    s=socket.socket(); s.bind(('127.0.0.1',0)); socks.append(s)
print(' '.join(str(s.getsockname()[1]) for s in socks))
for s in socks: s.close()
PY
)

FND="$ROOT/fnd"; FNL="$ROOT/fnl"; FN="$ROOT/fn"
mkdir -p "$FN"
cat > "$FN/config.json" <<'JSON'
{"providers":[],"memberships":[],"guardrails":{"config_test_path":"true","enable_command":"true %s","disable_command":"true %s","reload_command":"true %s","restart_command":"true %s","status_command":"echo active","expiry_warn_days":14}}
JSON

"$BIN/fnd" init --dir "$FND" --name Alice --password password123 \
  --admin-addr "127.0.0.1:$PA" --yes > "$ROOT/fnd-init.txt"
"$BIN/fnd" serve --dir "$FND" > "$ROOT/fnd.log" 2>&1 & PF=$!

mkdir -p "$FNL"
cat > "$FNL/config.json" <<JSON
{
  "name": "lh1",
  "public_host": "127.0.0.1",
  "claim_addr": "127.0.0.1:$LA",
  "admin_addr": "127.0.0.1:$PC",
  "claim_port": $LA,
  "transfer_port_start": $TP,
  "transfer_port_end": $TP,
  "udp_port_start": $UDP,
  "udp_port_end": $UDP
}
JSON
"$BIN/fnl" serve --dir "$FNL" > "$ROOT/fnl.log" 2>&1 & LF=$!

for _ in $(seq 1 100); do
  if (exec 3<>/dev/tcp/127.0.0.1/"$LA") 2>/dev/null; then break; fi
  sleep 0.05
done

"$BIN/fnd" network create --dir "$FND" --name family --groups admin,friends >/dev/null
CLAIM_URL=$("$BIN/fnl" claim code --dir "$FNL" | grep -o 'friendsnet-lighthouse://[^ ]*')
[ -n "$CLAIM_URL" ] || { echo "no claim URL"; cat "$ROOT/fnl.log"; exit 1; }

"$BIN/fnd" lighthouse claim --dir "$FND" --network family "$CLAIM_URL" > "$ROOT/claim.txt" 2>&1
# The claim CLI's tunnel is short-lived and dies with the process. Let it
# drain, then wait for the long-running `fnd serve` to reconnect its tunnel
# before inviting devices: enrollment relays through that tunnel, and the
# lighthouse answers "provider is not connected" until it is up. If serve
# reconnected while the claim tunnel was still alive, the drain stage simply
# times out and the online stage still sees the tunnel up.
for _ in $(seq 1 20); do
  if "$BIN/fnl" status --dir "$FNL" --json 2>/dev/null | grep -q '"tunnel_online": false'; then break; fi
  sleep 0.1
done
for _ in $(seq 1 100); do
  if "$BIN/fnl" status --dir "$FNL" --json 2>/dev/null | grep -q '"tunnel_online": true'; then break; fi
  sleep 0.1
done
"$BIN/fnl" status --dir "$FNL" --json > "$ROOT/lh-status.json"
grep -q '"provisioned": true' "$ROOT/lh-status.json" || { echo "lighthouse not provisioned"; cat "$ROOT/lh-status.json"; exit 1; }
grep -q '"tunnel_online": true' "$ROOT/lh-status.json" || { echo "provider tunnel is offline"; cat "$ROOT/lh-status.json"; exit 1; }

INVITE_LINK=$("$BIN/fnd" invite create --dir "$FND" --network family --name laptop --groups friends | head -n1)
read -r INV_CP INV_CA < <(python3 - "$INVITE_LINK" <<'PY'
import base64, json, sys
frag = sys.argv[1].split('#', 1)[1]
pad = '=' * (-len(frag) % 4)
d = json.loads(base64.urlsafe_b64decode(frag + pad))
print(d['control_plane_fingerprint'], d['ca_fingerprint'])
PY
)
"$BIN/fn" join --dir "$FN" --yes --name laptop --expected-cp "$INV_CP" --expected-ca "$INV_CA" "$INVITE_LINK" > "$ROOT/join.txt"
"$BIN/fn" status --dir "$FN" --json > "$ROOT/status.json"
grep -Eq '"network":[[:space:]]*"family"' "$ROOT/status.json" || { echo "membership missing"; cat "$ROOT/status.json"; exit 1; }
"$BIN/fn" expose add --dir "$FN" --network family --service ssh --port 22 --proto tcp --allow friends >/dev/null
"$BIN/fn" expose ls --dir "$FN" | grep -q 'ssh' || { echo "exposure missing"; exit 1; }
"$BIN/fn" sync --dir "$FN" | grep -q 'ok' || { echo "sync failed"; exit 1; }

"$BIN/fnd" host ls --dir "$FND" --network family | grep -q laptop || { echo "provider has no host"; exit 1; }
"$BIN/fnd" ca rotate --dir "$FND" --network family | grep -q 'successor CA'
"$BIN/fn" leave --dir "$FN" Alice/family
"$BIN/fn" status --dir "$FN" --json | grep -Eq '"memberships":[[:space:]]*(\[\]|null)' 
"$BIN/fnd" backup --dir "$FND" --out "$ROOT/backup.tar.gz" >/dev/null
"$BIN/fnd" restore --dir "$ROOT/restored" --in "$ROOT/backup.tar.gz" | grep -q restored

echo "smoke OK"
