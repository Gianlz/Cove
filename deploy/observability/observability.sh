#!/usr/bin/env bash
# Bare-metal observability stack for Cove: Loki (logs), Prometheus (metrics),
# Alloy (log shipper) and Grafana (dashboards). No containers: release
# binaries are downloaded into ./.bin and run as plain processes (or as
# systemd --user services).
#
#   ./observability.sh install            download + verify the pinned binaries, create .env
#   ./observability.sh start|stop|restart [service]
#   ./observability.sh status
#   ./observability.sh logs <service>     tail a service log
#   ./observability.sh systemd-install    write systemd --user units (does not enable them)
#   ./observability.sh systemd-uninstall
#   ./observability.sh uninstall          stop everything and delete .bin .run .data (keeps .env)
#
# Services: loki prometheus alloy grafana (start order). Everything binds to 127.0.0.1.
set -euo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BIN="$DIR/.bin"
RUN="$DIR/.run"
DATA="$DIR/.data"
SERVICES="loki prometheus alloy grafana"

# shellcheck source=versions.env
. "$DIR/versions.env"

load_env() {
  # precedence: process environment > .env > built-in defaults
  local keys="GRAFANA_ADMIN_USER GRAFANA_ADMIN_PASSWORD COVE_LOG_DIR COVE_METRICS_TARGET GRAFANA_PORT PROMETHEUS_PORT LOKI_PORT LOKI_GRPC_PORT ALLOY_PORT LOG_RETENTION METRICS_RETENTION"
  local k
  for k in $keys; do
    if [ -n "${!k+x}" ]; then eval "preset_$k=\${!k}"; fi
  done
  GRAFANA_ADMIN_USER=admin
  GRAFANA_ADMIN_PASSWORD=
  COVE_LOG_DIR="$DIR/../../data/logs"
  COVE_METRICS_TARGET=127.0.0.1:9464
  GRAFANA_PORT=3000 PROMETHEUS_PORT=9090 LOKI_PORT=3100 LOKI_GRPC_PORT=9096 ALLOY_PORT=12345
  LOG_RETENTION=720h METRICS_RETENTION=30d
  if [ -f "$DIR/.env" ]; then
    # shellcheck disable=SC1091
    . "$DIR/.env"
  fi
  for k in $keys; do
    if [ -n "$(eval "echo \${preset_$k+x}")" ]; then eval "$k=\$preset_$k"; fi
  done
  # relative COVE_LOG_DIR is relative to this directory
  case "$COVE_LOG_DIR" in /*) ;; *) COVE_LOG_DIR="$DIR/$COVE_LOG_DIR" ;; esac
  mkdir -p "$COVE_LOG_DIR"
  COVE_LOG_DIR="$(cd "$COVE_LOG_DIR" && pwd)"
  export GRAFANA_ADMIN_USER GRAFANA_ADMIN_PASSWORD COVE_LOG_DIR COVE_METRICS_TARGET \
    GRAFANA_PORT PROMETHEUS_PORT LOKI_PORT LOKI_GRPC_PORT ALLOY_PORT LOG_RETENTION METRICS_RETENTION
  export COVE_OBS_DATA="$DATA" COVE_OBS_DASHBOARDS="$DIR/config/grafana/dashboards"
}

die() { echo "error: $*" >&2; exit 1; }
info() { echo "==> $*"; }

arch() {
  case "$(uname -m)" in
    x86_64 | amd64) echo amd64 ;;
    aarch64 | arm64) echo arm64 ;;
    *) die "unsupported architecture $(uname -m)" ;;
  esac
}

# ---------------------------------------------------------------- install

fetch_verified() { # url file [sums_url sums_name]
  local url="$1" out="$2" sums_url="${3:-}" name="${4:-}"
  mkdir -p "$(dirname "$out")"
  if [ ! -s "$out" ]; then
    info "download $(basename "$out")"
    curl -fL --retry 3 --progress-bar -o "$out.part" "$url"
    mv "$out.part" "$out"
  fi
  if [ -n "$sums_url" ]; then
    local want
    if [ "$sums_url" = "SELF" ]; then
      want="$(curl -fsL "$url.sha256" | awk '{print $1}')"
    else
      want="$(curl -fsL "$sums_url" | awk -v n="$name" '$2==n || $2=="*"n {print $1}' | head -1)"
    fi
    [ -n "$want" ] || die "no checksum published for $name — refusing unverified binary"
    local got
    got="$(sha256sum "$out" | awk '{print $1}')"
    [ "$want" = "$got" ] || { rm -f "$out"; die "checksum mismatch for $(basename "$out")"; }
  fi
}

cmd_install() {
  local a dl
  a="$(arch)"
  dl="$BIN/dl"
  mkdir -p "$BIN" "$RUN" "$DATA"

  if [ ! -x "$BIN/prometheus" ] || [ "$(cat "$BIN/.prometheus.version" 2>/dev/null)" != "$PROMETHEUS_VERSION" ]; then
    local pn="prometheus-$PROMETHEUS_VERSION.linux-$a"
    fetch_verified "https://github.com/prometheus/prometheus/releases/download/v$PROMETHEUS_VERSION/$pn.tar.gz" \
      "$dl/$pn.tar.gz" "https://github.com/prometheus/prometheus/releases/download/v$PROMETHEUS_VERSION/sha256sums.txt" "$pn.tar.gz"
    tar -xzf "$dl/$pn.tar.gz" -C "$dl"
    cp "$dl/$pn/prometheus" "$dl/$pn/promtool" "$BIN/"
    echo "$PROMETHEUS_VERSION" >"$BIN/.prometheus.version"
  fi

  if [ ! -x "$BIN/loki" ] || [ "$(cat "$BIN/.loki.version" 2>/dev/null)" != "$LOKI_VERSION" ]; then
    fetch_verified "https://github.com/grafana/loki/releases/download/v$LOKI_VERSION/loki-linux-$a.zip" \
      "$dl/loki-linux-$a.zip" "https://github.com/grafana/loki/releases/download/v$LOKI_VERSION/SHA256SUMS" "loki-linux-$a.zip"
    unzip -qo "$dl/loki-linux-$a.zip" -d "$dl"
    install -m 0755 "$dl/loki-linux-$a" "$BIN/loki"
    echo "$LOKI_VERSION" >"$BIN/.loki.version"
  fi

  if [ ! -x "$BIN/alloy" ] || [ "$(cat "$BIN/.alloy.version" 2>/dev/null)" != "$ALLOY_VERSION" ]; then
    fetch_verified "https://github.com/grafana/alloy/releases/download/v$ALLOY_VERSION/alloy-linux-$a.zip" \
      "$dl/alloy-linux-$a.zip" "https://github.com/grafana/alloy/releases/download/v$ALLOY_VERSION/SHA256SUMS" "alloy-linux-$a.zip"
    unzip -qo "$dl/alloy-linux-$a.zip" -d "$dl"
    install -m 0755 "$dl/alloy-linux-$a" "$BIN/alloy"
    echo "$ALLOY_VERSION" >"$BIN/.alloy.version"
  fi

  if [ ! -x "$BIN/grafana/bin/grafana" ] || [ "$(cat "$BIN/.grafana.version" 2>/dev/null)" != "$GRAFANA_VERSION" ]; then
    local gf="grafana-$GRAFANA_VERSION.linux-$a.tar.gz"
    fetch_verified "https://dl.grafana.com/oss/release/$gf" "$dl/$gf" SELF "$gf"
    rm -rf "$BIN/grafana" "$dl/grafana-$GRAFANA_VERSION" "$dl/grafana-v$GRAFANA_VERSION"
    tar -xzf "$dl/$gf" -C "$dl"
    mv "$dl/grafana-$GRAFANA_VERSION" "$BIN/grafana" 2>/dev/null || mv "$dl/grafana-v$GRAFANA_VERSION" "$BIN/grafana"
    echo "$GRAFANA_VERSION" >"$BIN/.grafana.version"
  fi

  if [ ! -f "$DIR/.env" ]; then
    cp "$DIR/.env.example" "$DIR/.env"
    chmod 600 "$DIR/.env"
  fi
  if ! grep -Eq '^GRAFANA_ADMIN_PASSWORD=.+' "$DIR/.env"; then
    local pw
    pw="$(head -c 24 /dev/urandom | base64 | tr -d '/+=\n' | head -c 24)"
    sed -i "s|^GRAFANA_ADMIN_PASSWORD=.*|GRAFANA_ADMIN_PASSWORD=$pw|" "$DIR/.env"
    info "generated Grafana admin password in $DIR/.env"
  fi
  info "installed: prometheus $PROMETHEUS_VERSION, loki $LOKI_VERSION, alloy $ALLOY_VERSION, grafana $GRAFANA_VERSION"
}

# ---------------------------------------------------------------- run

render_prometheus() {
  sed -e "s|@COVE_METRICS_TARGET@|$COVE_METRICS_TARGET|g" \
    -e "s|@PROMETHEUS_PORT@|$PROMETHEUS_PORT|g" \
    -e "s|@LOKI_PORT@|$LOKI_PORT|g" \
    "$DIR/config/prometheus.yml.tpl" >"$RUN/prometheus.yml"
}

# Foreground, exec'd — used by `start` (nohup) and by the systemd units.
cmd_run() {
  local svc="${1:?service}"
  load_env
  mkdir -p "$RUN" "$DATA"
  echo $$ >"$(pidfile "$svc")"
  case "$svc" in
    loki)
      mkdir -p "$DATA/loki"
      exec "$BIN/loki" -config.file="$DIR/config/loki.yaml" -config.expand-env=true
      ;;
    prometheus)
      render_prometheus
      exec "$BIN/prometheus" --config.file="$RUN/prometheus.yml" \
        --storage.tsdb.path="$DATA/prometheus" --storage.tsdb.retention.time="$METRICS_RETENTION" \
        --web.listen-address="127.0.0.1:$PROMETHEUS_PORT" --web.enable-lifecycle
      ;;
    alloy)
      mkdir -p "$DATA/alloy"
      exec "$BIN/alloy" run --server.http.listen-addr="127.0.0.1:$ALLOY_PORT" \
        --storage.path="$DATA/alloy" --disable-reporting "$DIR/config/alloy.alloy"
      ;;
    grafana)
      [ -n "$GRAFANA_ADMIN_PASSWORD" ] || die "GRAFANA_ADMIN_PASSWORD is empty — run ./observability.sh install"
      mkdir -p "$DATA/grafana" "$RUN/grafana-logs" "$DATA/grafana/plugins"
      export GF_PATHS_DATA="$DATA/grafana" GF_PATHS_LOGS="$RUN/grafana-logs" GF_PATHS_PLUGINS="$DATA/grafana/plugins"
      export GF_PATHS_PROVISIONING="$DIR/config/grafana/provisioning"
      export GF_SERVER_HTTP_ADDR=127.0.0.1 GF_SERVER_HTTP_PORT="$GRAFANA_PORT"
      export GF_SECURITY_ADMIN_USER="$GRAFANA_ADMIN_USER" GF_SECURITY_ADMIN_PASSWORD="$GRAFANA_ADMIN_PASSWORD"
      export GF_AUTH_ANONYMOUS_ENABLED=false GF_USERS_ALLOW_SIGN_UP=false
      export GF_ANALYTICS_REPORTING_ENABLED=false GF_ANALYTICS_CHECK_FOR_UPDATES=false
      export GF_ANALYTICS_CHECK_FOR_PLUGIN_UPDATES=false GF_LOG_MODE=console GF_LOG_LEVEL=warn
      export GF_DASHBOARDS_DEFAULT_HOME_DASHBOARD_PATH="$DIR/config/grafana/dashboards/cove-overview.json"
      exec "$BIN/grafana/bin/grafana" server --homepath "$BIN/grafana"
      ;;
    *) die "unknown service $svc" ;;
  esac
}

# ---------------------------------------------------------------- process control

pidfile() { echo "$RUN/$1.pid"; }
alive() { [ -f "$(pidfile "$1")" ] && kill -0 "$(cat "$(pidfile "$1")")" 2>/dev/null; }

health_url() {
  case "$1" in
    loki) echo "http://127.0.0.1:$LOKI_PORT/ready" ;;
    prometheus) echo "http://127.0.0.1:$PROMETHEUS_PORT/-/ready" ;;
    alloy) echo "http://127.0.0.1:$ALLOY_PORT/-/ready" ;;
    grafana) echo "http://127.0.0.1:$GRAFANA_PORT/api/health" ;;
  esac
}

healthy() { curl -fsS -m 2 -o /dev/null "$(health_url "$1")" 2>/dev/null; }

start_one() {
  local svc="$1"
  [ -x "$BIN/loki" ] || die "not installed — run ./observability.sh install"
  if alive "$svc"; then info "$svc already running (pid $(cat "$(pidfile "$svc")"))"; return; fi
  mkdir -p "$RUN"
  rm -f "$(pidfile "$svc")"
  info "starting $svc"
  # `run` records its own pid and then exec()s the service, so the pidfile
  # always names the real server process (not a setsid/nohup wrapper).
  (cd "$DIR" && setsid nohup "$DIR/observability.sh" run "$svc" >>"$RUN/$svc.log" 2>&1 </dev/null &)
  local i
  for i in $(seq 1 60); do
    # `run` writes the pidfile a moment after launch; no pidfile yet = still starting
    if [ -f "$(pidfile "$svc")" ] && ! alive "$svc"; then die "$svc exited — see $RUN/$svc.log"; fi
    if [ "$i" -gt 15 ] && [ ! -f "$(pidfile "$svc")" ]; then die "$svc did not start — see $RUN/$svc.log"; fi
    if healthy "$svc"; then info "$svc ready"; return; fi
    sleep 1
  done
  die "$svc did not become ready in 60s — see $RUN/$svc.log"
}

stop_one() {
  local svc="$1"
  if ! alive "$svc"; then rm -f "$(pidfile "$svc")"; return; fi
  local pid i
  pid="$(cat "$(pidfile "$svc")")"
  info "stopping $svc (pid $pid)"
  kill "$pid" 2>/dev/null || true
  for i in $(seq 1 20); do
    kill -0 "$pid" 2>/dev/null || break
    sleep 0.5
  done
  kill -0 "$pid" 2>/dev/null && kill -9 "$pid" 2>/dev/null || true
  rm -f "$(pidfile "$svc")"
}

cmd_start() {
  load_env
  local targets="${1:-$SERVICES}" s
  for s in $targets; do start_one "$s"; done
  if [ -z "${1:-}" ]; then
    info "Grafana:    http://127.0.0.1:$GRAFANA_PORT  (user $GRAFANA_ADMIN_USER, password in $DIR/.env)"
    info "Cove node:  COVE_LOG_FILE=$COVE_LOG_DIR/cove.log COVE_METRICS_ADDR=$COVE_METRICS_TARGET"
  fi
}

cmd_stop() {
  load_env
  local targets="${1:-}" s
  if [ -z "$targets" ]; then
    for s in grafana alloy prometheus loki; do stop_one "$s"; done
  else
    stop_one "$targets"
  fi
}

cmd_status() {
  load_env
  local s rc=0
  for s in $SERVICES; do
    if alive "$s"; then
      if healthy "$s"; then printf '%-11s running  pid %-7s healthy\n' "$s" "$(cat "$(pidfile "$s")")"
      else printf '%-11s running  pid %-7s NOT READY\n' "$s" "$(cat "$(pidfile "$s")")"; rc=1; fi
    else
      printf '%-11s stopped\n' "$s"; rc=1
    fi
  done
  return $rc
}

# ---------------------------------------------------------------- systemd

unit_dir() { echo "${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"; }

cmd_systemd_install() {
  local d s
  d="$(unit_dir)"
  mkdir -p "$d"
  for s in $SERVICES; do
    cat >"$d/cove-obs-$s.service" <<UNIT
[Unit]
Description=Cove observability: $s
After=network.target
$( [ "$s" = grafana ] && echo "After=cove-obs-loki.service cove-obs-prometheus.service" )

[Service]
ExecStart=$DIR/observability.sh run $s
Restart=on-failure
RestartSec=3

[Install]
WantedBy=default.target
UNIT
  done
  systemctl --user daemon-reload
  info "units written to $d. Enable with:"
  echo "  systemctl --user enable --now cove-obs-loki cove-obs-prometheus cove-obs-alloy cove-obs-grafana"
}

cmd_systemd_uninstall() {
  local d s
  d="$(unit_dir)"
  for s in $SERVICES; do
    systemctl --user disable --now "cove-obs-$s" 2>/dev/null || true
    rm -f "$d/cove-obs-$s.service"
  done
  systemctl --user daemon-reload
}

cmd_uninstall() {
  cmd_stop || true
  rm -rf "$BIN" "$RUN" "$DATA"
  info "removed .bin .run .data (kept .env)"
}

cmd_logs() {
  local s="${1:?service: $SERVICES}"
  tail -n 100 -f "$RUN/$s.log"
}

case "${1:-help}" in
  install) cmd_install ;;
  start) shift; cmd_start "${1:-}" ;;
  stop) shift; cmd_stop "${1:-}" ;;
  restart) shift; cmd_stop "${1:-}"; cmd_start "${1:-}" ;;
  status) cmd_status ;;
  run) shift; cmd_run "$@" ;;
  logs) shift; cmd_logs "$@" ;;
  systemd-install) load_env; cmd_systemd_install ;;
  systemd-uninstall) load_env; cmd_systemd_uninstall ;;
  uninstall) cmd_uninstall ;;
  *) sed -n '2,15p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; exit 1 ;;
esac
