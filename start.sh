#!/bin/sh
# ARTEX supervisor start script (Linux / macOS / Docker ENTRYPOINT)
#
# Usage:
#   ./start.sh                       run in the foreground (Ctrl-C to stop)
#   nohup ./start.sh >artex.log 2>&1 &   run persistently in the background
#   ./start.sh -addr :9000           extra arguments are passed through to artex as-is
#
# It runs artex and, once the process exits, decides by exit code whether to relaunch it.
# In a source checkout with no binary yet, it builds ./artex with ./build.sh on the first run
# (ARTEX_AUTO_BUILD=0 disables that; ARTEX_BIN=/path/to/artex selects another binary).
# It also finds the native build.sh output under dist/artex-<os>-<arch>/.
#
#   0      user stopped normally  -> exit the loop
#   other  crash               -> rerun after backoff (1→2→4... up to 60 seconds)
set -u

cd "$(dirname "$0")" || exit 1

# Fail early with an actionable message instead of letting the server build/start
# and then fail its first database read. Docker passes ARTEX_PG_HOST, and a source
# or release install uses config.json (or ARTEX_CONFIG/ARTEX_PG_DSN).
if [ -z "${ARTEX_PG_DSN:-}" ] && [ -z "${ARTEX_PG_HOST:-}" ]; then
	cfg="${ARTEX_CONFIG:-$PWD/config.json}"
	if [ ! -f "$cfg" ]; then
		echo "[artex] no database config found (looked for $cfg)." >&2
		echo "[artex] Copy config.example.json to config.json and set the database fields, or export ARTEX_PG_DSN, or use ./install.sh." >&2
		echo "[artex] Docker users should start the Compose stack instead of this host script." >&2
		exit 1
	fi
fi

# Non-root starts are allowed only in the explicit development mode; otherwise the
# server's isolation self-test refuses to run. Warn before the build/start attempt.
if [ "$(id -u)" != 0 ] && [ "${ARTEX_ALLOW_UNISOLATED:-}" != 1 ]; then
	echo "[artex] warning: running as $(id -un); agent isolation needs root." >&2
	echo "[artex] Use 'sudo ./start.sh', or set ARTEX_ALLOW_UNISOLATED=1 for development-only degraded isolation." >&2
fi

BIN=""
if [ -n "${ARTEX_BIN:-}" ]; then
	BIN=$ARTEX_BIN
else
	# Release packages put artex next to this script; build.sh writes it under
	# dist/. Prefer the current platform's output if several targets exist.
	host_os=$(uname -s 2>/dev/null | tr '[:upper:]' '[:lower:]') || host_os=""
	case "$host_os" in
		linux|darwin) ;;
		*) host_os="" ;;
	esac
	host_arch=$(uname -m 2>/dev/null) || host_arch=""
	case "$host_arch" in
		x86_64|amd64) host_arch=amd64 ;;
		aarch64|arm64) host_arch=arm64 ;;
	esac
	if [ -x ./artex ]; then
		BIN=./artex
	elif [ -n "$host_os" ] && [ -n "$host_arch" ] && [ -x "./dist/artex-$host_os-$host_arch/artex" ]; then
		BIN="./dist/artex-$host_os-$host_arch/artex"
	else
		for candidate in ./dist/artex ./dist/artex-*/artex; do
			if [ -x "$candidate" ]; then
				BIN=$candidate
				break
			fi
		done
	fi
fi

# A source checkout has no checked-in binary. Build it once rather than failing
# on the first `./start.sh`; release archives and the Docker image skip this.
if [ -z "$BIN" ] && [ "${ARTEX_AUTO_BUILD:-1}" != "0" ] \
	&& [ -f ./build.sh ] && [ -f ./go.mod ] && [ -f ./cmd/artex/main.go ] \
	&& command -v bash >/dev/null 2>&1; then
	echo "[artex] no artex binary found; building it with ./build.sh (set ARTEX_AUTO_BUILD=0 to disable)"
	if ! ARTEX_RELEASE=0 ARTEX_PACKAGE=0 ARTEX_TARGETS='' ARTEX_COMPRESS=off \
		ARTEX_OUTPUT="$PWD/artex" bash ./build.sh; then
		echo "[artex] build failed; fix the error above or run ./start.sh from a release package" >&2
		exit 1
	fi
	BIN=./artex
fi

[ -n "$BIN" ] && [ -x "$BIN" ] || {
	echo "[artex] executable not found." >&2
	if [ -f ./build.sh ]; then
		echo "[artex] Build it with ./build.sh, or use ./dev.sh for development." >&2
	else
		echo "[artex] Run start.sh from a release package next to the artex binary." >&2
	fi
	exit 1
}

MAX_DELAY=60

child=0
stopping=0

# Forward stop signals to artex itself.
#
# Under Docker this is required: docker stop sends SIGTERM only to PID 1 (this script),
# never to the child. Without forwarding, artex never sees the signal and cannot shut down gracefully; after 10 seconds it gets
# hard-killed by SIGKILL and any running task is cut off mid-flight.
forward() {
	stopping=1
	if [ "$child" -ne 0 ]; then
		kill -TERM "$child" 2>/dev/null || true
	fi
}
trap forward INT TERM

delay=1
while :; do
	# A stop that arrived after the last check (e.g. during the backoff below) must not start artex again.
	if [ "$stopping" -eq 1 ]; then
		echo "[artex] stopped"
		exit 0
	fi

	"$BIN" "$@" &
	child=$!

	# A stop can arrive between the check above and this assignment. Do not let
	# that leave a freshly started server waiting with no supervisor exit path.
	if [ "$stopping" -eq 1 ]; then
		kill -TERM "$child" 2>/dev/null || true
	fi

	# A signal interrupts wait and makes it return >128. At that point the child is still shutting down gracefully;
	# wait must be called once more to get its real exit code. When stopping is already set, the first wait is enough:
	# the child was signalled above and the loop exits after it.
	wait "$child"
	code=$?
	if [ "$code" -gt 128 ] && [ "$stopping" -eq 0 ]; then
		wait "$child"
		code=$?
	fi
	child=0

	if [ "$stopping" -eq 1 ]; then
		echo "[artex] stopped"
		exit 0
	fi

	case "$code" in
		0)
			echo "[artex] exited normally"
			exit 0
			;;
		*)
			echo "[artex] abnormal exit (code=$code), restarting in ${delay}s" >&2
			# Sleep in the background and wait on it: a trap runs only after a foreground command
			# returns, but it interrupts wait at once, and forward() kills the sleep. A stop during
			# the backoff (up to 60 seconds, past docker stop's 10-second grace period) then exits now.
			sleep "$delay" &
			child=$!
			wait "$child"
			child=0
			delay=$((delay * 2))
			[ "$delay" -gt "$MAX_DELAY" ] && delay=$MAX_DELAY
			;;
	esac
done
