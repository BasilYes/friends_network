#!/bin/sh
# Container entrypoint: initialize the lighthouse once on an empty state volume,
# log how to mint a claim URL manually, then serve. Any explicit arguments are
# handed to exec unchanged.
set -eu

if [ "$#" -gt 0 ]; then
	exec "$@"
fi

dir=${FNL_DIR:-/var/lib/friendsnet/lighthouse}
name=${FNL_NAME:-lighthouse}
public_host=${FNL_PUBLIC_HOST:-}
claim_port=${FNL_CLAIM_PORT:-9443}
transfer_start=${FNL_TRANSFER_PORT_START:-20000}
transfer_end=${FNL_TRANSFER_PORT_END:-20100}
udp_start=${FNL_UDP_PORT_START:-6000}
udp_end=${FNL_UDP_PORT_END:-6100}
auto_init=${FNL_AUTO_INIT:-1}

# Deprecated single-port aliases.
if [ -n "${FNL_TRANSFER_PORT:-}" ]; then
	transfer_start=$FNL_TRANSFER_PORT
	transfer_end=$FNL_TRANSFER_PORT
fi
if [ -n "${FNL_UDP_PORT:-}" ]; then
	udp_start=$FNL_UDP_PORT
	udp_end=$FNL_UDP_PORT
fi

if [ ! -f "$dir/state.json" ]; then
	if [ "$auto_init" = "0" ]; then
		cat >&2 <<EOF
fnl: $dir is not initialized and FNL_AUTO_INIT=0.
Initialize the volume explicitly, then restart the container:
  docker compose run --rm lighthouse fnl init --dir $dir --name $name \\
    --public-host <public-host> --claim-port $claim_port \\
    --transfer-start $transfer_start --transfer-end $transfer_end \\
    --udp-port-start $udp_start --udp-port-end $udp_end \\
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
		--transfer-start "$transfer_start" --transfer-end "$transfer_end" \
		--udp-port-start "$udp_start" --udp-port-end "$udp_end" --yes --no-service
fi

# Initialization never mints a claim URL. Tell the operator how to request one
# without requiring shell access to the image.
cat <<'EOF'
No claim URL generated. To invite a provider, run:
  docker compose exec lighthouse fnl claim code
(or, without Compose: docker exec <container> fnl claim code)
EOF

exec fnl serve --dir "$dir"
