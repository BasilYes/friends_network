#!/usr/bin/env bash
# Real-Nebula data-plane test. Two device containers run actual Nebula TUN
# interfaces and must be able to ping each other over the overlay. All
# friendsnet and Nebula processes run in containers; the host only drives
# Docker and publishes no ports.
set -euo pipefail

cd "$(dirname "$0")/.."

COMPOSE_FILE=${COMPOSE_FILE:-deploy/docker/e2e/nebula-compose.yml}
PROJECT=${COMPOSE_PROJECT_NAME:-friendsnet-nebula-e2e-$$}
export E2E_IMAGE=${E2E_IMAGE:-friendsnet/e2e:local}
export E2E_ROOT=${E2E_ROOT:-$(mktemp -d "${TMPDIR:-/tmp}/friendsnet-nebula-e2e.XXXXXX")}
export E2E_UID=${E2E_UID:-$(id -u)}
export E2E_GID=${E2E_GID:-$(id -g)}

PASS=0
FAIL=0
FAILED=()
DUMPED=0

log() { printf '\n==> %s\n' "$*"; }
ok() { PASS=$((PASS + 1)); printf '  ok   %s\n' "$*"; }
bad() { FAIL=$((FAIL + 1)); FAILED+=("$*"); printf '  FAIL %s\n' "$*"; }

dc() { docker compose -p "$PROJECT" -f "$COMPOSE_FILE" "$@"; }
in_c() { local svc=$1; shift; dc exec -T "$svc" "$@"; }

assert_contains() {
  local hay=$1 needle=$2 label=$3
  if [[ $hay == *"$needle"* ]]; then ok "$label"; else bad "$label (missing: $needle)"; fi
}

assert_not_contains() {
  local hay=$1 needle=$2 label=$3
  if [[ $hay != *"$needle"* ]]; then ok "$label"; else bad "$label (unexpected: $needle)"; fi
}

dump_logs() {
  [[ $DUMPED -eq 1 ]] && return 0
  DUMPED=1
  echo "--- compose status ---" >&2
  dc ps >&2 || true
  for svc in lh prov dev-a dev-b; do
    echo "--- $svc logs ---" >&2
    dc logs --no-color --tail=80 "$svc" >&2 || true
  done
  echo "--- lighthouse nebula log ---" >&2
  dc exec -T lh sh -c 'tail -n 80 /state/lighthouse/nebula.log 2>/dev/null || true' >&2 || true
  for svc in dev-a dev-b; do
    echo "--- $svc nebula log ---" >&2
    dc exec -T "$svc" sh -c 'for f in /state/agent/memberships/*/nebula.log; do echo "### $f"; tail -n 80 "$f"; done' >&2 || true
  done
}

cleanup() {
  local rc=$?
  if [[ $rc -ne 0 ]]; then dump_logs; fi
  dc down -v --remove-orphans >/dev/null 2>&1 || true
  if [[ ${KEEP_E2E_ROOT:-0} == 1 ]]; then
    echo "kept e2e state at $E2E_ROOT" >&2
  else
    # Agent and lighthouse containers run as root for TUN access, so their
    # state files are root-owned. Remove them from a root helper container
    # before deleting the host-side temporary directory.
    if docker image inspect "$E2E_IMAGE" >/dev/null 2>&1; then
      docker run --rm --user 0:0 -v "$E2E_ROOT:/cleanup" "$E2E_IMAGE" \
        sh -c 'rm -rf /cleanup/*' >/dev/null 2>&1 || true
    fi
    rm -rf "$E2E_ROOT" 2>/dev/null || true
  fi
  exit "$rc"
}
trap cleanup EXIT

die() {
  printf '\nFATAL: %s\n' "$*" >&2
  exit 1
}

wait_healthy() {
  local svc=$1
  local cid health
  for _ in $(seq 1 150); do
    cid=$(dc ps -q "$svc" 2>/dev/null || true)
    if [[ -n $cid ]]; then
      health=$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "$cid" 2>/dev/null || true)
      if [[ $health == healthy || $health == running ]]; then
        return 0
      fi
    fi
    sleep 0.2
  done
  return 1
}

wait_for() {
  local label=$1
  shift
  for _ in $(seq 1 300); do
    if "$@" >/dev/null 2>&1; then
      ok "$label"
      return 0
    fi
    sleep 0.2
  done
  bad "$label"
  return 1
}

invite_fps() {
  python3 - "$1" <<'PY'
import base64, json, sys
frag = sys.argv[1].split('#', 1)[1]
pad = '=' * (-len(frag) % 4)
d = json.loads(base64.urlsafe_b64decode(frag + pad))
print(d['control_plane_fingerprint'], d['ca_fingerprint'])
PY
}

write_agent_config() {
  local dir=$1
  cat >"$dir/config.json" <<'JSON'
{
  "providers": [],
  "memberships": [],
  "guardrails": {
    "config_test_path": "nebula",
    "reload_command": "/usr/local/bin/nebula-supervise reload %s",
    "restart_command": "/usr/local/bin/nebula-supervise restart %s",
    "status_command": "/usr/local/bin/nebula-supervise status %s",
    "warn_ip_forwarding": false,
    "expiry_warn_days": 14
  }
}
JSON
}

# ---------------------------------------------------------------------------
log "preflight"
command -v docker >/dev/null || die "docker is required"
docker info >/dev/null 2>&1 || die "the Docker daemon is not available"
if dc config 2>/dev/null | grep -q 'published:'; then
  die "the e2e compose file must not publish host ports"
fi
[[ -c /dev/net/tun ]] || die "/dev/net/tun is required for the data-plane test"
mkdir -p "$E2E_ROOT"/{lh,prov,dev-a,dev-b}
for d in lh prov dev-a dev-b; do chmod 700 "$E2E_ROOT/$d"; done
write_agent_config "$E2E_ROOT/dev-a"
write_agent_config "$E2E_ROOT/dev-b"

# ---------------------------------------------------------------------------
log "build e2e image (friendsnet binaries + real Nebula + ping)"
docker build --tag "$E2E_IMAGE" --file deploy/docker/Dockerfile.e2e . \
  >"$E2E_ROOT/build.log" 2>&1 || { tail -n 80 "$E2E_ROOT/build.log" >&2; die "image build failed"; }
ok "image built: $E2E_IMAGE"
dc run --rm --no-deps --user "$E2E_UID:$E2E_GID" lh nebula -version >/dev/null 2>&1 \
  && ok "Nebula binary is present in the image" || die "Nebula binary is missing"

# ---------------------------------------------------------------------------
log "initialize identities (one-off containers as the host user)"
dc run --rm --no-deps --user "$E2E_UID:$E2E_GID" lh fnl init \
  --dir /state/lighthouse --name lh --public-host lh \
  --claim-addr 0.0.0.0:9443 --admin-addr 127.0.0.1:9444 \
  --claim-port 9443 --transfer-start 20000 --transfer-end 20000 --udp-port 4242 \
  --yes --no-service >"$E2E_ROOT/lh.claim" 2>"$E2E_ROOT/lh.init.log" \
  || die "lighthouse init failed: $(cat "$E2E_ROOT/lh.init.log")"
dc run --rm --no-deps --user "$E2E_UID:$E2E_GID" prov fnd init \
  --dir /state/provider --name Alice --password password123 \
  --admin-addr 127.0.0.1:8444 --yes --no-service \
  >"$E2E_ROOT/prov.init" 2>&1 || die "provider init failed: $(cat "$E2E_ROOT/prov.init")"

# Teach the lighthouse to run the real Nebula process on provision/reload.
python3 - "$E2E_ROOT/lh/config.json" <<'PY'
import json, sys
p = sys.argv[1]
c = json.load(open(p))
c["nebula_bin"] = "nebula"
c["nebula_start_command"] = "/usr/local/bin/lighthouse-nebula start"
c["nebula_reload_command"] = "/usr/local/bin/lighthouse-nebula reload"
c["nebula_stop_command"] = "/usr/local/bin/lighthouse-nebula stop"
json.dump(c, open(p, "w"), indent=2)
PY
ok "identities initialized and lighthouse Nebula supervisor configured"

# ---------------------------------------------------------------------------
log "start the real-Nebula topology"
dc up -d --wait lh prov dev-a dev-b >"$E2E_ROOT/up.log" 2>&1 \
  || { cat "$E2E_ROOT/up.log" >&2; die "compose up failed"; }
for svc in lh prov dev-a dev-b; do
  wait_healthy "$svc" || die "$svc did not become healthy"
done
ok "all containers are healthy"

# ---------------------------------------------------------------------------
log "create network, claim lighthouse, enroll two devices"
net_out=$(in_c prov fnd network create --dir /state/provider --name family --groups admin,friends)
assert_contains "$net_out" "network family created" "provider created the network"

CLAIM=$(grep -m1 '^friendsnet-lighthouse://' "$E2E_ROOT/lh.claim") || die "no claim URL"
(in_c prov fnd lighthouse claim --dir /state/provider --network family "$CLAIM") \
  >"$E2E_ROOT/claim.log" 2>&1 &
claim_pid=$!
claim_id=""
for _ in $(seq 1 200); do
  if ! kill -0 "$claim_pid" 2>/dev/null; then
    wait "$claim_pid" || true
    die "claim exited early: $(cat "$E2E_ROOT/claim.log")"
  fi
  out=$(in_c lh fnl claim ls --dir /state/lighthouse 2>/dev/null || true)
  if [[ -n $out && $out != *"no pending claims"* ]]; then
    claim_id=$(printf '%s\n' "$out" | awk 'NR==1{print $1}')
    break
  fi
  sleep 0.1
done
[[ -n $claim_id ]] || { kill "$claim_pid" 2>/dev/null || true; die "claim never became pending"; }
in_c lh fnl claim accept --dir /state/lighthouse "$claim_id" >/dev/null \
  || die "claim approval failed"
wait "$claim_pid" || die "claim failed: $(cat "$E2E_ROOT/claim.log")"
ok "lighthouse claimed and provisioned"

wait_for "lighthouse Nebula process is running" \
  in_c lh sh -c 'pid=$(cat /state/lighthouse/nebula.pid 2>/dev/null) && kill -0 "$pid"'
# The claim CLI uses its own short-lived tunnel. Wait for the long-running
# `fnd serve` process to re-establish the transfer tunnel before enrolling.
wait_for "long-running provider tunnel is online" \
  in_c lh sh -c 'fnl status --dir /state/lighthouse --json | grep -q "\"tunnel_online\": true"'
lh_status=$(in_c lh fnl status --dir /state/lighthouse --json)
assert_contains "$lh_status" '"provisioned": true' "lighthouse reports provisioned"
assert_contains "$lh_status" '"transfer_address": "lh:20000"' "lighthouse advertises the transfer endpoint"

join_device() {
  local dev=$1 name=$2
  local invite cp ca
  invite=$(in_c prov fnd invite create --dir /state/provider --network family --name "$name" --groups friends | sed -n '1p')
  read -r cp ca < <(invite_fps "$invite")
  in_c "$dev" fn join --dir /state/agent --yes --name "$name" \
    --expected-cp "$cp" --expected-ca "$ca" "$invite" >"$E2E_ROOT/join-$dev.log" 2>&1 \
    || die "$dev join failed: $(cat "$E2E_ROOT/join-$dev.log")"
  ok "$dev enrolled as $name"
}
join_device dev-a laptop-a
join_device dev-b laptop-b

# The join path calls the agent's reload command, which starts real Nebula.
for dev in dev-a dev-b; do
  wait_for "$dev Nebula process is running" \
    in_c "$dev" sh -c 'pid=$(cat /state/agent/memberships/*/nebula.pid 2>/dev/null | head -n1) && kill -0 "$pid"'
  in_c "$dev" fn sync --dir /state/agent >/dev/null || die "$dev sync failed"
done

status_a=$(in_c dev-a fn status --dir /state/agent --json)
status_b=$(in_c dev-b fn status --dir /state/agent --json)
assert_contains "$status_a" '"instance_state": "running"' "dev-a agent reports a running instance"
assert_contains "$status_b" '"instance_state": "running"' "dev-b agent reports a running instance"

ip_a=$(python3 -c '
import json, sys
d = json.load(sys.stdin)
print([a.split("/")[0] for a in d["memberships"][0]["addresses"] if ":" not in a][0])' <<<"$status_a")
ip_b=$(python3 -c '
import json, sys
d = json.load(sys.stdin)
print([a.split("/")[0] for a in d["memberships"][0]["addresses"] if ":" not in a][0])' <<<"$status_b")
ip6_a=$(python3 -c '
import json, sys
d = json.load(sys.stdin)
print([a.split("/")[0] for a in d["memberships"][0]["addresses"] if ":" in a][0])' <<<"$status_a")
ip6_b=$(python3 -c '
import json, sys
d = json.load(sys.stdin)
print([a.split("/")[0] for a in d["memberships"][0]["addresses"] if ":" in a][0])' <<<"$status_b")
[[ -n $ip_a && -n $ip_b && $ip_a != "$ip_b" ]] || die "could not read distinct overlay IPv4 addresses"
[[ -n $ip6_a && -n $ip6_b && $ip6_a != "$ip6_b" ]] || die "could not read distinct overlay IPv6 addresses"
ok "overlay IPv4 addresses assigned: $ip_a / $ip_b"
ok "overlay IPv6 addresses assigned: $ip6_a / $ip6_b"

# TUN devices and routes must exist inside each device container.
tun_a=$(in_c dev-a ip -o addr show dev fn0 2>&1 || true)
tun_b=$(in_c dev-b ip -o addr show dev fn0 2>&1 || true)
assert_contains "$tun_a" "$ip_a" "dev-a TUN device carries its overlay address"
assert_contains "$tun_b" "$ip_b" "dev-b TUN device carries its overlay address"
route_a=$(in_c dev-a ip route get "$ip_b" 2>&1 || true)
assert_contains "$route_a" "dev fn0" "dev-a routes the peer overlay address through fn0"

# ---------------------------------------------------------------------------
log "ping over the Nebula overlay"
ping_ready() { in_c dev-a ping -c 1 -W 1 "$ip_b" >/dev/null 2>&1; }
wait_for "dev-a can reach dev-b (handshake complete)" ping_ready

ping_ab=$(in_c dev-a ping -c 3 -W 2 "$ip_b" 2>&1)
printf '%s\n' "$ping_ab"
assert_contains "$ping_ab" "3 packets transmitted, 3 received" "dev-a -> dev-b: all pings received"
assert_contains "$ping_ab" "0% packet loss" "dev-a -> dev-b: 0% packet loss"

ping_ba=$(in_c dev-b ping -c 3 -W 2 "$ip_a" 2>&1)
printf '%s\n' "$ping_ba"
assert_contains "$ping_ba" "3 packets transmitted, 3 received" "dev-b -> dev-a: all pings received"
assert_contains "$ping_ba" "0% packet loss" "dev-b -> dev-a: 0% packet loss"

# A second run proves the tunnel is stable, not a one-shot handshake.
ping_again=$(in_c dev-a ping -c 3 -W 2 "$ip_b" 2>&1)
assert_contains "$ping_again" "3 packets transmitted, 3 received" "dev-a -> dev-b: repeated ping succeeds"
assert_not_contains "$ping_again" "100% packet loss" "dev-a -> dev-b: no total loss on repeat"

ping6_ready() { in_c dev-a ping -6 -c 1 -W 1 "$ip6_b" >/dev/null 2>&1; }
wait_for "dev-a can reach dev-b over IPv6" ping6_ready
ping6_ab=$(in_c dev-a ping -6 -c 3 -W 2 "$ip6_b" 2>&1)
printf '%s\n' "$ping6_ab"
assert_contains "$ping6_ab" "3 packets transmitted, 3 received" "dev-a -> dev-b IPv6: all pings received"
assert_contains "$ping6_ab" "0% packet loss" "dev-a -> dev-b IPv6: 0% packet loss"

# The overlay is independent of the provider transfer tunnel.
dc stop prov >/dev/null
ping_down=$(in_c dev-a ping -c 3 -W 2 "$ip_b" 2>&1)
assert_contains "$ping_down" "3 packets transmitted, 3 received" "overlay ping survives a provider outage"
dc start prov >/dev/null
wait_healthy prov || die "provider did not restart after the outage check"

# ---------------------------------------------------------------------------
log "summary"
printf '\n%d passed, %d failed\n' "$PASS" "$FAIL"
if [[ $FAIL -ne 0 ]]; then
  printf 'failed checks:\n' >&2
  printf '  - %s\n' "${FAILED[@]}" >&2
  exit 1
fi
