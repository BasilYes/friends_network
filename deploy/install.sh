#!/bin/sh
# Install friendsnet binaries and systemd units. Run as root.
set -eu
PREFIX=${PREFIX:-/usr/local}
UNITDIR=${UNITDIR:-/etc/systemd/system}
SRC=${SRC:-dist}

install -d "$PREFIX/bin" "$UNITDIR"
for b in fnd fn fnl; do
  if [ ! -f "$SRC/$b" ]; then
    echo "missing $SRC/$b; run make dist or make build first" >&2
    exit 1
  fi
  install -m 0755 "$SRC/$b" "$PREFIX/bin/$b"
done

install -m 0644 deploy/systemd/friendsnet-provider.service "$UNITDIR/"
install -m 0644 deploy/systemd/friendsnet-agent.service "$UNITDIR/"
install -m 0644 deploy/systemd/friendsnet-nebula@.service "$UNITDIR/"
install -m 0644 deploy/systemd/friendsnet-lighthouse@.service "$UNITDIR/"
install -m 0644 deploy/systemd/friendsnet-lighthouse-nebula@.service "$UNITDIR/"

if ! id friendsnet >/dev/null 2>&1; then
  useradd --system --home /var/lib/friendsnet --shell /usr/sbin/nologin friendsnet
fi
install -d -m 0700 -o friendsnet -g friendsnet /var/lib/friendsnet/provider
install -d -m 0700 /var/lib/friendsnet/agent
install -d -m 0700 /var/lib/friendsnet/lighthouse

systemctl daemon-reload || true
echo "installed fnd, fn, fnl; initialize with fnd init / fnl init before enabling services"
