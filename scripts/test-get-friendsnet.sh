#!/usr/bin/env bash
# Regression test for root get-friendsnet.sh. Exercises both download shapes,
# architecture handling, checksum and download failures, the non-terminal and
# interactive selection paths, and absence of installer/systemd/Docker/sudo
# side effects using temporary directories and stubbed commands.
set -euo pipefail

REPO=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
ROOT=$(mktemp -d "${TMPDIR:-/tmp}/friendsnet-bootstrap-test.XXXXXX")
trap 'rm -rf "$ROOT"' EXIT
PYTHON3=$(command -v python3 || true)
[ -n "$PYTHON3" ] || { echo "test-get-friendsnet: python3 is required" >&2; exit 1; }

fail() { echo "test-get-friendsnet: $*" >&2; exit 1; }

assert_contains() {
	grep -Fq -- "$2" "$1" || fail "$3 (missing '$2' in $1)"
}

assert_not_contains() {
	if grep -Fq -- "$2" "$1"; then
		fail "$3 (unexpected '$2' in $1)"
	fi
}

assert_file() {
	[ -f "$1" ] || fail "missing expected file $1"
}

assert_no_file() {
	[ ! -e "$1" ] || fail "unexpected file $1"
}

assert_empty_dir() {
	[ -z "$(ls -A "$1")" ] || fail "destination directory not empty: $(ls -A "$1" | tr '\n' ' ')"
}

assert_no_stage_leftovers() {
	if find "$1" -maxdepth 1 -name '.friendsnet-stage.*' | grep -q .; then
		fail "temporary staging directory left in $1"
	fi
}

# Build release fixture files matching the release asset and raw-source names.
FIXTURE_ROOT="$ROOT/fixtures"
FIXTURE_FILES="$FIXTURE_ROOT/files"
STUB_BIN="$ROOT/stub-bin"
SIDE_BIN="$ROOT/side-bin"
TOOLS="$ROOT/tools"
NET_LOG="$ROOT/net.log"
SIDE_LOG="$ROOT/side.log"
mkdir -p "$FIXTURE_FILES" "$STUB_BIN" "$SIDE_BIN" "$TOOLS" "$ROOT/build-bundle"

for arch in amd64 arm64; do
	bundle="$ROOT/build-bundle/friendsnet-linux-$arch"
	mkdir -p "$bundle/systemd"
	for b in fnd fn fnl; do
		printf '#!/bin/sh\necho "%s %s fixture"\n' "$b" "$arch" >"$bundle/$b"
		chmod 0755 "$bundle/$b"
	done
	cat >"$bundle/install.sh" <<'EOF'
#!/bin/sh
printf 'install.sh %s\n' "$*" >>"${SIDE_LOG:-/dev/null}"
exit 1
EOF
	chmod 0755 "$bundle/install.sh"
	printf '[Unit]\nDescription=friendsnet provider fixture %s\n' "$arch" >"$bundle/systemd/friendsnet-provider.service.in"
	printf '[Unit]\nDescription=friendsnet lighthouse fixture %s\n' "$arch" >"$bundle/systemd/friendsnet-lighthouse@.service.in"
	tar -czf "$FIXTURE_FILES/friendsnet-linux-$arch.tar.gz" -C "$ROOT/build-bundle" "friendsnet-linux-$arch"
	printf 'FAKE LIGHTHOUSE IMAGE ARCHIVE %s\n' "$arch" >"$FIXTURE_FILES/friendsnet-lighthouse-linux-$arch.tar"
done

cat >"$FIXTURE_FILES/lighthouse.yml" <<'EOF'
# fixture compose from tagged source
services:
  lighthouse:
    image: ${FNL_IMAGE:-friendsnet/fnl:latest}
EOF
cat >"$FIXTURE_FILES/lighthouse.env.example" <<'EOF'
# fixture env example from tagged source
FNL_IMAGE=friendsnet/fnl:latest
FNL_PUBLIC_HOST=lh1.example.net
EOF
(
	cd "$FIXTURE_FILES"
	sha256sum \
		friendsnet-linux-amd64.tar.gz \
		friendsnet-linux-arm64.tar.gz \
		friendsnet-lighthouse-linux-amd64.tar \
		friendsnet-lighthouse-linux-arm64.tar \
		>SHA256SUMS
)
cat >"$FIXTURE_ROOT/latest.json" <<'EOF'
{
  "tag_name": "v9.9.9",
  "name": "fixture release"
}
EOF
cat >"$FIXTURE_ROOT/api-error.json" <<'EOF'
{"message":"API rate limit exceeded for 127.0.0.1"}
EOF

# Bad-checksum fixture trees.
mkdir -p "$ROOT/fixtures-bad-systemd" "$ROOT/fixtures-bad-lighthouse"
cp -R "$FIXTURE_FILES" "$ROOT/fixtures-bad-systemd/files"
cp -R "$FIXTURE_FILES" "$ROOT/fixtures-bad-lighthouse/files"
cp "$FIXTURE_ROOT/latest.json" "$ROOT/fixtures-bad-systemd/latest.json"
cp "$FIXTURE_ROOT/latest.json" "$ROOT/fixtures-bad-lighthouse/latest.json"
awk '
	BEGIN { OFS = " " }
	$2 == "friendsnet-linux-amd64.tar.gz" { $1 = "0000000000000000000000000000000000000000000000000000000000000000" }
	{ print }
' "$FIXTURE_FILES/SHA256SUMS" >"$ROOT/fixtures-bad-systemd/files/SHA256SUMS"
awk '
	BEGIN { OFS = " " }
	$2 == "friendsnet-lighthouse-linux-amd64.tar" { $1 = "0000000000000000000000000000000000000000000000000000000000000000" }
	{ print }
' "$FIXTURE_FILES/SHA256SUMS" >"$ROOT/fixtures-bad-lighthouse/files/SHA256SUMS"

for tool in sh mkdir rm mktemp cat awk sed tr sha256sum tar gzip cp mv dirname basename chmod; do
	p=$(command -v "$tool" || true)
	if [ -n "$p" ]; then
		ln -s "$p" "$TOOLS/$tool"
	fi
done

cat >"$STUB_BIN/uname" <<'EOF'
#!/bin/sh
printf '%s\n' "${FAKE_UNAME:-x86_64}"
EOF

cat >"$STUB_BIN/curl" <<'EOF'
#!/bin/sh
out=
url=
while [ $# -gt 0 ]; do
	case "$1" in
	-o)
		out=$2
		shift 2
		;;
	-*)
		shift
		;;
	*)
		url=$1
		shift
		;;
	esac
done
if [ -n "${NET_LOG:-}" ]; then
	printf 'curl %s -> %s\n' "$url" "${out:-}" >>"$NET_LOG"
fi
case "$url" in
https://api.github.com/repos/basilyes/friends_network/releases/latest)
	if [ "${STUB_API_ERROR:-0}" = 1 ]; then
		cp "$FIXTURE_DIR/api-error.json" "$out"
		exit 0
	fi
	if [ "${STUB_FAIL_API:-0}" = 1 ]; then
		exit 22
	fi
	src="$FIXTURE_DIR/latest.json"
	;;
*)
	src="$FIXTURE_DIR/files/$(basename "$url")"
	;;
esac
if [ -n "${STUB_FAIL_URL:-}" ] && [ "$url" = "$STUB_FAIL_URL" ]; then
	exit 22
fi
if [ ! -f "$src" ]; then
	echo "stub curl: no fixture for $url ($src)" >&2
	exit 22
fi
[ -n "$out" ] || { echo "stub curl: missing -o" >&2; exit 2; }
cp "$src" "$out"
EOF

cat >"$STUB_BIN/wget" <<'EOF'
#!/bin/sh
out=
url=
while [ $# -gt 0 ]; do
	case "$1" in
	-qO|-O)
		out=$2
		shift 2
		;;
	-qO*)
		out=${1#-qO}
		shift
		;;
	-*)
		shift
		;;
	*)
		url=$1
		shift
		;;
	esac
done
if [ -n "${NET_LOG:-}" ]; then
	printf 'wget %s -> %s\n' "$url" "${out:-}" >>"$NET_LOG"
fi
case "$url" in
https://api.github.com/repos/basilyes/friends_network/releases/latest)
	if [ "${STUB_API_ERROR:-0}" = 1 ]; then
		cp "$FIXTURE_DIR/api-error.json" "$out"
		exit 0
	fi
	if [ "${STUB_FAIL_API:-0}" = 1 ]; then
		exit 22
	fi
	src="$FIXTURE_DIR/latest.json"
	;;
*)
	src="$FIXTURE_DIR/files/$(basename "$url")"
	;;
esac
if [ -n "${STUB_FAIL_URL:-}" ] && [ "$url" = "$STUB_FAIL_URL" ]; then
	exit 22
fi
if [ ! -f "$src" ]; then
	echo "stub wget: no fixture for $url ($src)" >&2
	exit 22
fi
[ -n "$out" ] || { echo "stub wget: missing -O" >&2; exit 2; }
cp "$src" "$out"
EOF

for tool in systemctl loginctl docker sudo; do
	cat >"$SIDE_BIN/$tool" <<EOF
#!/bin/sh
printf '$tool %s\n' "\$*" >>"\${SIDE_LOG:-/dev/null}"
exit 1
EOF
	chmod 0755 "$SIDE_BIN/$tool"
done
chmod 0755 "$STUB_BIN/uname" "$STUB_BIN/curl" "$STUB_BIN/wget"

DEFAULT_PATH="$STUB_BIN:$SIDE_BIN:$TOOLS"

# run_bootstrap CWD FIXTURE NETLOG PATH UNAME [ARGS...]
# Uses current shell variables STUB_API_ERROR, STUB_FAIL_API, STUB_FAIL_URL
# when set, without leaking them into other invocations.
run_bootstrap() {
	local cwd=$1 fixture=$2 netlog=$3 path_value=$4 fake_uname=$5
	shift 5
	local env_args=(
		"PATH=$path_value"
		"FAKE_UNAME=$fake_uname"
		"FIXTURE_DIR=$fixture"
		"NET_LOG=$netlog"
		"SIDE_LOG=$SIDE_LOG"
	)
	if [ -n "${STUB_API_ERROR:-}" ]; then env_args+=("STUB_API_ERROR=$STUB_API_ERROR"); fi
	if [ -n "${STUB_FAIL_API:-}" ]; then env_args+=("STUB_FAIL_API=$STUB_FAIL_API"); fi
	if [ -n "${STUB_FAIL_URL:-}" ]; then env_args+=("STUB_FAIL_URL=$STUB_FAIL_URL"); fi
	(
		cd "$cwd"
		env "${env_args[@]}" "$REPO/get-friendsnet.sh" "$@"
	)
}

# run_interactive CWD FIXTURE NETLOG PATH UNAME INPUT OUT ERR
run_interactive() {
	local cwd=$1 fixture=$2 netlog=$3 path_value=$4 fake_uname=$5 input=$6 out=$7 err=$8
	(
		cd "$cwd"
		env PATH="$path_value" FAKE_UNAME="$fake_uname" FIXTURE_DIR="$fixture" \
			NET_LOG="$netlog" SIDE_LOG="$SIDE_LOG" \
			"$PYTHON3" - "$REPO/get-friendsnet.sh" "$input" "$out" "$err" <<'PY'
import os, pty, subprocess, sys

script, input_text, out_path, err_path = sys.argv[1:5]
master, slave = pty.openpty()
with open(out_path, "wb") as out, open(err_path, "wb") as err:
    proc = subprocess.Popen(
        [script],
        stdin=slave,
        stdout=out,
        stderr=err,
        env=os.environ.copy(),
    )
    os.close(slave)
    os.write(master, input_text.encode())
    rc = proc.wait(timeout=30)
    try:
        os.close(master)
    except OSError:
        pass
sys.exit(rc)
PY
	)
}

assert_no_side_effects() {
	if [ -s "$SIDE_LOG" ]; then
		fail "bootstrap invoked a side-effect command: $(cat "$SIDE_LOG")"
	fi
}

# The script is executable and passes shell syntax checking.
[ -x "$REPO/get-friendsnet.sh" ] || fail "get-friendsnet.sh is not executable"
sh -n "$REPO/get-friendsnet.sh"

# --help prints usage without network requests or destination files.
CASE="$ROOT/case-help"
mkdir -p "$CASE"
: >"$NET_LOG"
: >"$SIDE_LOG"
run_bootstrap "$CASE" "$FIXTURE_ROOT" "$NET_LOG" "$DEFAULT_PATH" x86_64 --help \
	>"$ROOT/help.out" 2>"$ROOT/help.err"
assert_contains "$ROOT/help.out" "Usage: get-friendsnet.sh" "help usage"
assert_empty_dir "$CASE"
if [ -s "$NET_LOG" ]; then fail "help performed a network request"; fi
assert_no_side_effects

# No arguments off a terminal must fail and download nothing.
CASE="$ROOT/case-noargs"
mkdir -p "$CASE"
: >"$NET_LOG"
: >"$SIDE_LOG"
if run_bootstrap "$CASE" "$FIXTURE_ROOT" "$NET_LOG" "$DEFAULT_PATH" x86_64 \
	</dev/null >"$ROOT/noargs.out" 2>"$ROOT/noargs.err"; then
	fail "no-argument non-TTY invocation succeeded"
fi
assert_contains "$ROOT/noargs.err" "no installation shape selected" "non-TTY no-args error"
assert_contains "$ROOT/noargs.err" "lighthouse-docker" "non-TTY no-args guidance"
assert_empty_dir "$CASE"
if [ -s "$NET_LOG" ]; then fail "non-TTY no-args invocation downloaded files"; fi
assert_no_side_effects

# Interactive menu on a terminal selects Systemd install and stages flat files.
CASE="$ROOT/case-interactive-systemd"
mkdir -p "$CASE"
: >"$NET_LOG"
: >"$SIDE_LOG"
run_interactive "$CASE" "$FIXTURE_ROOT" "$NET_LOG" "$DEFAULT_PATH" x86_64 \
	$'1\n' "$ROOT/interactive.out" "$ROOT/interactive.err"
for f in fnd fn fnl install.sh; do
	assert_file "$CASE/$f"
	[ -x "$CASE/$f" ] || fail "staged $f is not executable"
done
assert_file "$CASE/systemd/friendsnet-provider.service.in"
assert_file "$CASE/systemd/friendsnet-lighthouse@.service.in"
assert_no_file "$CASE/friendsnet-linux-amd64.tar.gz"
assert_contains "$CASE/fnd" "fnd amd64 fixture" "staged fnd content"
assert_contains "$ROOT/interactive.out" "./install.sh" "systemd install guidance"
assert_contains "$ROOT/interactive.out" "fnd init" "systemd init guidance"
assert_contains "$ROOT/interactive.out" "systemctl --user start" "systemd start guidance"
assert_contains "$NET_LOG" "https://api.github.com/repos/basilyes/friends_network/releases/latest" "latest release lookup"
assert_contains "$NET_LOG" "releases/download/v9.9.9/SHA256SUMS" "SHA256SUMS lookup"
assert_contains "$NET_LOG" "releases/download/v9.9.9/friendsnet-linux-amd64.tar.gz" "amd64 systemd asset lookup"
assert_not_contains "$NET_LOG" "lighthouse.yml" "systemd selection must not fetch compose"
assert_no_stage_leftovers "$CASE"
assert_no_side_effects

# Interactive menu on a terminal selects Lighthouse Docker (choice 2).
CASE="$ROOT/case-interactive-lighthouse"
mkdir -p "$CASE"
: >"$NET_LOG"
: >"$SIDE_LOG"
run_interactive "$CASE" "$FIXTURE_ROOT" "$NET_LOG" "$DEFAULT_PATH" aarch64 \
	$'2\n' "$ROOT/interactive-lighthouse.out" "$ROOT/interactive-lighthouse.err"
assert_file "$CASE/friendsnet-lighthouse-linux-arm64.tar"
assert_file "$CASE/compose.yml"
assert_file "$CASE/lighthouse.env.example"
assert_no_file "$CASE/friendsnet-lighthouse-linux-arm64.tar.gz"
assert_contains "$ROOT/interactive-lighthouse.out" "Select installation shape:" "interactive menu prompt"
assert_contains "$ROOT/interactive-lighthouse.out" "Lighthouse Docker" "interactive menu Docker choice"
assert_contains "$ROOT/interactive-lighthouse.out" "docker load -i friendsnet-lighthouse-linux-arm64.tar" "interactive Docker load guidance"
assert_contains "$ROOT/interactive-lighthouse.out" "docker compose up -d" "interactive Docker compose guidance"
assert_contains "$NET_LOG" "releases/download/v9.9.9/friendsnet-lighthouse-linux-arm64.tar" "interactive arm64 image asset lookup"
assert_contains "$NET_LOG" "raw.githubusercontent.com/basilyes/friends_network/v9.9.9/deploy/compose/lighthouse.yml" "interactive tagged compose lookup"
assert_not_contains "$NET_LOG" "friendsnet-linux-arm64.tar.gz" "interactive Docker selection must not fetch systemd bundle"
assert_no_stage_leftovers "$CASE"
assert_no_side_effects

# Lighthouse Docker layout: arm64 detected from aarch64, compose/env fetched
# from the resolved release tag's repository source.
CASE="$ROOT/case-lighthouse-arm64"
mkdir -p "$CASE"
: >"$NET_LOG"
: >"$SIDE_LOG"
run_bootstrap "$CASE" "$FIXTURE_ROOT" "$NET_LOG" "$DEFAULT_PATH" aarch64 \
	lighthouse-docker >"$ROOT/lighthouse.out" 2>"$ROOT/lighthouse.err"
assert_file "$CASE/friendsnet-lighthouse-linux-arm64.tar"
assert_file "$CASE/compose.yml"
assert_file "$CASE/lighthouse.env.example"
assert_no_file "$CASE/friendsnet-lighthouse-linux-arm64.tar.gz"
assert_no_file "$CASE/friendsnet-lighthouse-linux-amd64.tar"
assert_contains "$CASE/friendsnet-lighthouse-linux-arm64.tar" "FAKE LIGHTHOUSE IMAGE ARCHIVE arm64" "raw image archive content"
assert_contains "$CASE/compose.yml" "# fixture compose from tagged source" "compose source content"
assert_contains "$CASE/lighthouse.env.example" "FNL_PUBLIC_HOST=lh1.example.net" "env example content"
assert_contains "$ROOT/lighthouse.out" "docker load -i friendsnet-lighthouse-linux-arm64.tar" "load guidance"
assert_contains "$ROOT/lighthouse.out" "cp lighthouse.env.example .env" "env copy guidance"
assert_contains "$ROOT/lighthouse.out" "FNL_PUBLIC_HOST" "public host guidance"
assert_contains "$ROOT/lighthouse.out" "docker compose up -d" "compose up guidance"
assert_contains "$ROOT/lighthouse.out" "docker compose exec lighthouse fnl claim code" "claim code guidance"
assert_contains "$ROOT/lighthouse.out" "docker compose exec lighthouse fnl health" "health guidance"
assert_contains "$NET_LOG" "releases/download/v9.9.9/friendsnet-lighthouse-linux-arm64.tar" "arm64 image asset lookup"
assert_contains "$NET_LOG" "raw.githubusercontent.com/basilyes/friends_network/v9.9.9/deploy/compose/lighthouse.yml" "tagged compose lookup"
assert_contains "$NET_LOG" "raw.githubusercontent.com/basilyes/friends_network/v9.9.9/deploy/compose/lighthouse.env.example" "tagged env example lookup"
assert_contains "$CASE/compose.yml" "fixture compose from tagged source" "compose staged from source"
assert_no_stage_leftovers "$CASE"
assert_no_side_effects

# Explicit architecture override wins even when host detection would fail;
# --shape is an option-based non-interactive selection and existing unrelated
# files are preserved.
CASE="$ROOT/case-override"
mkdir -p "$CASE"
printf 'keep me\n' >"$CASE/keep.txt"
printf 'old\n' >"$CASE/fnd"
: >"$NET_LOG"
: >"$SIDE_LOG"
run_bootstrap "$CASE" "$FIXTURE_ROOT" "$NET_LOG" "$DEFAULT_PATH" riscv64 \
	--arch amd64 --shape systemd >"$ROOT/override.out" 2>"$ROOT/override.err"
assert_file "$CASE/keep.txt"
assert_contains "$CASE/keep.txt" "keep me" "unrelated file preservation"
assert_file "$CASE/fnd"
assert_contains "$CASE/fnd" "fnd amd64 fixture" "override selected amd64 asset"
assert_no_file "$CASE/friendsnet-linux-arm64.tar.gz"
assert_no_file "$CASE/friendsnet-linux-amd64.tar.gz"
assert_contains "$NET_LOG" "releases/download/v9.9.9/friendsnet-linux-amd64.tar.gz" "override asset lookup"
assert_no_stage_leftovers "$CASE"
assert_no_side_effects

# Explicit --arch=arm64 override selects arm64 while host reports x86_64.
CASE="$ROOT/case-override-equals"
mkdir -p "$CASE"
: >"$NET_LOG"
: >"$SIDE_LOG"
run_bootstrap "$CASE" "$FIXTURE_ROOT" "$NET_LOG" "$DEFAULT_PATH" x86_64 \
	--arch=arm64 --lighthouse-docker >"$ROOT/override-eq.out" 2>"$ROOT/override-eq.err"
assert_file "$CASE/friendsnet-lighthouse-linux-arm64.tar"
assert_no_file "$CASE/friendsnet-lighthouse-linux-amd64.tar"
assert_contains "$NET_LOG" "releases/download/v9.9.9/friendsnet-lighthouse-linux-arm64.tar" "equals-form override lookup"
assert_no_side_effects

# Unsupported host architecture and unsupported explicit architecture fail
# before any download and leave the destination empty.
CASE="$ROOT/case-unsupported-host"
mkdir -p "$CASE"
: >"$NET_LOG"
: >"$SIDE_LOG"
if run_bootstrap "$CASE" "$FIXTURE_ROOT" "$NET_LOG" "$DEFAULT_PATH" riscv64 \
	systemd >"$ROOT/unsupported.out" 2>"$ROOT/unsupported.err"; then
	fail "unsupported host architecture succeeded"
fi
assert_contains "$ROOT/unsupported.err" "unsupported host architecture" "unsupported host error"
assert_empty_dir "$CASE"
if [ -s "$NET_LOG" ]; then fail "unsupported host architecture downloaded files"; fi
assert_no_side_effects

CASE="$ROOT/case-unsupported-arch"
mkdir -p "$CASE"
: >"$NET_LOG"
: >"$SIDE_LOG"
if run_bootstrap "$CASE" "$FIXTURE_ROOT" "$NET_LOG" "$DEFAULT_PATH" x86_64 \
	--arch riscv64 systemd >"$ROOT/unsupported-arch.out" 2>"$ROOT/unsupported-arch.err"; then
	fail "unsupported explicit architecture succeeded"
fi
assert_contains "$ROOT/unsupported-arch.err" "unsupported architecture" "unsupported explicit arch error"
assert_empty_dir "$CASE"
if [ -s "$NET_LOG" ]; then fail "unsupported explicit architecture downloaded files"; fi
assert_no_side_effects

# Checksum mismatch aborts and leaves no unverified destination asset.
CASE="$ROOT/case-bad-systemd-checksum"
mkdir -p "$CASE"
: >"$NET_LOG"
: >"$SIDE_LOG"
if run_bootstrap "$CASE" "$ROOT/fixtures-bad-systemd" "$NET_LOG" "$DEFAULT_PATH" x86_64 \
	systemd >"$ROOT/bad-systemd.out" 2>"$ROOT/bad-systemd.err"; then
	fail "systemd checksum mismatch succeeded"
fi
assert_contains "$ROOT/bad-systemd.err" "checksum mismatch" "systemd checksum error"
assert_contains "$ROOT/bad-systemd.err" "friendsnet-linux-amd64.tar.gz" "systemd checksum names asset"
assert_empty_dir "$CASE"
assert_no_side_effects

CASE="$ROOT/case-bad-lighthouse-checksum"
mkdir -p "$CASE"
: >"$NET_LOG"
: >"$SIDE_LOG"
if run_bootstrap "$CASE" "$ROOT/fixtures-bad-lighthouse" "$NET_LOG" "$DEFAULT_PATH" x86_64 \
	lighthouse-docker >"$ROOT/bad-lighthouse.out" 2>"$ROOT/bad-lighthouse.err"; then
	fail "lighthouse checksum mismatch succeeded"
fi
assert_contains "$ROOT/bad-lighthouse.err" "checksum mismatch" "lighthouse checksum error"
assert_contains "$ROOT/bad-lighthouse.err" "friendsnet-lighthouse-linux-amd64.tar" "lighthouse checksum names asset"
assert_not_contains "$ROOT/bad-lighthouse.out" "Next steps" "no success instructions on checksum failure"
assert_empty_dir "$CASE"
assert_not_contains "$NET_LOG" "lighthouse.yml" "compose not fetched after checksum failure"
assert_no_side_effects

# Download failure of a release asset aborts before staging any file.
CASE="$ROOT/case-asset-download-failure"
mkdir -p "$CASE"
: >"$NET_LOG"
: >"$SIDE_LOG"
STUB_FAIL_URL="https://github.com/basilyes/friends_network/releases/download/v9.9.9/friendsnet-linux-amd64.tar.gz"
if run_bootstrap "$CASE" "$FIXTURE_ROOT" "$NET_LOG" "$DEFAULT_PATH" x86_64 \
	systemd >"$ROOT/asset-fail.out" 2>"$ROOT/asset-fail.err"; then
	fail "release asset download failure succeeded"
fi
unset STUB_FAIL_URL
assert_contains "$ROOT/asset-fail.err" "download failed" "release asset download error"
assert_contains "$ROOT/asset-fail.err" "friendsnet-linux-amd64.tar.gz" "release asset download error names URL"
assert_not_contains "$ROOT/asset-fail.out" "Next steps" "no success instructions on asset download failure"
assert_empty_dir "$CASE"
assert_contains "$NET_LOG" "releases/download/v9.9.9/friendsnet-linux-amd64.tar.gz" "failing release asset requested"
assert_no_side_effects

# Download failure while fetching compose aborts before staging any file.
CASE="$ROOT/case-compose-download-failure"
mkdir -p "$CASE"
: >"$NET_LOG"
: >"$SIDE_LOG"
STUB_FAIL_URL="https://raw.githubusercontent.com/basilyes/friends_network/v9.9.9/deploy/compose/lighthouse.yml"
if run_bootstrap "$CASE" "$FIXTURE_ROOT" "$NET_LOG" "$DEFAULT_PATH" x86_64 \
	lighthouse-docker >"$ROOT/compose-fail.out" 2>"$ROOT/compose-fail.err"; then
	fail "compose download failure succeeded"
fi
unset STUB_FAIL_URL
assert_contains "$ROOT/compose-fail.err" "download failed" "compose download error"
assert_contains "$ROOT/compose-fail.err" "lighthouse.yml" "compose download error names URL"
assert_not_contains "$ROOT/compose-fail.out" "Next steps" "no success instructions on download failure"
assert_empty_dir "$CASE"
assert_no_side_effects

# GitHub release lookup failure reports the API response and downloads nothing.
CASE="$ROOT/case-api-error"
mkdir -p "$CASE"
: >"$NET_LOG"
: >"$SIDE_LOG"
STUB_API_ERROR=1
if run_bootstrap "$CASE" "$FIXTURE_ROOT" "$NET_LOG" "$DEFAULT_PATH" x86_64 \
	systemd >"$ROOT/api-error.out" 2>"$ROOT/api-error.err"; then
	fail "GitHub API lookup failure succeeded"
fi
unset STUB_API_ERROR
assert_contains "$ROOT/api-error.err" "GitHub API response" "API response surfaced"
assert_contains "$ROOT/api-error.err" "rate limit" "API rate-limit detail surfaced"
assert_contains "$ROOT/api-error.err" "could not resolve the latest release" "API lookup actionable error"
assert_empty_dir "$CASE"
assert_not_contains "$NET_LOG" "friendsnet-linux-amd64.tar.gz" "asset not downloaded after API failure"
assert_no_side_effects

# wget fallback works when curl is absent.
CASE="$ROOT/case-wget-fallback"
mkdir -p "$CASE" "$ROOT/wget-only-bin" "$ROOT/uname-only-bin"
ln -s "$STUB_BIN/uname" "$ROOT/wget-only-bin/uname"
ln -s "$STUB_BIN/wget" "$ROOT/wget-only-bin/wget"
ln -s "$STUB_BIN/uname" "$ROOT/uname-only-bin/uname"
: >"$NET_LOG"
: >"$SIDE_LOG"
run_bootstrap "$CASE" "$FIXTURE_ROOT" "$NET_LOG" \
	"$ROOT/wget-only-bin:$SIDE_BIN:$TOOLS" x86_64 systemd \
	>"$ROOT/wget.out" 2>"$ROOT/wget.err"
assert_file "$CASE/fnd"
assert_file "$CASE/install.sh"
assert_contains "$NET_LOG" "wget https://api.github.com/repos/basilyes/friends_network/releases/latest" "wget latest lookup"
assert_contains "$NET_LOG" "wget https://github.com/basilyes/friends_network/releases/download/v9.9.9/friendsnet-linux-amd64.tar.gz" "wget asset lookup"
assert_not_contains "$NET_LOG" "curl " "curl not invoked in wget fallback"
assert_no_side_effects

# Missing downloader fails with actionable tooling guidance and no files.
CASE="$ROOT/case-missing-downloader"
mkdir -p "$CASE"
: >"$NET_LOG"
: >"$SIDE_LOG"
if run_bootstrap "$CASE" "$FIXTURE_ROOT" "$NET_LOG" \
	"$ROOT/uname-only-bin:$SIDE_BIN:$TOOLS" x86_64 systemd \
	>"$ROOT/nodl.out" 2>"$ROOT/nodl.err"; then
	fail "missing downloader succeeded"
fi
assert_contains "$ROOT/nodl.err" "curl or wget is required" "missing downloader error"
assert_empty_dir "$CASE"
if [ -s "$NET_LOG" ]; then fail "missing downloader still performed a download"; fi
assert_no_side_effects

echo "test-get-friendsnet: OK"
