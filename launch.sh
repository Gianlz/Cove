#!/usr/bin/env bash
# One command: build Cove, start the observability stack, run Cove with
# logging + metrics wired to it. Ctrl-C stops everything it started.
#
#   ./launch.sh              build + install stack (first time) + start all
#   ./launch.sh --no-build   skip the build, reuse release/cove
#   ./launch.sh --no-obs     only build and run Cove (no Grafana stack)
#   ./launch.sh stop         stop the observability stack
#
# Extra env (COVE_UI_TLS (0 = plain http), COVE_ADDR, COVE_DATA, COVE_PEER_ADDR, COVE_LOG_LEVEL, ...) is passed to Cove.
set -euo pipefail
cd "$(dirname "$0")"
ROOT="$PWD"
OBS="$ROOT/deploy/observability/observability.sh"

build=1 obs=1
for a in "$@"; do
  case "$a" in
    --no-build) build=0 ;;
    --no-obs) obs=0 ;;
    stop) "$OBS" stop; exit 0 ;;
    -h | --help) sed -n '2,10p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "unknown option: $a (see ./launch.sh --help)" >&2; exit 1 ;;
  esac
done

if [ "$build" = 1 ]; then
  ./build.sh
fi
[ -x release/cove ] || { echo "error: release/cove missing — run without --no-build" >&2; exit 1; }

LOG_DIR="${COVE_LOG_DIR:-$ROOT/data/logs}"
METRICS="${COVE_METRICS_ADDR:-127.0.0.1:9464}"
mkdir -p "$LOG_DIR"

started_obs=0
cleanup() {
  trap - INT TERM EXIT
  if [ "$started_obs" = 1 ]; then
    echo; echo "==> stopping observability stack"
    "$OBS" stop || true
  fi
}
trap cleanup EXIT
trap 'exit 130' INT TERM

if [ "$obs" = 1 ]; then
  [ -x "$ROOT/deploy/observability/.bin/loki" ] || "$OBS" install
  # the stack reads the same log dir / metrics target Cove is started with
  export COVE_LOG_DIR="$LOG_DIR" COVE_METRICS_TARGET="$METRICS"
  # only tear the stack down on exit if this script is the one that started it
  if ! "$OBS" status >/dev/null 2>&1; then started_obs=1; fi
  "$OBS" start
fi

echo "==> starting cove (logs: $LOG_DIR/cove.log, metrics: $METRICS)"
# Cove's banner carries the UI key in the "open:" URL. Open that exact URL in
# the browser (so a stale/rejected key in the tab gets replaced) while still
# showing the banner here.
open_url() {
  local line
  while IFS= read -r line; do
    printf '%s\n' "$line" >&2
    case "$line" in
      *"  open:"*)
        url="${line##*open: }"; url="${url##* }"
        if command -v xdg-open >/dev/null 2>&1; then (xdg-open "$url" >/dev/null 2>&1 &); fi ;;
    esac
  done
}
COVE_LOG_FILE="$LOG_DIR/cove.log" COVE_METRICS_ADDR="$METRICS" ./release/cove 2> >(open_url)
