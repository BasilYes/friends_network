#!/bin/sh
# Fetch the latest friendsnet GitHub release files for the selected deployment
# shape into the current directory and print next-step instructions.
#
# This script only downloads, verifies, and stages files. It never runs
# install.sh, systemctl, sudo, or docker.
set -eu

REPO=basilyes/friends_network
API_URL="https://api.github.com/repos/$REPO/releases/latest"
RELEASE_BASE="https://github.com/$REPO/releases/download"
RAW_BASE="https://raw.githubusercontent.com/$REPO"

shape=
arch=
workdir=
stage=

usage() {
	cat <<'EOF'
Usage: get-friendsnet.sh [--arch amd64|arm64] [--shape systemd|lighthouse-docker]
       get-friendsnet.sh [--arch amd64|arm64] [systemd|lighthouse-docker]
       get-friendsnet.sh -h

Download and verify files from the latest friendsnet GitHub release into the
current directory, then print next-step instructions for the selected shape.
With no selection on a terminal an interactive menu is shown; without a
terminal a selection argument is required.

Shapes:
  systemd            friendsnet-linux-<arch>.tar.gz extracted flat as fnd, fn,
                     fnl, install.sh, and systemd/
  lighthouse-docker  raw friendsnet-lighthouse-linux-<arch>.tar image archive,
                     plus compose.yml and lighthouse.env.example from the
                     release tag's repository source

Options:
  --arch ARCH        Override host architecture detection (amd64 or arm64)
  --shape SHAPE      Select systemd or lighthouse-docker (same as positional)
  -h, --help         Show this help

The script verifies release assets against the release-wide SHA256SUMS and
never runs install.sh, systemctl, sudo, or docker.
EOF
}

die() {
	echo "get-friendsnet.sh: $*" >&2
	exit 1
}

cleanup() {
	if [ -n "${stage:-}" ]; then
		rm -rf "$stage" 2>/dev/null || true
	fi
	if [ -n "${workdir:-}" ]; then
		rm -rf "$workdir" 2>/dev/null || true
	fi
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM

set_shape() {
	case "$1" in
	systemd|lighthouse-docker)
		;;
	*)
		die "unknown installation shape '$1' (expected systemd or lighthouse-docker)"
		;;
	esac
	if [ -n "$shape" ]; then
		die "installation shape specified more than once"
	fi
	shape=$1
}

while [ $# -gt 0 ]; do
	case "$1" in
	-h|--help)
		usage
		exit 0
		;;
	--arch)
		[ $# -ge 2 ] || die "--arch requires amd64 or arm64"
		arch=$2
		shift 2
		;;
	--arch=*)
		arch=${1#--arch=}
		shift
		;;
	--shape)
		[ $# -ge 2 ] || die "--shape requires systemd or lighthouse-docker"
		set_shape "$2"
		shift 2
		;;
	--shape=*)
		set_shape "${1#--shape=}"
		shift
		;;
	--systemd)
		set_shape systemd
		shift
		;;
	--lighthouse-docker)
		set_shape lighthouse-docker
		shift
		;;
	--)
		shift
		while [ $# -gt 0 ]; do
			set_shape "$1"
			shift
		done
		;;
	-*)
		die "unknown option '$1' (try --help)"
		;;
	*)
		set_shape "$1"
		shift
		;;
	esac
done

if [ -n "$arch" ]; then
	case "$arch" in
	amd64|arm64)
		;;
	*)
		die "unsupported architecture '$arch' (use --arch amd64 or --arch arm64)"
		;;
	esac
else
	machine=$(uname -m)
	case "$machine" in
	x86_64|amd64)
		arch=amd64
		;;
	aarch64|arm64)
		arch=arm64
		;;
	*)
		die "unsupported host architecture '$machine'; pass --arch amd64 or --arch arm64"
		;;
	esac
fi

if [ -z "$shape" ]; then
	if [ ! -t 0 ]; then
		die "no installation shape selected; pass 'systemd' or 'lighthouse-docker' (see --help)"
	fi
	while :; do
		printf '\nSelect installation shape:\n'
		printf '  1) Systemd install\n'
		printf '  2) Lighthouse Docker\n'
		printf 'Choice [1-2]: '
		choice=
		if ! IFS= read -r choice; then
			printf '\n' >&2
			die "no selection received; pass 'systemd' or 'lighthouse-docker'"
		fi
		case "$choice" in
		1)
			shape=systemd
			break
			;;
		2)
			shape=lighthouse-docker
			break
			;;
		*)
			printf 'Invalid choice; enter 1 or 2.\n' >&2
			;;
		esac
	done
fi

if [ "$shape" = systemd ]; then
	asset="friendsnet-linux-$arch.tar.gz"
else
	asset="friendsnet-lighthouse-linux-$arch.tar"
fi

command -v sha256sum >/dev/null 2>&1 || die "sha256sum is required to verify release downloads"
if ! command -v curl >/dev/null 2>&1 && ! command -v wget >/dev/null 2>&1; then
	die "curl or wget is required to download release files"
fi
if [ "$shape" = systemd ]; then
	command -v tar >/dev/null 2>&1 || die "tar is required to extract $asset"
fi
command -v mktemp >/dev/null 2>&1 || die "mktemp is required to create a temporary download directory"

workdir=$(mktemp -d "${TMPDIR:-/tmp}/friendsnet-bootstrap.XXXXXX") || die "failed to create a temporary download directory"
dest_dir=$(pwd)

download_file() {
	url=$1
	dest=$2
	if command -v curl >/dev/null 2>&1; then
		if ! curl -fsSL -o "$dest" "$url"; then
			rm -f "$dest"
			die "download failed: $url"
		fi
	elif command -v wget >/dev/null 2>&1; then
		if ! wget -qO "$dest" "$url"; then
			rm -f "$dest"
			die "download failed: $url"
		fi
	else
		die "curl or wget is required to download release files"
	fi
	if [ ! -s "$dest" ]; then
		rm -f "$dest"
		die "download failed or returned an empty response: $url"
	fi
}

query_latest_tag() {
	api_file="$workdir/latest.json"
	if command -v curl >/dev/null 2>&1; then
		curl -sSL -o "$api_file" "$API_URL" || true
	elif command -v wget >/dev/null 2>&1; then
		wget -qO "$api_file" "$API_URL" || true
	else
		die "curl or wget is required to download release files"
	fi
	tag=
	if [ -s "$api_file" ]; then
		tag=$(sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$api_file" 2>/dev/null | sed -n '1p') || true
	fi
	if [ -z "$tag" ]; then
		if [ -s "$api_file" ]; then
			printf 'get-friendsnet.sh: GitHub API response:\n' >&2
			sed -n '1,20p' "$api_file" >&2 || true
		fi
		die "could not resolve the latest release tag from $API_URL (check network access or GitHub API rate limits)"
	fi
}

fetch_and_verify_asset() {
	asset_name=$1
	sums="$workdir/SHA256SUMS"
	asset_path="$workdir/$asset_name"
	download_file "$RELEASE_BASE/$tag/SHA256SUMS" "$sums"
	expected=$(awk -v asset="$asset_name" '
		NF >= 2 {
			name = $2
			sub(/^\*/, "", name)
			if (name == asset) {
				print $1
				found = 1
				exit
			}
		}
		END {
			if (!found) {
				exit 1
			}
		}
	' "$sums") || die "SHA256SUMS has no entry for $asset_name"
	expected=$(printf '%s' "$expected" | tr 'A-F' 'a-f')
	case "$expected" in
	''|*[!0-9a-f]*)
		die "malformed SHA256SUMS entry for $asset_name"
		;;
	esac
	[ ${#expected} -eq 64 ] || die "malformed SHA256SUMS entry for $asset_name"
	download_file "$RELEASE_BASE/$tag/$asset_name" "$asset_path"
	actual=$(sha256sum "$asset_path" | awk '{print $1}')
	if [ "$actual" != "$expected" ]; then
		die "checksum mismatch for $asset_name (expected $expected, got $actual)"
	fi
}

make_stage() {
	stage="$dest_dir/.friendsnet-stage.$$"
	rm -rf "$stage"
	mkdir "$stage"
}

stage_systemd() {
	extract="$workdir/extract"
	mkdir -p "$extract"
	tar -xzf "$workdir/$asset" -C "$extract" || die "failed to extract $asset"
	src="$extract/friendsnet-linux-$arch"
	[ -d "$src" ] || die "release archive did not contain friendsnet-linux-$arch/"
	for name in fnd fn fnl install.sh; do
		[ -f "$src/$name" ] || die "release archive is missing $name"
	done
	[ -d "$src/systemd" ] || die "release archive is missing systemd/"
	make_stage
	cp -Rp "$src/fnd" "$stage/fnd"
	cp -Rp "$src/fn" "$stage/fn"
	cp -Rp "$src/fnl" "$stage/fnl"
	cp -Rp "$src/install.sh" "$stage/install.sh"
	cp -Rp "$src/systemd" "$stage/systemd"
	for name in fnd fn fnl install.sh; do
		mv -f "$stage/$name" "$dest_dir/$name"
	done
	rm -rf "$dest_dir/systemd"
	mv "$stage/systemd" "$dest_dir/systemd"
}

stage_lighthouse() {
	compose="$workdir/lighthouse.yml"
	env_example="$workdir/lighthouse.env.example"
	download_file "$RAW_BASE/$tag/deploy/compose/lighthouse.yml" "$compose"
	download_file "$RAW_BASE/$tag/deploy/compose/lighthouse.env.example" "$env_example"
	make_stage
	cp -p "$workdir/$asset" "$stage/$asset"
	cp -p "$compose" "$stage/compose.yml"
	cp -p "$env_example" "$stage/lighthouse.env.example"
	mv -f "$stage/$asset" "$dest_dir/$asset"
	mv -f "$stage/compose.yml" "$dest_dir/compose.yml"
	mv -f "$stage/lighthouse.env.example" "$dest_dir/lighthouse.env.example"
}

query_latest_tag
fetch_and_verify_asset "$asset"
if [ "$shape" = systemd ]; then
	stage_systemd
else
	stage_lighthouse
fi

printf '\nStaged friendsnet %s files (%s, %s) in %s\n' "$tag" "$arch" "$shape" "$dest_dir"
if [ "$shape" = systemd ]; then
	cat <<'EOF'

Next steps (Systemd install):
  1. Install the components you need, for example:
       ./install.sh fnd fnl
     (or run ./install.sh on a terminal for the component picker)
  2. Initialize the provider:
       fnd init
  3. Start the installed user units, for example:
       systemctl --user start friendsnet-provider.service
       systemctl --user start friendsnet-lighthouse-<name>.service
EOF
else
	cat <<EOF

Next steps (Lighthouse Docker):
  docker load -i friendsnet-lighthouse-linux-$arch.tar
  cp lighthouse.env.example .env
  \$EDITOR .env    # set FNL_PUBLIC_HOST and any ports
  docker compose up -d
  docker compose exec lighthouse fnl claim code
  docker compose exec lighthouse fnl health
EOF
fi
