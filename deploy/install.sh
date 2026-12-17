#!/bin/sh
# Install selected friendsnet components from a release bundle (or a source
# checkout with SRC pointing at built binaries).
#
# Components:
#   fnd  provider (unprivileged systemd user service)
#   fnl  lighthouse (unprivileged systemd user service)
#   fn   device agent (privileged systemd system service)
#
# The script resolves binaries and unit templates relative to itself:
#   $SCRIPT_DIR/fnd, $SCRIPT_DIR/fn, $SCRIPT_DIR/fnl
#   $SCRIPT_DIR/systemd/*.service.in
# SRC overrides the binary directory for repository use (for example SRC=bin).
#
# Provider and lighthouse user units are installed and enabled but never
# started; initialize their state first, then start their units. The device
# agent system unit is installed, enabled, and started.
set -eu

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
SRC=${SRC:-$SCRIPT_DIR}
TEMPLATE_DIR=${TEMPLATE_DIR:-$SCRIPT_DIR/systemd}
ROOT_PHASE_FLAG=--root-fn-phase

usage() {
	cat >&2 <<'EOF'
Usage: install.sh [options] [fn] [fnd] [fnl]
       install.sh [options] --components a,b
       install.sh [options]            (component picker on a terminal)

Components:
  fnd  provider (unprivileged systemd user service)
  fnl  lighthouse (unprivileged systemd user service)
  fn   device agent (privileged systemd system service)

Options:
  --components LIST       Comma-separated component names.
  --prefix DIR            Binary prefix for user units (default ~/.local).
                          The root fn phase installs under /usr/local unless
                          PREFIX is set.
  --provider-dir DIR      Provider state directory (default $FND_DIR or XDG).
  --lighthouse-name NAME  Lighthouse instance name (default lighthouse).
  --lighthouse-dir DIR    Lighthouse state directory (default $FNL_DIR or XDG).
  --nebula-bin PATH       Nebula executable for the agent and lighthouse checks.
  -h, --help              Show this help.

Selecting fn without root re-invokes only the agent phase through sudo.
Running as root accepts only fn; fnd and fnl are always user services.
EOF
}

die() {
	echo "install.sh: $*" >&2
	exit 1
}

warn() {
	echo "install.sh: warning: $*" >&2
}

is_root() {
	[ "$(id -u)" = "0" ]
}

abs_path() {
	case "$1" in
	/*) printf '%s' "$1" ;;
	*) printf '%s/%s' "$(pwd)" "$1" ;;
	esac
}

sanitize_instance() {
	out=$(printf '%s' "$1" | tr '[:upper:]' '[:lower:]' | sed 's/[^a-z0-9_.]/-/g; s/-\{1,\}/-/g; s/^[-.]*//; s/[-.]*$//')
	if [ -z "$out" ]; then
		out=default
	fi
	printf '%s' "$out"
}

sed_escape() {
	printf '%s' "$1" | sed 's/%/%%/g' | sed 's/[\\&|]/\\&/g'
}

default_provider_dir() {
	if [ -n "${FND_DIR:-}" ]; then
		printf '%s' "$FND_DIR"
	elif [ -n "${XDG_DATA_HOME:-}" ]; then
		printf '%s/friendsnet/provider' "$XDG_DATA_HOME"
	elif [ -n "${HOME:-}" ]; then
		printf '%s/.local/share/friendsnet/provider' "$HOME"
	else
		printf './data/provider'
	fi
}

default_lighthouse_dir() {
	if [ -n "${FNL_DIR:-}" ]; then
		printf '%s' "$FNL_DIR"
	elif [ -n "${XDG_DATA_HOME:-}" ]; then
		printf '%s/friendsnet/lighthouse' "$XDG_DATA_HOME"
	elif [ -n "${HOME:-}" ]; then
		printf '%s/.local/share/friendsnet/lighthouse' "$HOME"
	else
		printf './data/lighthouse'
	fi
}

user_unit_dir() {
	if [ -n "${XDG_CONFIG_HOME:-}" ]; then
		printf '%s/systemd/user' "$XDG_CONFIG_HOME"
	elif [ -n "${HOME:-}" ]; then
		printf '%s/.config/systemd/user' "$HOME"
	else
		die "cannot determine the user unit directory; set HOME or XDG_CONFIG_HOME"
	fi
}

detect_nebula() {
	if [ -n "$nebula_bin" ]; then
		printf '%s' "$nebula_bin"
	elif command -v nebula >/dev/null 2>&1; then
		command -v nebula
	else
		printf '%s' /usr/bin/nebula
	fi
}

warn_missing_nebula() {
	neb=$(detect_nebula)
	if [ ! -x "$neb" ]; then
		warn "nebula executable not found at $neb; install Nebula or set NEBULA_BIN/--nebula-bin"
		return 1
	fi
	return 0
}

render_template() {
	src=$1
	dst=$2
	shift 2
	[ -f "$src" ] || die "missing unit template $src"
	dir=$(dirname -- "$dst")
	mkdir -p "$dir"
	tmp="$dst.tmp.$$"
	cp "$src" "$tmp"
	while [ $# -ge 2 ]; do
		token=$1
		value=$2
		shift 2
		esc=$(sed_escape "$value")
		sed "s|$token|$esc|g" "$tmp" > "$tmp.next"
		mv "$tmp.next" "$tmp"
	done
	chmod 0644 "$tmp"
	mv "$tmp" "$dst"
}

install_binary() {
	src="$SRC/$1"
	dst=$2
	[ -f "$src" ] || die "missing $src; run make dist or make build first"
	install -d "$(dirname -- "$dst")"
	install -m 0755 "$src" "$dst"
}

# existing_unit_dir prints the --dir argument from a unit's ExecStart line.
existing_unit_dir() {
	[ -f "$1" ] || return 0
	awk '
	function splitargs(s, arr,   i, c, cur, q, esc, n) {
		n = 0; cur = ""; q = 0; esc = 0
		for (i = 1; i <= length(s); i++) {
			c = substr(s, i, 1)
			if (esc) { cur = cur c; esc = 0 }
			else if (c == "\\" && q) { esc = 1 }
			else if (c == "\"") { q = !q }
			else if ((c == " " || c == "\t") && !q) {
				if (length(cur) > 0) { arr[++n] = cur; cur = "" }
			} else { cur = cur c }
		}
		if (length(cur) > 0) { arr[++n] = cur }
		return n
	}
	/^[ \t]*ExecStart=/ {
		line = $0
		sub(/^[ \t]*ExecStart=/, "", line)
		n = splitargs(line, a)
		for (i = 1; i < n; i++) {
			if (a[i] == "--dir") { print a[i+1]; exit }
		}
	}
	' "$1"
}

check_unit_collision() {
	unit_path=$1
	dir=$2
	[ -f "$unit_path" ] || return 0
	existing=$(existing_unit_dir "$unit_path")
	if [ -n "$existing" ] && [ "$existing" != "$dir" ]; then
		die "user unit $(basename -- "$unit_path") already serves $existing; use that directory or remove the unit file first"
	fi
}

run_user_manager() {
	unit=$1
	if ! command -v systemctl >/dev/null 2>&1; then
		warn "systemctl not found; wrote unit $unit but did not enable it"
		echo "Enable it manually: systemctl --user daemon-reload && systemctl --user enable $unit"
		return 0
	fi
	if systemctl --user daemon-reload; then
		if ! systemctl --user enable "$unit"; then
			warn "could not enable $unit with the systemd user manager"
			echo "Enable it manually: systemctl --user enable $unit"
			return 0
		fi
	else
		warn "systemd user manager unavailable; wrote unit $unit"
		echo "Enable it manually: systemctl --user daemon-reload && systemctl --user enable $unit"
		return 0
	fi
	user=${USER:-${LOGNAME:-}}
	if [ -z "$user" ]; then
		user=$(id -un 2>/dev/null || true)
	fi
	if [ -n "$user" ]; then
		if command -v loginctl >/dev/null 2>&1; then
			loginctl enable-linger "$user" >/dev/null 2>&1 || warn "could not enable linger for $user; run: loginctl enable-linger $user"
		else
			warn "loginctl not found; run: loginctl enable-linger $user"
		fi
	fi
}

run_system_manager() {
	unit=$1
	if ! command -v systemctl >/dev/null 2>&1; then
		warn "systemctl not found; wrote unit $unit but did not enable or start it"
		echo "Enable and start it manually: systemctl daemon-reload && systemctl enable --now $unit"
		return 1
	fi
	if systemctl daemon-reload; then
		if ! systemctl enable --now "$unit"; then
			warn "could not enable and start $unit with systemd"
			echo "Enable and start it manually: systemctl enable --now $unit"
			return 1
		fi
	else
		warn "systemd unavailable while reloading units; wrote unit $unit"
		echo "Enable and start it manually: systemctl daemon-reload && systemctl enable --now $unit"
		return 1
	fi
}

has_component() {
	case ",$selected," in
	*",$1,"*) return 0 ;;
	esac
	return 1
}

add_component() {
	case "$1" in
	fn|fnd|fnl) ;;
	*) die "unknown component: $1" ;;
	esac
	if ! has_component "$1"; then
		selected="${selected:+$selected,}$1"
	fi
}

add_component_list() {
	old_ifs=$IFS
	IFS=,
	for item in $1; do
		IFS=$old_ifs
		item=$(printf '%s' "$item" | tr -d '[:space:]')
		if [ -n "$item" ]; then
			add_component "$item"
		fi
	done
	IFS=$old_ifs
}

prompt_components() {
	echo "Select the components to install:"
	echo "  1) fn   privileged device agent (system service)"
	echo "  2) fnd  provider (user service)"
	echo "  3) fnl  lighthouse (user service)"
	printf 'Enter numbers or names separated by commas/spaces: '
	IFS= read -r answer || answer=""
	if [ -z "$answer" ]; then
		die "no components selected"
	fi
	old_ifs=$IFS
	IFS=' ,	'
	for token in $answer; do
		IFS=$old_ifs
		case "$token" in
		1) add_component fn ;;
		2) add_component fnd ;;
		3) add_component fnl ;;
		fn|fnd|fnl) add_component "$token" ;;
		*) die "unknown component selection: $token" ;;
		esac
	done
	IFS=$old_ifs
}

selected=""
prefix=""
prefix_set=0
provider_dir=""
lighthouse_name=lighthouse
lighthouse_name_set=0
lighthouse_dir=""
nebula_bin=${NEBULA_BIN:-}
root_phase=0

while [ $# -gt 0 ]; do
	case "$1" in
	--components)
		[ $# -ge 2 ] || die "--components requires a value"
		add_component_list "$2"
		shift 2
		;;
	--components=*)
		add_component_list "${1#--components=}"
		shift
		;;
	--prefix)
		[ $# -ge 2 ] || die "--prefix requires a value"
		prefix=$2
		prefix_set=1
		shift 2
		;;
	--prefix=*)
		prefix=${1#--prefix=}
		prefix_set=1
		shift
		;;
	--provider-dir)
		[ $# -ge 2 ] || die "--provider-dir requires a value"
		provider_dir=$2
		shift 2
		;;
	--provider-dir=*)
		provider_dir=${1#--provider-dir=}
		shift
		;;
	--lighthouse-name)
		[ $# -ge 2 ] || die "--lighthouse-name requires a value"
		lighthouse_name=$2
		lighthouse_name_set=1
		shift 2
		;;
	--lighthouse-name=*)
		lighthouse_name=${1#--lighthouse-name=}
		lighthouse_name_set=1
		shift
		;;
	--lighthouse-dir)
		[ $# -ge 2 ] || die "--lighthouse-dir requires a value"
		lighthouse_dir=$2
		shift 2
		;;
	--lighthouse-dir=*)
		lighthouse_dir=${1#--lighthouse-dir=}
		shift
		;;
	--nebula-bin)
		[ $# -ge 2 ] || die "--nebula-bin requires a value"
		nebula_bin=$2
		shift 2
		;;
	--nebula-bin=*)
		nebula_bin=${1#--nebula-bin=}
		shift
		;;
	--root-fn-phase)
		root_phase=1
		shift
		;;
	-h|--help)
		usage
		exit 0
		;;
	--)
		shift
		while [ $# -gt 0 ]; do
			add_component "$1"
			shift
		done
		;;
	-*)
		usage
		die "unknown option: $1"
		;;
	*)
		add_component "$1"
		shift
		;;
	esac
done

if [ "$root_phase" = "1" ]; then
	if [ -n "$selected" ] && [ "$selected" != "fn" ]; then
		die "--root-fn-phase accepts only fn"
	fi
	selected="fn"
fi

if [ -z "$selected" ]; then
	if [ -t 0 ]; then
		prompt_components
	else
		usage
		die "no components selected; pass fn, fnd, and/or fnl"
	fi
fi

if is_root; then
	if has_component fnd || has_component fnl; then
		die "running as root: fnd and fnl are unprivileged user services; run install.sh as your user (without root) and select only fn here"
	fi
fi

run_root_fn() {
	if ! warn_missing_nebula; then
		:
	fi
	neb=$(detect_nebula)

	if [ "$prefix_set" = "1" ]; then
		root_prefix=$prefix
	else
		root_prefix=${PREFIX:-/usr/local}
	fi
	root_prefix=$(abs_path "$root_prefix")
	unit_dir=${UNITDIR:-/etc/systemd/system}
	[ -d "$unit_dir" ] || mkdir -p "$unit_dir"

	install_binary fn "$root_prefix/bin/fn"
	render_template "$TEMPLATE_DIR/friendsnet-agent.service.in" \
		"$unit_dir/friendsnet-agent.service" \
		"@BINARY@" "$root_prefix/bin/fn" \
		"@DATA_DIR@" /var/lib/friendsnet/agent
	render_template "$TEMPLATE_DIR/friendsnet-nebula@.service.in" \
		"$unit_dir/friendsnet-nebula@.service" \
		"@NEBULA_BIN@" "$neb" \
		"@DATA_DIR@" /var/lib/friendsnet/agent

	if run_system_manager friendsnet-agent.service; then
		echo "Installed fn at $root_prefix/bin/fn"
		echo "Installed friendsnet-agent.service and friendsnet-nebula@.service in $unit_dir"
		echo "friendsnet-agent.service is enabled and running; join a device with: sudo fn join <invite-url>"
	else
		echo "Installed fn at $root_prefix/bin/fn"
		echo "Installed friendsnet-agent.service and friendsnet-nebula@.service in $unit_dir"
		echo "friendsnet-agent.service is installed but not enabled or started; enable and start it before joining a device with: sudo fn join <invite-url>"
	fi
}

install_user_components() {
	if [ "$prefix_set" = "1" ]; then
		user_prefix=$prefix
	elif [ -n "${PREFIX:-}" ]; then
		user_prefix=$PREFIX
	else
		[ -n "${HOME:-}" ] || die "cannot determine a user prefix; set HOME or pass --prefix"
		user_prefix="$HOME/.local"
	fi
	user_prefix=$(abs_path "$user_prefix")
	units=$(user_unit_dir)

	if has_component fnd; then
		if [ -z "$provider_dir" ]; then
			provider_dir=$(default_provider_dir)
		fi
		provider_dir=$(abs_path "$provider_dir")
		[ -f "$SRC/fnd" ] || die "missing $SRC/fnd; run make dist or make build first"
		[ -f "$TEMPLATE_DIR/friendsnet-provider.service.in" ] || die "missing unit template $TEMPLATE_DIR/friendsnet-provider.service.in"
		check_unit_collision "$units/friendsnet-provider.service" "$provider_dir"
	fi

	if has_component fnl; then
		if [ "$lighthouse_name_set" = "0" ] && [ -t 0 ]; then
			printf 'Lighthouse instance name [%s]: ' "$lighthouse_name"
			IFS= read -r answer || answer=""
			if [ -n "$answer" ]; then
				lighthouse_name=$answer
			fi
		fi
		if [ -z "$lighthouse_dir" ]; then
			lighthouse_dir=$(default_lighthouse_dir)
		fi
		lighthouse_dir=$(abs_path "$lighthouse_dir")
		sanitized_lighthouse=$(sanitize_instance "$lighthouse_name")
		lh_unit="friendsnet-lighthouse-$sanitized_lighthouse.service"
		[ -f "$SRC/fnl" ] || die "missing $SRC/fnl; run make dist or make build first"
		[ -f "$TEMPLATE_DIR/friendsnet-lighthouse.service.in" ] || die "missing unit template $TEMPLATE_DIR/friendsnet-lighthouse.service.in"
		check_unit_collision "$units/$lh_unit" "$lighthouse_dir"
	fi

	if has_component fnd; then
		install_binary fnd "$user_prefix/bin/fnd"
		render_template "$TEMPLATE_DIR/friendsnet-provider.service.in" \
			"$units/friendsnet-provider.service" \
			"@BINARY@" "$user_prefix/bin/fnd" \
			"@DATA_DIR@" "$provider_dir"
		run_user_manager friendsnet-provider.service
		echo "Installed fnd at $user_prefix/bin/fnd"
		echo "Provider data directory: $provider_dir"
		echo "Initialize it with: fnd init --dir $provider_dir"
		echo "Start after initialization: systemctl --user start friendsnet-provider.service"
	fi

	if has_component fnl; then
		warn_missing_nebula || true
		install_binary fnl "$user_prefix/bin/fnl"
		render_template "$TEMPLATE_DIR/friendsnet-lighthouse.service.in" \
			"$units/$lh_unit" \
			"@BINARY@" "$user_prefix/bin/fnl" \
			"@DATA_DIR@" "$lighthouse_dir" \
			"@INSTANCE@" "$sanitized_lighthouse"
		run_user_manager "$lh_unit"
		echo "Installed fnl at $user_prefix/bin/fnl"
		echo "Lighthouse data directory: $lighthouse_dir"
		echo "Write $lighthouse_dir/config.json with at least {\"public_host\": \"<host>\"}"
		echo "Start after writing config.json: systemctl --user start $lh_unit"
	fi
}

install_root_fn() {
	run_root_fn
}

invoke_root_fn_phase() {
	if ! command -v sudo >/dev/null 2>&1; then
		die "installing fn requires root, but sudo was not found; run: su -c '$SCRIPT_DIR/install.sh fn'"
	fi
	set -- "$ROOT_PHASE_FLAG"
	if [ "$prefix_set" = "1" ]; then
		set -- "$@" --prefix "$prefix"
	elif [ -n "${PREFIX:-}" ]; then
		set -- "$@" --prefix "$PREFIX"
	fi
	if [ -n "$nebula_bin" ]; then
		set -- "$@" --nebula-bin "$nebula_bin"
	fi
	sudo -- "$SCRIPT_DIR/install.sh" "$@"
}

if has_component fnd || has_component fnl; then
	install_user_components
fi

if has_component fn; then
	if is_root; then
		install_root_fn
	else
		invoke_root_fn_phase
	fi
fi
