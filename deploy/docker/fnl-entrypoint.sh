#!/bin/sh
# Container entrypoint: initialize the lighthouse once on an empty state volume,
# print the single-use claim URL, then serve. Any explicit arguments are handed
# to exec unchanged.
set -eu

if [ "$#" -gt 0 ]; then
	exec "$@"
fi

dir=${FNL_DIR:-/var/lib/friendsnet/lighthouse}
name=${FNL_NAME:-lighthouse}
public_host=${FNL_PUBLIC_HOST:-}
claim_port=${FNL_CLAIM_PORT:-9443}
transfer_port=${FNL_TRANSFER_PORT:-20000}
udp_port=${FNL_UDP_PORT:-4242}
auto_init=${FNL_AUTO_INIT:-1}

if [ ! -f "$dir/state.json" ]; then
	if [ "$auto_init" = "0" ]; then
		cat >&2 <<EOF
fnl: $dir is not initialized and FNL_AUTO_INIT=0.
Initialize the volume explicitly, then restart the container:
  docker compose run --rm lighthouse fnl init --dir $dir --name $name \\
    --public-host <public-host> --claim-port $claim_port \\
    --transfer-start $transfer_port --transfer-end $transfer_port --udp-port $udp_port \\
    --yes --no-service
EOF
		exit 1
	fi
	if [ -z "$public_host" ]; then
		cat >&2 <<'EOF'
fnl: the state volume is empty and FNL_PUBLIC_HOST is not set.
Set FNL_PUBLIC_HOST to the hostname or IP providers and devices use to reach
this lighthouse, then start the container again.
EOF
		exit 1
	fi
	# --yes --no-service keeps the container path deterministic even when it is
	# attached to a TTY: no prompts, no systemd user service.
	fnl init --dir "$dir" --name "$name" --public-host "$public_host" \
		--claim-addr "0.0.0.0:$claim_port" --claim-port "$claim_port" \
		--transfer-start "$transfer_port" --transfer-end "$transfer_port" \
		--udp-port "$udp_port" --yes --no-service
fi

exec fnl serve --dir "$dir"
