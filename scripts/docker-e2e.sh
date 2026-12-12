#!/usr/bin/env bash
# Multi-container end-to-end test for the full friendsnet stack.
#
# The host only drives Docker. Every friendsnet process (fnd, fnl, fn) runs in
# its own container on a private compose network; no host ports are published
# and no binary is started on the host.
#
# Topology:
#   lh-a   public lighthouse/transfer node for Alice
#   lh-b   public lighthouse/transfer node for Bob
#   prov-a private provider (behind NAT, no published ports)
#   prov-b private provider (behind NAT, no published ports)
#   dev-a  device that joins both providers
#   dev-b  second device on Alice's network
#   dev-c  third device used for fingerprint-pinning checks
set -euo pipefail

cd "$(dirname "$0")/.."

COMPOSE_FILE=${COMPOSE_FILE:-deploy/docker/e2e/compose.yml}
PROJECT=${COMPOSE_PROJECT_NAME:-friendsnet-e2e-$$}
export E2E_IMAGE=${E2E_IMAGE:-friendsnet/e2e:local}
export E2E_ROOT=${E2E_ROOT:-$(mktemp -d "${TMPDIR:-/tmp}/friendsnet-e2e.XXXXXX")}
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

assert_eq() {
  local got=$1 want=$2 label=$3
  if [[ $got == "$want" ]]; then ok "$label"; else bad "$label (got: $got want: $want)"; fi
}

dump_logs() {
  [[ $DUMPED -eq 1 ]] && return 0
  DUMPED=1
  echo "--- compose status ---" >&2
  dc ps >&2 || true
  for svc in lh-a lh-b prov-a prov-b dev-a dev-b dev-c; do
    echo "--- $svc logs ---" >&2
    dc logs --no-color --tail=120 "$svc" >&2 || true
  done
}

cleanup() {
  local rc=$?
  if [[ $rc -ne 0 ]]; then dump_logs; fi
  dc down -v --remove-orphans >/dev/null 2>&1 || true
  if [[ ${KEEP_E2E_ROOT:-0} == 1 ]]; then
    echo "kept e2e state at $E2E_ROOT" >&2
  else
    rm -rf "$E2E_ROOT"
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
  for _ in $(seq 1 150); do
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

invite_token() {
  python3 - "$1" <<'PY'
import base64, json, sys
frag = sys.argv[1].split('#', 1)[1]
pad = '=' * (-len(frag) % 4)
print(json.loads(base64.urlsafe_b64decode(frag + pad))['token'])
PY
}

# ---------------------------------------------------------------------------
log "preflight"
command -v docker >/dev/null || die "docker is required"
docker info >/dev/null 2>&1 || die "the Docker daemon is not available"
# Enforce the isolation promise: only the private compose bridge is used.
if dc config 2>/dev/null | grep -q 'published:'; then
  die "the e2e compose file must not publish host ports"
fi
mkdir -p "$E2E_ROOT"/{lh-a,lh-b,prov-a,prov-b,dev-a,dev-b,dev-c}
for d in lh-a lh-b prov-a prov-b dev-a dev-b dev-c; do
  chmod 700 "$E2E_ROOT/$d"
done

# Agent-local guardrails stub Nebula/systemd; the test validates reconciliation
# and state, not a real TUN data plane.
write_agent_config() {
  local dir=$1
  cat >"$dir/config.json" <<'JSON'
{
  "providers": [],
  "memberships": [],
  "guardrails": {
    "config_test_path": "true",
    "reload_command": "true %s",
    "restart_command": "true %s",
    "status_command": "echo active",
    "warn_ip_forwarding": false,
    "expiry_warn_days": 14
  }
}
JSON
}
write_agent_config "$E2E_ROOT/dev-a"
write_agent_config "$E2E_ROOT/dev-b"
write_agent_config "$E2E_ROOT/dev-c"

# ---------------------------------------------------------------------------
log "build e2e image"
docker build --tag "$E2E_IMAGE" --file deploy/docker/Dockerfile.e2e . \
  >"$E2E_ROOT/build.log" 2>&1 || { tail -n 80 "$E2E_ROOT/build.log" >&2; die "image build failed"; }
ok "image built: $E2E_IMAGE"

# ---------------------------------------------------------------------------
log "initialize provider and lighthouse identities (one-off containers)"
dc run --rm --no-deps lh-a fnl init \
  --dir /state/lighthouse --name lh-a --public-host lh-a \
  --claim-addr 0.0.0.0:9443 --admin-addr 127.0.0.1:9444 \
  --claim-port 9443 --transfer-start 20000 --transfer-end 20010 --udp-port 4242 \
  --yes --no-service >"$E2E_ROOT/lh-a.claim" 2>"$E2E_ROOT/lh-a.init.log" \
  || die "lh-a init failed: $(cat "$E2E_ROOT/lh-a.init.log")"
dc run --rm --no-deps lh-b fnl init \
  --dir /state/lighthouse --name lh-b --public-host lh-b \
  --claim-addr 0.0.0.0:9443 --admin-addr 127.0.0.1:9444 \
  --claim-port 9443 --transfer-start 20000 --transfer-end 20010 --udp-port 4242 \
  --yes --no-service >"$E2E_ROOT/lh-b.claim" 2>"$E2E_ROOT/lh-b.init.log" \
  || die "lh-b init failed: $(cat "$E2E_ROOT/lh-b.init.log")"

dc run --rm --no-deps prov-a fnd init \
  --dir /state/provider --name Alice --password password123 \
  --admin-addr 127.0.0.1:8444 --yes --no-service \
  >"$E2E_ROOT/prov-a.init" 2>&1 || die "prov-a init failed: $(cat "$E2E_ROOT/prov-a.init")"
dc run --rm --no-deps prov-b fnd init \
  --dir /state/provider --name Bob --password password123 \
  --admin-addr 127.0.0.1:8444 --yes --no-service \
  >"$E2E_ROOT/prov-b.init" 2>&1 || die "prov-b init failed: $(cat "$E2E_ROOT/prov-b.init")"

CLAIM_A=$(grep -m1 '^friendsnet-lighthouse://' "$E2E_ROOT/lh-a.claim") || die "lh-a did not print a claim URL"
CLAIM_B=$(grep -m1 '^friendsnet-lighthouse://' "$E2E_ROOT/lh-b.claim") || die "lh-b did not print a claim URL"
ok "provider and lighthouse state initialized"

# ---------------------------------------------------------------------------
log "start the multi-machine topology"
dc up -d --wait lh-a lh-b prov-a prov-b dev-a dev-b dev-c >"$E2E_ROOT/up.log" 2>&1 \
  || { cat "$E2E_ROOT/up.log" >&2; die "compose up failed"; }
for svc in lh-a lh-b prov-a prov-b dev-a dev-b dev-c; do
  wait_healthy "$svc" || die "$svc did not become healthy"
done
ok "all containers are healthy"

# ---------------------------------------------------------------------------
log "provider creates independent networks"
net_a=$(in_c prov-a fnd network create --dir /state/provider --name family --groups admin,friends)
net_b=$(in_c prov-b fnd network create --dir /state/provider --name lab --groups admin,friends)
assert_contains "$net_a" "network family created" "provider A created family"
assert_contains "$net_b" "network lab created" "provider B created lab"
prefix_a=$(printf '%s\n' "$net_a" | sed -n 's/^  ipv6: //p')
prefix_b=$(printf '%s\n' "$net_b" | sed -n 's/^  ipv6: //p')
[[ -n $prefix_a && -n $prefix_b && $prefix_a != "$prefix_b" ]] && ok "independent IPv6 prefixes" || bad "independent IPv6 prefixes"

# ---------------------------------------------------------------------------
log "reverse lighthouse claim: provider outbound, operator approval"
claim_one() {
  local prov=$1 lh=$2 network=$3 url=$4 logfile=$5
  (in_c "$prov" fnd lighthouse claim --dir /state/provider --network "$network" "$url") >"$logfile" 2>&1 &
  local pid=$!
  local id="" out
  for _ in $(seq 1 200); do
    if ! kill -0 "$pid" 2>/dev/null; then
      wait "$pid" || true
      die "claim for $prov exited before becoming pending: $(cat "$logfile")"
    fi
    out=$(in_c "$lh" fnl claim ls --dir /state/lighthouse 2>/dev/null || true)
    if [[ -n $out && $out != *"no pending claims"* ]]; then
      id=$(printf '%s\n' "$out" | awk 'NR==1{print $1}')
      break
    fi
    sleep 0.1
  done
  [[ -n $id ]] || { kill "$pid" 2>/dev/null || true; die "claim for $prov never became pending"; }
  in_c "$lh" fnl claim accept --dir /state/lighthouse "$id" >/dev/null \
    || die "operator approval for $id failed"
  wait "$pid" || die "claim command for $prov failed: $(cat "$logfile")"
  # The claim CLI's tunnel is short-lived and dies with the process. Drain
  # it so the later "tunnel is online" check observes the provider's
  # long-running serve process reconnecting, not the dying claim tunnel.
  for _ in $(seq 1 20); do
    if in_c "$lh" sh -c 'fnl status --dir /state/lighthouse --json | grep -q "\"tunnel_online\": false'; then break; fi
    sleep 0.1
  done
  ok "claim approved: $prov -> $lh ($id)"
}

claim_one prov-a lh-a family "$CLAIM_A" "$E2E_ROOT/claim-a.log"
claim_one prov-b lh-b lab "$CLAIM_B" "$E2E_ROOT/claim-b.log"

wait_for "lh-a reports provisioned" \
  in_c lh-a sh -c 'fnl status --dir /state/lighthouse --json | grep -q "\"provisioned\": true"'
wait_for "lh-a tunnel is online" \
  in_c lh-a sh -c 'fnl status --dir /state/lighthouse --json | grep -q "\"tunnel_online\": true"'
wait_for "lh-b reports provisioned" \
  in_c lh-b sh -c 'fnl status --dir /state/lighthouse --json | grep -q "\"provisioned\": true"'
wait_for "lh-b tunnel is online" \
  in_c lh-b sh -c 'fnl status --dir /state/lighthouse --json | grep -q "\"tunnel_online\": true"'

status_lh_a=$(in_c lh-a fnl status --dir /state/lighthouse --json)
status_lh_b=$(in_c lh-b fnl status --dir /state/lighthouse --json)
assert_contains "$status_lh_a" '"provider_name": "Alice"' "lh-a bound to Alice"
assert_contains "$status_lh_b" '"provider_name": "Bob"' "lh-b bound to Bob"
assert_contains "$status_lh_a" '"transfer_address": "lh-a:20000"' "lh-a advertises a public transfer endpoint"
assert_contains "$status_lh_b" '"transfer_address": "lh-b:20000"' "lh-b advertises a public transfer endpoint"

# An already-claimed lighthouse refuses a second claim: the lighthouse
# rejects the duplicate binding before it even validates the code itself.
reuse_out=$(in_c prov-b fnd lighthouse claim --dir /state/provider --network lab "$CLAIM_A" 2>&1) && reuse_rc=0 || reuse_rc=$?
[[ $reuse_rc -ne 0 ]] && ok "already-claimed lighthouse rejects a second claim" || bad "already-claimed lighthouse accepted a second claim"

# ---------------------------------------------------------------------------
log "invites, fingerprint pinning, and enrollment"
invite_b=$(in_c prov-a fnd invite create --dir /state/provider --network family --name laptop-b --groups friends | sed -n '1p')
read -r cp_a ca_a < <(invite_fps "$invite_b")
[[ -n $cp_a && -n $ca_a ]] || die "could not parse invite fingerprints"

join_bad=$(in_c dev-b fn join --dir /state/agent --yes --name laptop-b \
  --expected-cp "$cp_a" --expected-ca "sha256:0000000000000000000000000000000000000000000000000000000000000000" \
  "$invite_b" 2>&1) && bad_rc=0 || bad_rc=$?
[[ $bad_rc -ne 0 ]] && ok "wrong expected CA aborts before enrollment" || bad "wrong expected CA was accepted"
assert_contains "$join_bad" "CA fingerprint mismatch" "CA mismatch is reported"
invite_line=$(in_c prov-a fnd invite ls --dir /state/provider --network family | grep 'name=laptop-b')
assert_contains "$invite_line" "used=no" "failed join did not consume the invite"

in_c dev-b fn join --dir /state/agent --yes --name laptop-b \
  --expected-cp "$cp_a" --expected-ca "$ca_a" "$invite_b" >"$E2E_ROOT/join-b.log" 2>&1 \
  || die "dev-b join failed: $(cat "$E2E_ROOT/join-b.log")"
ok "dev-b enrolled through the transfer endpoint"

status_b=$(in_c dev-b fn status --dir /state/agent --json)
assert_contains "$status_b" '"network": "family"' "dev-b membership is family"
assert_contains "$status_b" '"provider": "Alice"' "dev-b sees provider Alice"
assert_contains "$status_b" '"transfer_endpoint": "lh-a:20000"' "dev-b used the lighthouse endpoint"

# A third device first pins the wrong control plane and proves the invite
# survives, then enrolls correctly.
invite_c=$(in_c prov-a fnd invite create --dir /state/provider --network family --name laptop-c --groups friends | sed -n '1p')
read -r cp_c ca_c < <(invite_fps "$invite_c")
join_c_bad=$(in_c dev-c fn join --dir /state/agent --yes --name laptop-c \
  --expected-cp "sha256:0000000000000000000000000000000000000000000000000000000000000000" \
  --expected-ca "$ca_c" "$invite_c" 2>&1) && c_bad_rc=0 || c_bad_rc=$?
[[ $c_bad_rc -ne 0 ]] && ok "wrong expected control-plane pin aborts" || bad "wrong expected control-plane pin was accepted"
assert_contains "$join_c_bad" "control-plane fingerprint mismatch" "control-plane mismatch is reported"
invite_c_line=$(in_c prov-a fnd invite ls --dir /state/provider --network family | grep 'name=laptop-c')
assert_contains "$invite_c_line" "used=no" "failed pin check did not consume the invite"
in_c dev-c fn join --dir /state/agent --yes --name laptop-c \
  --expected-cp "$cp_c" --expected-ca "$ca_c" "$invite_c" >"$E2E_ROOT/join-c.log" 2>&1 \
  || die "dev-c join failed: $(cat "$E2E_ROOT/join-c.log")"
ok "dev-c enrolled after the failed pin attempt"

invite_a=$(in_c prov-a fnd invite create --dir /state/provider --network family --name laptop-a --groups friends | sed -n '1p')
read -r cp_a2 ca_a2 < <(invite_fps "$invite_a")
in_c dev-a fn join --dir /state/agent --yes --name laptop-a \
  --expected-cp "$cp_a2" --expected-ca "$ca_a2" "$invite_a" >"$E2E_ROOT/join-a.log" 2>&1 \
  || die "dev-a join family failed: $(cat "$E2E_ROOT/join-a.log")"
ok "dev-a joined provider A"

invite_lab=$(in_c prov-b fnd invite create --dir /state/provider --network lab --name laptop-a-lab --groups friends | sed -n '1p')
read -r cp_b ca_b < <(invite_fps "$invite_lab")
in_c dev-a fn join --dir /state/agent --yes --name laptop-a-lab \
  --expected-cp "$cp_b" --expected-ca "$ca_b" "$invite_lab" >"$E2E_ROOT/join-lab.log" 2>&1 \
  || die "dev-a join lab failed: $(cat "$E2E_ROOT/join-lab.log")"
ok "dev-a joined provider B"

status_a=$(in_c dev-a fn status --dir /state/agent --json)
assert_contains "$status_a" '"network": "family"' "dev-a has the family membership"
assert_contains "$status_a" '"network": "lab"' "dev-a has the lab membership"
assert_contains "$status_a" '"provider": "Alice"' "dev-a trust anchor includes Alice"
assert_contains "$status_a" '"provider": "Bob"' "dev-a trust anchor includes Bob"
family_tun=$(python3 -c 'import json,sys; d=json.load(sys.stdin); print([m["tun"] for m in d["memberships"] if m["network"]=="family"][0])' <<<"$status_a")
lab_tun=$(python3 -c 'import json,sys; d=json.load(sys.stdin); print([m["tun"] for m in d["memberships"] if m["network"]=="lab"][0])' <<<"$status_a")
[[ -n $family_tun && -n $lab_tun && $family_tun != "$lab_tun" ]] && ok "per-membership TUN devices differ" || bad "per-membership TUN devices differ"
family_svc=$(python3 -c 'import json,sys; d=json.load(sys.stdin); print([m["service"] for m in d["memberships"] if m["network"]=="family"][0])' <<<"$status_a")
lab_svc=$(python3 -c 'import json,sys; d=json.load(sys.stdin); print([m["service"] for m in d["memberships"] if m["network"]=="lab"][0])' <<<"$status_a")
[[ -n $family_svc && -n $lab_svc && $family_svc != "$lab_svc" ]] && ok "per-membership service units differ" || bad "per-membership service units differ"
family_key=$(python3 -c 'import json,sys; d=json.load(sys.stdin); print([m["key"] for m in d["memberships"] if m["network"]=="family"][0])' <<<"$status_a")

# ---------------------------------------------------------------------------
log "device-owned exposure and provider-scoped visibility"
in_c dev-a fn expose add --dir /state/agent --network family --service ssh --port 22 --proto tcp --allow friends >/dev/null
in_c dev-a fn expose add --dir /state/agent --network lab --service grafana --port 3000 --proto tcp --allow friends >/dev/null
expose_ls=$(in_c dev-a fn expose ls --dir /state/agent)
assert_contains "$expose_ls" "ssh" "expose.yaml lists ssh"
assert_contains "$expose_ls" "grafana" "expose.yaml lists grafana"

sync_a=$(in_c dev-a fn sync --dir /state/agent)
assert_not_contains "$sync_a" "provider unreachable" "dev-a synced both providers"
[[ $(printf '%s\n' "$sync_a" | wc -l) -eq 2 ]] && ok "sync reported two memberships" || bad "sync reported two memberships (got $(printf '%s\n' "$sync_a" | wc -l))"
sync_b=$(in_c dev-b fn sync --dir /state/agent)
assert_contains "$sync_b" "rev=" "dev-b synced its membership"
assert_not_contains "$sync_b" "provider unreachable" "dev-b provider reachable"
in_c dev-c fn sync --dir /state/agent >/dev/null

hosts_a=$(in_c prov-a fnd host ls --dir /state/provider --network family --json)
hosts_b=$(in_c prov-b fnd host ls --dir /state/provider --network lab --json)
assert_contains "$hosts_a" '"name": "laptop-a"' "provider A sees laptop-a"
assert_contains "$hosts_a" '"name": "laptop-b"' "provider A sees laptop-b"
assert_contains "$hosts_a" '"name": "laptop-c"' "provider A sees laptop-c"
assert_not_contains "$hosts_a" '"effective_exposure"' "provider A does not receive host exposure"
assert_not_contains "$hosts_a" '"health"' "provider A does not receive host health"
assert_not_contains "$hosts_a" '"service": "ssh"' "provider A does not receive local rules"
assert_not_contains "$hosts_a" '"service": "grafana"' "provider A cannot see provider B's rule"
assert_contains "$hosts_b" '"name": "laptop-a-lab"' "provider B sees the lab host"
assert_not_contains "$hosts_b" '"name": "laptop-b"' "provider B does not see provider A's host"

# Files on the device volumes prove the rendered rules are membership-scoped.
configs_a=$(find "$E2E_ROOT/dev-a/memberships" -name config.yml -type f)
[[ $(printf '%s\n' "$configs_a" | sed '/^$/d' | wc -l) -eq 2 ]] && ok "two rendered membership configs" || bad "two rendered membership configs"
family_cfg=$(grep -rl 'port: 22' "$E2E_ROOT/dev-a/memberships" 2>/dev/null || true)
lab_cfg=$(grep -rl 'port: 3000' "$E2E_ROOT/dev-a/memberships" 2>/dev/null || true)
[[ -n $family_cfg && -n $lab_cfg && $family_cfg != "$lab_cfg" ]] && ok "exposure rules render into different membership configs" || bad "exposure rules render into different membership configs"
[[ -n $family_cfg ]] && assert_contains "$(cat "$family_cfg")" 'group: "friends"' "group-based rule rendered"
[[ -n $lab_cfg ]] && assert_not_contains "$(cat "$lab_cfg")" "port: 22" "lab config has no ssh rule"

# ---------------------------------------------------------------------------
log "transfer boundary: host protocol only, no provider device API"
if in_c dev-a curl -s --max-time 2 http://lh-a:20000/ >/dev/null 2>&1; then
  bad "transfer port answered a plain HTTP request"
else
  ok "transfer port does not speak HTTP"
fi
if in_c dev-a curl -s --max-time 2 http://prov-a:8443/ >/dev/null 2>&1; then
  bad "provider exposes a device listener"
else
  ok "provider has no reachable device listener"
fi
token_a=$(invite_token "$invite_a")
if grep -rq --binary-files=text -- "$token_a" "$E2E_ROOT/lh-a" 2>/dev/null; then
  bad "lighthouse state does not contain the enrollment token"
else
  ok "lighthouse state does not contain the enrollment token"
fi

# ---------------------------------------------------------------------------
log "provider offline tolerance and recovery"
dc stop prov-a >/dev/null
offline=$(in_c dev-a fn sync --dir /state/agent)
assert_not_contains "$offline" "provider unreachable" "dev-a reads cached state while provider A is offline"
offline_status=$(in_c dev-a fn status --dir /state/agent --json)
assert_contains "$offline_status" '"network": "family"' "last-known-good family state retained offline"
assert_contains "$offline_status" '"network": "lab"' "dev-a still reaches provider B while A is down"
dc start prov-a >/dev/null
wait_healthy prov-a || die "prov-a did not restart"
recovered=""
for _ in $(seq 1 100); do
  recovered=$(in_c dev-a fn sync --dir /state/agent 2>&1 || true)
  if [[ $recovered != *"provider unreachable"* && $(printf '%s\n' "$recovered" | wc -l) -eq 2 ]]; then
    break
  fi
  sleep 0.3
done
assert_not_contains "$recovered" "provider unreachable" "dev-a polling recovered after provider restart"

# ---------------------------------------------------------------------------
log "lighthouse restart preserves the transfer mapping"
dc restart lh-a >/dev/null
wait_healthy lh-a || die "lh-a did not restart"
status_after_restart=""
for _ in $(seq 1 150); do
  status_after_restart=$(in_c lh-a fnl status --dir /state/lighthouse --json 2>/dev/null || true)
  if [[ $status_after_restart == *'"tunnel_online": true'* && $status_after_restart == *'"provisioned": true'* ]]; then
    break
  fi
  sleep 0.2
done
assert_contains "$status_after_restart" '"transfer_address": "lh-a:20000"' "transfer address survived restart"
restart_ports=$(python3 -c 'import json,sys; print(",".join(str(p) for p in json.load(sys.stdin)["transfer_ports"]))' <<<"$status_after_restart")
assert_eq "$restart_ports" "20000" "transfer port survived restart"
recovered=""
for _ in $(seq 1 100); do
  recovered=$(in_c dev-a fn sync --dir /state/agent 2>&1 || true)
  if [[ $recovered != *"provider unreachable"* ]]; then break; fi
  sleep 0.3
done
assert_not_contains "$recovered" "provider unreachable" "agent polling resumed after lighthouse restart"

# ---------------------------------------------------------------------------
log "group change, revocation, and per-membership blocklist"
host_a_json=$(in_c prov-a fnd host ls --dir /state/provider --network family --json)
host_a_id=$(python3 -c '
import json,sys
d=json.load(sys.stdin)
print([h["host_id"] for h in d if h["name"]=="laptop-a"][0])' <<<"$host_a_json")
host_b_id=$(python3 -c '
import json,sys
d=json.load(sys.stdin)
print([h["host_id"] for h in d if h["name"]=="laptop-b"][0])' <<<"$host_a_json")
host_b_fp=$(python3 -c '
import json,sys
d=json.load(sys.stdin)
print([h["cert_fingerprint"] for h in d if h["name"]=="laptop-b"][0])' <<<"$host_a_json")
[[ -n $host_a_id && -n $host_b_id && -n $host_b_fp ]] || die "could not read host IDs/fingerprint"

groups_out=$(in_c prov-a fnd host groups --dir /state/provider --id "$host_a_id" --groups admin)
assert_contains "$groups_out" "groups updated" "group change accepted"
in_c dev-a fn sync --dir /state/agent >/dev/null
status_a=$(in_c dev-a fn status --dir /state/agent --json)
if python3 -c '
import json,sys
d=json.load(sys.stdin)
m=[x for x in d["memberships"] if x["network"]=="family"][0]
sys.exit(0 if "admin" in m["groups"] else 1)' <<<"$status_a"; then
  ok "agent applied the new groups"
else
  bad "agent applied the new groups"
fi

in_c prov-a fnd host revoke --dir /state/provider --id "$host_b_id" >/dev/null
hosts_a=$(in_c prov-a fnd host ls --dir /state/provider --network family --json)
assert_contains "$hosts_a" '"revoked_at"' "provider A records the revocation"
revoked_b=$(in_c dev-b fn sync --dir /state/agent 2>&1 || true)
assert_contains "$revoked_b" "not_found" "revoked device cannot fetch state"
# The peer device must receive the revoked fingerprint in its blocklist.
in_c dev-a fn sync --dir /state/agent >/dev/null
blocklists=$(find "$E2E_ROOT/dev-a/memberships" -name blocklist.txt -type f)
bl_found=0
for bl in $blocklists; do
  if grep -q -- "$host_b_fp" "$bl"; then bl_found=1; fi
done
[[ $bl_found -eq 1 ]] && ok "peer applied the revoked fingerprint to its blocklist" || bad "peer applied the revoked fingerprint to its blocklist"
hosts_b=$(in_c prov-b fnd host ls --dir /state/provider --network lab --json)
assert_not_contains "$hosts_b" '"revoked_at"' "provider B membership is unaffected by provider A revocation"

# ---------------------------------------------------------------------------
log "CA rotation with an old-CA host still live"
rotate_out=$(in_c prov-a fnd ca rotate --dir /state/provider --network family)
assert_contains "$rotate_out" "successor CA" "provider A rotated its CA"
in_c dev-a fn sync --dir /state/agent >/dev/null
ca_file="$E2E_ROOT/dev-a/memberships/$family_key/ca.crt"
[[ -f $ca_file ]] || die "agent did not write the family CA bundle"
ca_count=$(grep -c 'BEGIN NEBULA CERTIFICATE' "$ca_file" || true)
[[ $ca_count -ge 2 ]] && ok "agent trust bundle contains both CAs" || bad "agent trust bundle contains both CAs (got $ca_count)"
retire_out=$(in_c prov-a fnd ca retire --dir /state/provider --network family 2>&1) && retire_rc=0 || retire_rc=$?
[[ $retire_rc -ne 0 ]] && ok "retirement blocked while old-CA hosts live" || bad "retirement succeeded with live old-CA hosts"
assert_contains "$retire_out" "still depend" "retirement error names dependent hosts"

# ---------------------------------------------------------------------------
log "backup, restore, and audit"
in_c prov-a fnd backup --dir /state/provider --out /tmp/fnd-backup.tar.gz >/dev/null
restore_out=$(in_c prov-a fnd restore --dir /tmp/fnd-restored --in /tmp/fnd-backup.tar.gz)
assert_contains "$restore_out" "restored provider Alice" "backup restores into a clean directory"
restored_nets=$(in_c prov-a fnd network ls --dir /tmp/fnd-restored)
assert_contains "$restored_nets" "family" "restored provider has the network"

audit=$(in_c prov-a fnd audit --dir /state/provider)
assert_contains "$audit" "host.enroll" "audit records enrollment"
assert_contains "$audit" "invite.create" "audit records invite creation"
assert_contains "$audit" "lighthouse.claim" "audit records the lighthouse claim"
assert_contains "$audit" "ca.rotate" "audit records CA rotation"
assert_contains "$audit" "host.revoke" "audit records host revocation"
assert_not_contains "$audit" "PRIVATE KEY" "audit contains no private keys"

# ---------------------------------------------------------------------------
log "leave one membership without disturbing the other"
in_c dev-a fn leave --dir /state/agent Alice/family >/dev/null
status_after_leave=$(in_c dev-a fn status --dir /state/agent --json)
assert_contains "$status_after_leave" '"network": "lab"' "dev-a kept the lab membership"
assert_not_contains "$status_after_leave" '"network": "family"' "dev-a removed the family membership"
lab_cfgs=$(find "$E2E_ROOT/dev-a/memberships" -name config.yml -type f | wc -l)
[[ $lab_cfgs -eq 1 ]] && ok "only the remaining membership state is on disk" || bad "only the remaining membership state is on disk (got $lab_cfgs)"
hosts_b=$(in_c prov-b fnd host ls --dir /state/provider --network lab --json)
assert_contains "$hosts_b" '"name": "laptop-a-lab"' "provider B is still serving lab"

# ---------------------------------------------------------------------------
log "summary"
printf '\n%d passed, %d failed\n' "$PASS" "$FAIL"
if [[ $FAIL -ne 0 ]]; then
  printf 'failed checks:\n' >&2
  printf '  - %s\n' "${FAILED[@]}" >&2
  exit 1
fi
