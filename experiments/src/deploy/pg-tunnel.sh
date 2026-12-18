#!/usr/bin/env bash
set -euo pipefail

NAMESPACE="${NAMESPACE:-benchmark-env}"
ADDRESS="${ADDRESS:-127.0.0.1}"

PID_PG="/tmp/kubectl-port-forward-postgres.pid"
LOG_PG="/tmp/kubectl-port-forward-postgres.log"

PID_PGB="/tmp/kubectl-port-forward-pgbouncer.pid"
LOG_PGB="/tmp/kubectl-port-forward-pgbouncer.log"

start() {
  echo "=== Starting Database Tunnels (${ADDRESS}, ns=${NAMESPACE}) ==="

  # 1. PostgreSQL (5432)
  if [[ -f "$PID_PG" ]] && kill -0 "$(cat "$PID_PG")" 2>/dev/null; then
    echo "PostgreSQL (5432) tunnel already running (pid $(cat "$PID_PG"))"
  else
    setsid kubectl port-forward -n "$NAMESPACE" svc/postgres \
        "5432:5432" --address "$ADDRESS" \
        >"$LOG_PG" 2>&1 < /dev/null &
    echo $! > "$PID_PG"
    echo "Started PostgreSQL tunnel (pid $(cat "$PID_PG"), log: $LOG_PG)"
  fi

  # 2. PgBouncer (6432)
  if [[ -f "$PID_PGB" ]] && kill -0 "$(cat "$PID_PGB")" 2>/dev/null; then
    echo "PgBouncer (6432) tunnel already running (pid $(cat "$PID_PGB"))"
  else
    setsid kubectl port-forward -n "$NAMESPACE" svc/pgbouncer \
        "6432:6432" --address "$ADDRESS" \
        >"$LOG_PGB" 2>&1 < /dev/null &
    echo $! > "$PID_PGB"
    echo "Started PgBouncer tunnel (pid $(cat "$PID_PGB"), log: $LOG_PGB)"
  fi

  echo "Waiting for tunnels to become ready..."
  for _ in $(seq 1 30); do
    if grep -q "Forwarding from" "$LOG_PG" 2>/dev/null && grep -q "Forwarding from" "$LOG_PGB" 2>/dev/null; then
      echo "Ready: PostgreSQL on ${ADDRESS}:5432 and PgBouncer on ${ADDRESS}:6432"
      return 0
    fi
    sleep 0.5
  done
  echo "Tunnels started. Check status with: $0 status"
}

stop() {
  echo "=== Stopping Database Tunnels ==="
  for pid_file in "$PID_PG" "$PID_PGB"; do
    if [[ -f "$pid_file" ]]; then
      local pid
      pid="$(cat "$pid_file")"
      if kill -0 "$pid" 2>/dev/null; then
        kill -TERM -- "-$pid" 2>/dev/null || kill -TERM "$pid" 2>/dev/null || true
        for _ in $(seq 20); do
          kill -0 "$pid" 2>/dev/null || break
          sleep 0.2
        done
        kill -0 "$pid" 2>/dev/null && kill -KILL -- "-$pid" 2>/dev/null || true
        echo "Stopped process $pid"
      fi
      rm -f "$pid_file"
    fi
  done
  echo "All database tunnels stopped."
}

status() {
  echo "=== Database Tunnel Status ==="
  local active=0
  if [[ -f "$PID_PG" ]] && kill -0 "$(cat "$PID_PG")" 2>/dev/null; then
    echo "PostgreSQL (5432): RUNNING (pid $(cat "$PID_PG"))"
    active=1
  else
    echo "PostgreSQL (5432): STOPPED"
  fi

  if [[ -f "$PID_PGB" ]] && kill -0 "$(cat "$PID_PGB")" 2>/dev/null; then
    echo "PgBouncer (6432) : RUNNING (pid $(cat "$PID_PGB"))"
    active=1
  else
    echo "PgBouncer (6432) : STOPPED"
  fi

  echo ""
  echo "Listening Sockets:"
  ss -ltnp 2>/dev/null | grep -E ':5432|:6432' || echo "(none)"

  if [[ $active -eq 1 ]]; then
    return 0
  else
    return 1
  fi
}

case "${1:-start}" in
  start)   start ;;
  stop)    stop ;;
  restart) stop; start ;;
  status)  status ;;
  logs)    echo "=== PostgreSQL Tunnel Log ==="; cat "$LOG_PG" 2>/dev/null || true
           echo "=== PgBouncer Tunnel Log ==="; cat "$LOG_PGB" 2>/dev/null || true ;;
  *) echo "Usage: $0 {start|stop|restart|status|logs}"; exit 1 ;;
esac
