#!/usr/bin/env bash
# Installer regression test. Exercises install.sh as it appears in an extracted
# release bundle with temporary HOME/PREFIX/XDG trees and stubbed
# systemctl/loginctl/sudo/id, so nothing touches the host systemd configuration.
set -euo pipefail

REPO=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
ROOT=$(mktemp -d "${TMPDIR:-/tmp}/friendsnet-installer.XXXXXX")
trap 'rm -rf "$ROOT"' EXIT

fail() { echo "test-installer: $*" >&2; exit 1; }

assert_contains() {
	grep -q -- "$2" "$1" || fail "$3 (missing '$2' in $1)"
}

assert_not_contains() {
	if grep -q -- "$2" "$1"; then
		fail "$3 (unexpected '$2' in $1)"
	fi
}

assert_file() {
	[ -f "$1" ] || fail "missing expected file $1"
}

assert_no_file() {
	[ ! -e "$1" ] || fail "unexpected file $1"
}

BUNDLE="$ROOT/bundle"
STUB_BIN="$ROOT/stub-bin"
TOOLS="$ROOT/tools"
LOG="$ROOT/calls.log"
mkdir -p "$BUNDLE/systemd" "$STUB_BIN" "$TOOLS"

cp "$REPO/deploy/install.sh" "$BUNDLE/install.sh"
chmod +x "$BUNDLE/install.sh"
cp "$REPO"/deploy/systemd/*.service.in "$BUNDLE/systemd/"
for b in fnd fn fnl; do
	printf '#!/bin/sh\nexit 1\n' >"$BUNDLE/$b"
	chmod +x "$BUNDLE/$b"
done
printf '#!/bin/sh\nexit 0\n' >"$ROOT/nebula-bin"
chmod +x "$ROOT/nebula-bin"

for tool in sed awk install mkdir cp mv chmod dirname basename tr cat; do
	ln -s "$(command -v "$tool")" "$TOOLS/$tool"
done

cat >"$STUB_BIN/id" <<'EOF'
#!/bin/sh
case "${1:-}" in
  -un) printf '%s\n' "${FAKE_USER:-testuser}" ;;
  *) printf '%s\n' "${FAKE_UID:-1000}" ;;
esac
EOF

cat >"$STUB_BIN/systemctl" <<'EOF'
#!/bin/sh
printf 'systemctl %s\n' "$*" >> "$STUB_LOG"
exit 0
EOF

cat >"$STUB_BIN/loginctl" <<'EOF'
#!/bin/sh
printf 'loginctl %s\n' "$*" >> "$STUB_LOG"
exit 0
EOF

cat >"$STUB_BIN/sudo" <<'EOF'
#!/bin/sh
printf 'sudo %s\n' "$*" >> "$STUB_LOG"
if [ "${1:-}" = "--" ]; then shift; fi
FAKE_UID=0
export FAKE_UID
exec "$@"
EOF

chmod +x "$STUB_BIN"/*

# run_install HOME UID PATH_VALUE LOG_FILE COMMAND... runs the installer with a
# clean component environment. Callers redirect stdout/stderr as needed.
run_install() {
	home=$1
	uid=$2
	path_value=$3
	log=$4
	shift 4
	env -u PREFIX -u FND_DIR -u FNL_DIR -u NEBULA_BIN \
		PATH="$path_value" HOME="$home" XDG_CONFIG_HOME="$home/.config" \
		XDG_DATA_HOME="$home/.local/share" USER=testuser FAKE_UID="$uid" \
		STUB_LOG="$log" "$@"
}

# No arguments off a terminal must fail without installing anything.
H="$ROOT/home-noargs"
mkdir -p "$H"
: >"$LOG"
if run_install "$H" 1000 "$STUB_BIN:$PATH" "$LOG" "$BUNDLE/install.sh" \
	</dev/null >"$ROOT/noargs.out" 2>"$ROOT/noargs.err"; then
	fail "no-argument non-TTY invocation succeeded"
fi
assert_contains "$ROOT/noargs.err" "no components selected" "non-TTY no-args error"
assert_no_file "$H/.local/bin/fnd"

# Unprivileged fnd+fnl install writes user units, enables but does not start them.
H="$ROOT/home-user"
mkdir -p "$H"
: >"$LOG"
run_install "$H" 1000 "$STUB_BIN:$PATH" "$LOG" \
	"$BUNDLE/install.sh" fnd fnl --lighthouse-name lh1 \
	--nebula-bin "$ROOT/missing-nebula" \
	>"$ROOT/user.out" 2>"$ROOT/user.err"
assert_contains "$ROOT/user.err" "nebula executable not found" "missing Nebula warning for fnl"
assert_file "$H/.local/bin/fnd"
assert_file "$H/.local/bin/fnl"
PROVIDER_UNIT="$H/.config/systemd/user/friendsnet-provider.service"
LIGHTHOUSE_UNIT="$H/.config/systemd/user/friendsnet-lighthouse-lh1.service"
assert_file "$PROVIDER_UNIT"
assert_file "$LIGHTHOUSE_UNIT"
assert_contains "$PROVIDER_UNIT" "ExecStart=$H/.local/bin/fnd serve --dir $H/.local/share/friendsnet/provider" "provider unit absolute paths"
assert_contains "$LIGHTHOUSE_UNIT" "ExecStart=$H/.local/bin/fnl serve --dir $H/.local/share/friendsnet/lighthouse --nebula-mode child" "lighthouse unit paths and child mode"
for unit in "$PROVIDER_UNIT" "$LIGHTHOUSE_UNIT"; do
	if grep -Eq 'StateDirectory=|ProtectHome=|/var/lib/friendsnet' "$unit"; then
		fail "user unit has root-only or system-state directives: $unit"
	fi
done
assert_contains "$LOG" "systemctl --user daemon-reload" "user manager reload"
assert_contains "$LOG" "systemctl --user enable friendsnet-provider.service" "provider enable"
assert_contains "$LOG" "systemctl --user enable friendsnet-lighthouse-lh1.service" "lighthouse enable"
assert_contains "$LOG" "loginctl enable-linger testuser" "linger"
if grep -q 'systemctl .*start' "$LOG"; then
	fail "installer started a unit"
fi
assert_contains "$ROOT/user.out" "systemctl --user start friendsnet-provider.service" "provider start guidance"
assert_contains "$ROOT/user.out" "systemctl --user start friendsnet-lighthouse-lh1.service" "lighthouse start guidance"

# A unit serving another directory is refused and left untouched.
H="$ROOT/home-collision"
mkdir -p "$H/.config/systemd/user"
COLLISION_UNIT="$H/.config/systemd/user/friendsnet-provider.service"
cat >"$COLLISION_UNIT" <<'EOF'
[Service]
ExecStart=/old/fnd serve --dir /different/provider
EOF
: >"$LOG"
if run_install "$H" 1000 "$STUB_BIN:$PATH" "$LOG" \
	"$BUNDLE/install.sh" fnd --provider-dir "$H/provider" \
	>"$ROOT/collision.out" 2>"$ROOT/collision.err"; then
	fail "installer overwrote a unit serving another directory"
fi
assert_contains "$ROOT/collision.err" "/different/provider" "collision refusal names existing directory"
assert_contains "$COLLISION_UNIT" "/different/provider" "collision unit preserved"
assert_no_file "$H/.local/bin/fnd"

# Root invocation rejects user-service components before installing anything.
H="$ROOT/home-root-reject"
mkdir -p "$H"
: >"$LOG"
if run_install "$H" 0 "$STUB_BIN:$PATH" "$LOG" \
	"$BUNDLE/install.sh" fnd fnl \
	>"$ROOT/rootreject.out" 2>"$ROOT/rootreject.err"; then
	fail "root invocation accepted fnd/fnl"
fi
assert_contains "$ROOT/rootreject.err" "running as root" "root rejection error"
assert_no_file "$H/.local/bin/fnd"
assert_no_file "$H/.local/bin/fnl"

# Root fn install renders both system units with the detected Nebula path.
H="$ROOT/home-root-fn"
mkdir -p "$H"
: >"$LOG"
run_install "$H" 0 "$STUB_BIN:$PATH" "$LOG" \
	UNITDIR="$H/system-units" \
	"$BUNDLE/install.sh" fn --prefix "$H/prefix" --nebula-bin "$ROOT/nebula-bin" \
	>"$ROOT/rootfn.out" 2>"$ROOT/rootfn.err"
assert_file "$H/prefix/bin/fn"
AGENT_UNIT="$H/system-units/friendsnet-agent.service"
NEBULA_UNIT="$H/system-units/friendsnet-nebula@.service"
assert_file "$AGENT_UNIT"
assert_file "$NEBULA_UNIT"
assert_contains "$AGENT_UNIT" "ExecStart=$H/prefix/bin/fn daemon --dir /var/lib/friendsnet/agent --interval 60" "agent unit"
assert_contains "$NEBULA_UNIT" "ExecStart=$ROOT/nebula-bin -config /var/lib/friendsnet/agent/memberships/%i/config.yml" "nebula unit detected path"
assert_not_contains "$NEBULA_UNIT" "ReadWritePaths=" "nebula unit has no path-restricted ReadWritePaths"
assert_contains "$NEBULA_UNIT" "ProtectSystem=full" "nebula unit ProtectSystem"
assert_contains "$NEBULA_UNIT" "ProtectHome=true" "nebula unit ProtectHome"
assert_contains "$NEBULA_UNIT" "PrivateTmp=true" "nebula unit PrivateTmp"
assert_contains "$NEBULA_UNIT" "CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_BIND_SERVICE CAP_NET_RAW" "nebula unit capability bounding"
assert_contains "$NEBULA_UNIT" "AmbientCapabilities=CAP_NET_ADMIN CAP_NET_BIND_SERVICE" "nebula unit ambient capabilities"
assert_contains "$NEBULA_UNIT" "NoNewPrivileges=true" "nebula unit NoNewPrivileges"
assert_contains "$NEBULA_UNIT" "RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK" "nebula unit address families"
assert_contains "$NEBULA_UNIT" "DeviceAllow=/dev/net/tun rw" "nebula unit TUN access"
assert_contains "$LOG" "systemctl daemon-reload" "system manager reload"
assert_contains "$LOG" "systemctl enable --now friendsnet-agent.service" "agent enable and start"
if grep -Eq 'systemctl (--user )?start' "$LOG"; then
	fail "root installer used an explicit start command"
fi
assert_contains "$ROOT/rootfn.out" "friendsnet-agent.service is enabled and running" "root success wording"
assert_contains "$ROOT/rootfn.out" "sudo fn join <invite-url>" "root join guidance"

# Missing Nebula warns, still installs, and uses the configured path.
H="$ROOT/home-root-fn-missing"
mkdir -p "$H"
: >"$LOG"
run_install "$H" 0 "$STUB_BIN:$TOOLS" "$LOG" \
	UNITDIR="$H/system-units" \
	"$BUNDLE/install.sh" fn --prefix "$H/prefix" \
	--nebula-bin "$ROOT/missing-nebula" \
	>"$ROOT/rootmissing.out" 2>"$ROOT/rootmissing.err"
assert_contains "$ROOT/rootmissing.err" "nebula executable not found" "missing Nebula warning for fn"
assert_file "$H/system-units/friendsnet-agent.service"
assert_contains "$H/system-units/friendsnet-nebula@.service" "ExecStart=$ROOT/missing-nebula " "configured missing Nebula path"

# Without systemctl the installer warns and does not claim the agent is running.
H="$ROOT/home-root-fn-no-systemctl"
mkdir -p "$H" "$ROOT/no-systemctl-bin"
ln -s "$STUB_BIN/id" "$ROOT/no-systemctl-bin/id"
: >"$LOG"
run_install "$H" 0 "$ROOT/no-systemctl-bin:$TOOLS" "$LOG" \
	UNITDIR="$H/system-units" \
	"$BUNDLE/install.sh" fn --prefix "$H/prefix" \
	--nebula-bin "$ROOT/nebula-bin" \
	>"$ROOT/rootnosystemctl.out" 2>"$ROOT/rootnosystemctl.err"
assert_contains "$ROOT/rootnosystemctl.err" "systemctl not found" "missing systemctl warning for fn"
assert_contains "$ROOT/rootnosystemctl.out" "friendsnet-agent.service is installed but not enabled or started" "root failure wording without systemctl"
if grep -q "friendsnet-agent.service is enabled and running" "$ROOT/rootnosystemctl.out"; then
	fail "root installer claimed the agent is running without systemctl"
fi
assert_contains "$ROOT/rootnosystemctl.out" "sudo fn join <invite-url>" "root join guidance without systemctl"

# Failing systemctl also avoids claiming the agent is enabled and running.
H="$ROOT/home-root-fn-systemctl-fail"
mkdir -p "$H" "$ROOT/failing-systemctl-bin"
cat >"$ROOT/failing-systemctl-bin/systemctl" <<'EOF'
#!/bin/sh
exit 1
EOF
chmod +x "$ROOT/failing-systemctl-bin/systemctl"
: >"$LOG"
run_install "$H" 0 "$ROOT/failing-systemctl-bin:$STUB_BIN:$TOOLS" "$LOG" \
	UNITDIR="$H/system-units" \
	"$BUNDLE/install.sh" fn --prefix "$H/prefix" \
	--nebula-bin "$ROOT/nebula-bin" \
	>"$ROOT/rootfail.out" 2>"$ROOT/rootfail.err"
assert_contains "$ROOT/rootfail.err" "systemd unavailable while reloading units" "systemctl failure warning"
assert_contains "$ROOT/rootfail.out" "friendsnet-agent.service is installed but not enabled or started" "root failure wording on systemctl failure"
if grep -q "friendsnet-agent.service is enabled and running" "$ROOT/rootfail.out"; then
	fail "root installer claimed the agent is running after systemctl failure"
fi
assert_contains "$ROOT/rootfail.out" "sudo fn join <invite-url>" "root join guidance on systemctl failure"

# When the host has no Nebula at all, detection falls back to /usr/bin/nebula.
if [ ! -x /usr/bin/nebula ]; then
	H="$ROOT/home-root-fn-fallback"
	mkdir -p "$H"
	: >"$LOG"
	run_install "$H" 0 "$STUB_BIN:$TOOLS" "$LOG" \
		UNITDIR="$H/system-units" \
		"$BUNDLE/install.sh" fn --prefix "$H/prefix" \
		>"$ROOT/rootfallback.out" 2>"$ROOT/rootfallback.err"
	assert_contains "$ROOT/rootfallback.err" "nebula executable not found" "fallback missing Nebula warning"
	assert_contains "$H/system-units/friendsnet-nebula@.service" "ExecStart=/usr/bin/nebula " "fallback Nebula path"
fi

# Selecting fn with fnd as a user re-invokes only the fn phase through sudo,
# forwarding the prefix, and installs fnd as the invoking user.
H="$ROOT/home-sudo"
mkdir -p "$H"
: >"$LOG"
run_install "$H" 1000 "$STUB_BIN:$PATH" "$LOG" \
	UNITDIR="$H/system-units" \
	"$BUNDLE/install.sh" fnd fn --prefix "$H/customprefix" \
	--provider-dir "$H/provider" --nebula-bin "$ROOT/nebula-bin" \
	>"$ROOT/sudo.out" 2>"$ROOT/sudo.err"
assert_file "$H/customprefix/bin/fnd"
assert_file "$H/customprefix/bin/fn"
assert_file "$H/.config/systemd/user/friendsnet-provider.service"
assert_file "$H/system-units/friendsnet-agent.service"
SUDO_LINE=$(grep '^sudo ' "$LOG")
printf '%s\n' "$SUDO_LINE" | grep -q -- "--root-fn-phase" || fail "sudo handoff missing root phase flag"
printf '%s\n' "$SUDO_LINE" | grep -q -- "--prefix $H/customprefix" || fail "sudo handoff dropped --prefix"
if printf '%s\n' "$SUDO_LINE" | grep -q -- "fnd"; then
	fail "sudo handoff forwarded fnd: $SUDO_LINE"
fi

# Sitting on a terminal with no arguments prompts for components and installs
# only the selection.
H="$ROOT/home-interactive"
mkdir -p "$H"
: >"$LOG"
env -u PREFIX -u FND_DIR -u FNL_DIR -u NEBULA_BIN \
	PATH="$STUB_BIN:$PATH" HOME="$H" XDG_CONFIG_HOME="$H/.config" \
	XDG_DATA_HOME="$H/.local/share" USER=testuser FAKE_UID=1000 \
	STUB_LOG="$LOG" python3 - "$BUNDLE/install.sh" <<'PY'
import os, pty, subprocess, sys

master, slave = pty.openpty()
proc = subprocess.Popen([sys.argv[1]], stdin=slave, stdout=subprocess.DEVNULL,
                        stderr=subprocess.DEVNULL, env=os.environ.copy())
os.close(slave)
os.write(master, b"2\n")
rc = proc.wait(timeout=30)
os.close(master)
sys.exit(rc)
PY
assert_file "$H/.local/bin/fnd"
assert_no_file "$H/.local/bin/fnl"
assert_file "$H/.config/systemd/user/friendsnet-provider.service"

# The retired system-wide path is absent from the installer and bundle.
if grep -qi 'SYSTEM_WIDE' "$REPO/deploy/install.sh"; then
	fail "installer still contains a SYSTEM_WIDE switch"
fi
if [ -d "$REPO/deploy/systemd/system-wide" ]; then
	fail "system-wide unit directory still exists"
fi

echo "test-installer: OK"
