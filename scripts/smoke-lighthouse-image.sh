#!/usr/bin/env bash
# Container smoke test for the lighthouse image. It builds (or loads) the image,
# starts it on an empty named volume, and checks the first-run guidance, health,
# manual claim-code minting, persistence, bridge port, admin privacy, non-root,
# and hardening contracts.
#
# Requires a Docker daemon and python3. It uses loopback host ports and removes
# everything it creates.
set -euo pipefail
cd "$(dirname "$0")/.."

IMAGE=${FNL_IMAGE:-friendsnet/fnl:smoke-test}
CT=fnl-smoke-$$
VOL=fnl-smoke-$$
VOL_CFG=fnl-smoke-cfg-$$
ROOT=$(mktemp -d "${TMPDIR:-/tmp}/fnl-smoke.XXXXXX")

cleanup() {
	docker rm -f "$CT" "${CT}-collision" "${CT}-existing" >/dev/null 2>&1 || true
	docker volume rm "$VOL" "$VOL_CFG" >/dev/null 2>&1 || true
	chmod -R u+w "$ROOT" >/dev/null 2>&1 || true
	rm -rf "$ROOT"
}
trap cleanup EXIT

fail() { echo "smoke: $*" >&2; exit 1; }
step() { echo "smoke: $*"; }

wait_health() {
	c=${1:-$CT}
	for _ in $(seq 1 100); do
		if docker exec "$c" fnl health >/dev/null 2>&1; then
			return 0
		fi
		sleep 0.1
	done
	return 1
}

step "building or loading the image"
if [ -n "${SMOKE_IMAGE_TAR:-}" ]; then
	docker load -i "$SMOKE_IMAGE_TAR" >/dev/null
	docker image inspect "$IMAGE" >/dev/null 2>&1 || fail "loaded archive does not contain $IMAGE"
else
	docker build -q -f deploy/docker/Dockerfile.fnl -t "$IMAGE" --build-arg VERSION=smoke . >/dev/null
fi

read -r CLAIM TRANSFER UDP < <(python3 - <<'PY'
import socket
socks = []
ports = []
for kind in (socket.SOCK_STREAM, socket.SOCK_STREAM, socket.SOCK_DGRAM):
    s = socket.socket(socket.AF_INET, kind)
    s.bind(("127.0.0.1", 0))
    socks.append(s)
    ports.append(s.getsockname()[1])
print(*ports)
for s in socks:
    s.close()
PY
)

step "missing public host fails clearly"
docker volume create "$VOL" >/dev/null
if docker run --rm -e FNL_AUTO_INIT=1 -v "$VOL:/var/lib/friendsnet/lighthouse" "$IMAGE" >/dev/null 2>"$ROOT/nohost.err"; then
	fail "container started without FNL_PUBLIC_HOST"
fi
grep -q 'FNL_PUBLIC_HOST is not set' "$ROOT/nohost.err" || fail "missing-host error is not actionable"

step "automatic initialization can be refused"
if docker run --rm -e FNL_AUTO_INIT=0 -e FNL_PUBLIC_HOST=127.0.0.1 \
	-v "$VOL:/var/lib/friendsnet/lighthouse" "$IMAGE" >/dev/null 2>"$ROOT/noauto.err"; then
	fail "container initialized with FNL_AUTO_INIT=0"
fi
grep -q 'FNL_AUTO_INIT=0' "$ROOT/noauto.err" || fail "auto-init refusal is not actionable"
grep -q 'config.json' "$ROOT/noauto.err" || fail "auto-init refusal does not explain config.json"
if grep -Eq 'fnl[[:space:]]+init' "$ROOT/noauto.err"; then
	fail "auto-init refusal still references the removed init command"
fi

step "non-writable bind mount is rejected"
mkdir -p "$ROOT/readonly-state"
chmod 0555 "$ROOT/readonly-state"
if docker run --rm -e FNL_PUBLIC_HOST=127.0.0.1 \
	-v "$ROOT/readonly-state:/var/lib/friendsnet/lighthouse" "$IMAGE" >/dev/null 2>"$ROOT/bind.err"; then
	fail "container initialized on a non-writable bind mount"
fi
grep -qi 'permission denied' "$ROOT/bind.err" ||
	fail "bind-mount failure is not a permission error: $(cat "$ROOT/bind.err")"

step "existing config without state is preserved and initialized"
docker volume create "$VOL_CFG" >/dev/null
docker run --rm -i --entrypoint sh -v "$VOL_CFG:/var/lib/friendsnet/lighthouse" "$IMAGE" -c \
	'cat > /var/lib/friendsnet/lighthouse/config.json && chmod 0600 /var/lib/friendsnet/lighthouse/config.json' <<'JSON'
{"name": "existing", "public_host": "127.0.0.1"}
JSON
CFG_HASH=$(docker run --rm --entrypoint sh -v "$VOL_CFG:/var/lib/friendsnet/lighthouse" "$IMAGE" -c \
	'sha256sum /var/lib/friendsnet/lighthouse/config.json' | awk '{print $1}')
docker run -d --name "${CT}-existing" -v "$VOL_CFG:/var/lib/friendsnet/lighthouse" "$IMAGE" >/dev/null
wait_health "${CT}-existing" || { docker logs "${CT}-existing" >&2 || true; fail "existing config never became healthy"; }
CFG_HASH_AFTER=$(docker exec "${CT}-existing" sha256sum /var/lib/friendsnet/lighthouse/config.json | awk '{print $1}')
[ "$CFG_HASH" = "$CFG_HASH_AFTER" ] || fail "existing config.json was overwritten"
docker exec "${CT}-existing" test -f /var/lib/friendsnet/lighthouse/state.json ||
	fail "first serve did not create state.json from existing config"
EXISTING_INSTANCE=$(docker exec "${CT}-existing" sh -c 'cat /var/lib/friendsnet/lighthouse/state.json' | python3 -c 'import json,sys; print(json.load(sys.stdin)["instance_id"])')
[ -n "$EXISTING_INSTANCE" ] || fail "existing config did not initialize an instance identity"
docker rm -f "${CT}-existing" >/dev/null

step "starting on an empty volume"
# The refusal runs above exit before writing state, so $VOL is still empty.
docker run -d --name "$CT" \
	--user 10001:10001 --read-only --cap-drop ALL --security-opt no-new-privileges \
	--init --stop-timeout 15 --tmpfs /tmp \
	-e FNL_PUBLIC_HOST=127.0.0.1 -e FNL_NAME=smoke \
	-e FNL_CLAIM_PORT="$CLAIM" \
	-e FNL_TRANSFER_PORT_START="$TRANSFER" -e FNL_TRANSFER_PORT_END="$TRANSFER" \
	-e FNL_UDP_PORT_START="$UDP" -e FNL_UDP_PORT_END="$UDP" \
	-p "$CLAIM:$CLAIM/tcp" -p "$TRANSFER:$TRANSFER/tcp" -p "$UDP:$UDP/udp" \
	-v "$VOL:/var/lib/friendsnet/lighthouse" \
	"$IMAGE" >/dev/null

wait_health || { docker logs "$CT" >&2 || true; fail "fnl health never became ready"; }

step "checking no-provider guidance in startup logs"
docker logs "$CT" 2>&1 | grep -q 'fnl claim code' ||
	fail "startup logs do not name the manual claim-code command"
if docker logs "$CT" 2>&1 | grep -q 'friendsnet-lighthouse://'; then
	fail "startup printed a claim URL"
fi

step "checking non-root runtime and volume ownership"
[ "$(docker exec "$CT" id -u)" = 10001 ] || fail "container is not running as UID 10001"
[ "$(docker exec "$CT" stat -c '%u:%g' /var/lib/friendsnet/lighthouse)" = 10001:10001 ] ||
	fail "state directory is not owned by 10001:10001"

step "checking version reporting"
[ "$(docker exec "$CT" fnl version)" = "fnl smoke" ] ||
	fail "fnl version does not report the build version: $(docker exec "$CT" fnl version)"
docker exec "$CT" nebula -version 2>&1 | grep -q '1\.12\.0' ||
	fail "bundled Nebula is not the pinned 1.12.0: $(docker exec "$CT" nebula -version 2>&1)"

step "checking hardening"
docker inspect -f '{{json .HostConfig.CapDrop}}' "$CT" | grep -q 'ALL' || fail "capabilities were not dropped"
[ "$(docker inspect -f '{{len .HostConfig.CapAdd}}' "$CT")" = 0 ] || fail "container adds capabilities"
[ "$(docker inspect -f '{{.HostConfig.Privileged}}' "$CT")" = false ] || fail "container is privileged"
[ "$(docker inspect -f '{{.HostConfig.NetworkMode}}' "$CT")" = bridge ] || fail "container is not using a bridge network"
if docker inspect -f '{{range .Mounts}}{{.Source}}{{"\n"}}{{end}}' "$CT" | grep -q 'docker.sock'; then
	fail "Docker socket is mounted"
fi
docker inspect -f '{{.Config.User}}' "$CT" | grep -q '^10001' || fail "configured user is not 10001"

step "checking the published port contract"
docker port "$CT" "$CLAIM/tcp" | grep -q ":$CLAIM\$" || fail "claim port is not published"
docker port "$CT" "$TRANSFER/tcp" | grep -q ":$TRANSFER\$" || fail "transfer port is not published"
docker port "$CT" "$UDP/udp" | grep -q ":$UDP\$" || fail "UDP port is not published"
if docker port "$CT" 2>/dev/null | grep -q ':9444'; then
	fail "admin port is published"
fi

step "transfer port collision fails clearly"
if timeout 30 docker run --rm -d --name "${CT}-collision" \
	-p "$TRANSFER:$TRANSFER/tcp" -v "$VOL:/var/lib/friendsnet/lighthouse" \
	-e FNL_PUBLIC_HOST=127.0.0.1 "$IMAGE" >/dev/null 2>"$ROOT/collision.err"; then
	fail "a second container started on the occupied transfer port"
fi
grep -qi 'port is already allocated\|address already in use' "$ROOT/collision.err" ||
	fail "transfer port collision error is not actionable: $(cat "$ROOT/collision.err")"

python3 - "$CLAIM" "$TRANSFER" <<'PY'
import socket, sys
for port, label in ((int(sys.argv[1]), "claim"), (int(sys.argv[2]), "transfer")):
    s = socket.socket()
    s.settimeout(2)
    try:
        s.connect(("127.0.0.1", port))
    except OSError as err:
        raise SystemExit(f"smoke: {label} port is not reachable: {err}")
    finally:
        s.close()
PY

step "checking manual claim-code minting and rotation"
INSTANCE=$(docker exec "$CT" sh -c 'cat /var/lib/friendsnet/lighthouse/state.json' | python3 -c 'import json,sys; print(json.load(sys.stdin)["instance_id"])')
CLAIM_OUT=$(docker exec "$CT" fnl claim code)
FIRST_URL=$(printf '%s\n' "$CLAIM_OUT" | grep -o 'friendsnet-lighthouse://[^ ]*' | head -1)
[ -n "$FIRST_URL" ] || fail "fnl claim code did not print a claim URL"
printf '%s\n' "$CLAIM_OUT" | grep -q 'expires:' || fail "fnl claim code did not print an expiry"
STATE_HASH=$(docker exec "$CT" sha256sum /var/lib/friendsnet/lighthouse/state.json | awk '{print $1}')

step "restarting and checking that no code is minted automatically"
docker restart "$CT" >/dev/null
wait_health || { docker logs "$CT" >&2 || true; fail "fnl health failed after restart"; }
AFTER_INSTANCE=$(docker exec "$CT" sh -c 'cat /var/lib/friendsnet/lighthouse/state.json' | python3 -c 'import json,sys; print(json.load(sys.stdin)["instance_id"])')
AFTER_HASH=$(docker exec "$CT" sha256sum /var/lib/friendsnet/lighthouse/state.json | awk '{print $1}')
[ "$INSTANCE" = "$AFTER_INSTANCE" ] || fail "instance identity changed across restart"
[ "$STATE_HASH" = "$AFTER_HASH" ] || fail "restart rewrote the state file or minted a new code"

step "checking explicit claim-code rotation"
ROTATED_URL=$(docker exec "$CT" fnl claim code | grep -o 'friendsnet-lighthouse://[^ ]*' | head -1)
[ -n "$ROTATED_URL" ] || fail "rotation did not print a claim URL"
[ "$ROTATED_URL" != "$FIRST_URL" ] || fail "fnl claim code did not rotate the claim URL"

step "checking graceful stop"
START_NS=$(date +%s%N)
docker stop "$CT" >/dev/null
END_NS=$(date +%s%N)
ELAPSED_MS=$(( (END_NS - START_NS) / 1000000 ))
[ "$ELAPSED_MS" -lt 10000 ] || fail "docker stop took ${ELAPSED_MS}ms, longer than the grace period"

echo "smoke: lighthouse image OK (claim=$CLAIM transfer=$TRANSFER udp=$UDP stop=${ELAPSED_MS}ms)"
