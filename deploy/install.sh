#!/bin/sh
# Install friendsnet binaries.
#
# Run as root when installing into the default system paths. By default this
# installs the binaries and the device agent system units only. The provider and
# lighthouse are unprivileged user services created by `fnd init` / `fnl init`.
# Set SYSTEM_WIDE=1 to opt into the legacy root-owned provider/lighthouse
# deployment.
set -eu
PREFIX=${PREFIX:-/usr/local}
UNITDIR=${UNITDIR:-/etc/systemd/system}
SRC=${SRC:-dist}
SYSTEM_WIDE=${SYSTEM_WIDE:-0}

install -d "$PREFIX/bin" "$UNITDIR"
for b in fnd fn fnl; do
  if [ ! -f "$SRC/$b" ]; then
    echo "missing $SRC/$b; run make dist or make build first" >&2
    exit 1
  fi
  install -m 0755 "$SRC/$b" "$PREFIX/bin/$b"
done

# The agent is the only component that needs root, TUN devices, and network
# capabilities, so its system units remain part of the default install.
install -m 0644 deploy/systemd/friendsnet-agent.service "$UNITDIR/"
install -m 0644 deploy/systemd/friendsnet-nebula@.service "$UNITDIR/"

if [ "$SYSTEM_WIDE" = "1" ]; then
  install -m 0644 deploy/systemd/system-wide/friendsnet-provider.service "$UNITDIR/"
  install -m 0644 deploy/systemd/system-wide/friendsnet-lighthouse@.service "$UNITDIR/"
  install -m 0644 deploy/systemd/system-wide/friendsnet-lighthouse-nebula@.service "$UNITDIR/"

  if ! id friendsnet >/dev/null 2>&1; then
    useradd --system --home /var/lib/friendsnet --shell /usr/sbin/nologin friendsnet
  fi
  install -d -m 0700 -o friendsnet -g friendsnet /var/lib/friendsnet/provider
  install -d -m 0700 /var/lib/friendsnet/agent
  install -d -m 0700 /var/lib/friendsnet/lighthouse
fi

systemctl daemon-reload 2>/dev/null || true
if [ "$SYSTEM_WIDE" = "1" ]; then
  echo "installed fnd, fn, fnl and the system-wide provider/lighthouse units; initialize each component before enabling it"
else
  echo "installed fnd, fn, fnl and the agent units; run fnd init / fnl init to create user services"
fi
