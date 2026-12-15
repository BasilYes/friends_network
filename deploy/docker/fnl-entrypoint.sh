#!/bin/sh
# Container entrypoint: render config.json from the environment when it is
# missing, then exec `fnl serve`, which creates state.json on first run. Any
# explicit arguments are handed to exec unchanged.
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

json_escape() {
	printf '%s' "$1" | sed 's/\\/\\\\/g; s/"/\\"/g'
}

if [ ! -f "$dir/config.json" ]; then
	if [ "$auto_init" = "0" ]; then
		cat >&2 <<EOF
fnl: $dir/config.json is missing and FNL_AUTO_INIT=0.
Provide config.json in the state volume, for example:
  {"public_host": "<public-host>"}
Write it to $dir/config.json (mode 0600) with at least public_host, then
restart the container. There is no init command; the first \`fnl serve\` creates
state.json from the config.
EOF
		exit 1
	fi
	if [ -z "$public_host" ]; then
		cat >&2 <<'EOF'
fnl: the state volume has no config.json and FNL_PUBLIC_HOST is not set.
Set FNL_PUBLIC_HOST to the hostname or IP providers and devices use to reach
this lighthouse, or provide config.json, then start the container again.
EOF
		exit 1
	fi
	mkdir -p "$dir"
	name_json=$(json_escape "$name")
	host_json=$(json_escape "$public_host")
	tmp="$dir/.config.json.tmp.$$"
	cat > "$tmp" <<EOF
{
  "name": "$name_json",
  "public_host": "$host_json",
  "claim_addr": "0.0.0.0:$claim_port",
  "admin_addr": "127.0.0.1:9444",
  "claim_port": $claim_port,
  "transfer_port_start": $transfer_start,
  "transfer_port_end": $transfer_end,
  "udp_port_start": $udp_start,
  "udp_port_end": $udp_end
}
EOF
	chmod 0600 "$tmp"
	mv "$tmp" "$dir/config.json"
fi

# State initialization never mints a claim URL. Tell the operator how to request
# one without requiring shell access to the image.
cat <<'EOF'
No claim URL generated. To invite a provider, run:
  docker compose exec lighthouse fnl claim code
(or, without Compose: docker exec <container> fnl claim code)
EOF

exec fnl serve --dir "$dir"
