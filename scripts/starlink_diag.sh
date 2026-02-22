#!/bin/sh
set -u

if [ "$(id -u)" -ne 0 ]; then
  echo "Run as root"
  exit 1
fi

PIDFILE="/var/run/starlink-collector.pid"
DB="/var/db/starlink/starlink.db"
BASE="/usr/local/opnsense/scripts/starlink"

section() {
  echo
  echo "===== $1 ====="
}

SUP_PID=""
COL_PID=""

if [ -r "$PIDFILE" ]; then
  SUP_PID="$(cat "$PIDFILE" 2>/dev/null)"
fi

if [ -n "$SUP_PID" ]; then
  COL_PID="$(pgrep -P "$SUP_PID" | head -n1)"
fi

if [ -z "$COL_PID" ]; then
  COL_PID="$(pgrep -f 'starlink-collector.freebsd' | head -n1)"
fi

section "PIDs"
echo "supervisor_pid=${SUP_PID:-none}"
echo "collector_pid=${COL_PID:-none}"

section "Process Snapshot"
[ -n "$SUP_PID" ] && ps -p "$SUP_PID" -o pid,ppid,user,%cpu,%mem,rss,vsz,etime,command
[ -n "$COL_PID" ] && ps -p "$COL_PID" -o pid,ppid,user,%cpu,%mem,rss,vsz,etime,command

if [ -n "$COL_PID" ]; then
  section "Threads"
  procstat -t "$COL_PID"

  section "Resource Totals"
  procstat -r "$COL_PID"

  section "Open Files"
  procstat -f "$COL_PID"

  section "Sockets"
  sockstat -4 -6 | awk -v p="$COL_PID" '$3==p'
fi

section "Binary Info"
BIN="$BASE/starlink-collector.freebsd-amd64"

if [ -n "$BIN" ] && [ -f "$BIN" ]; then
  ls -lh "$BIN"
  sha256 "$BIN"
  file "$BIN"
  ldd "$BIN" 2>/dev/null || true
else
  echo "Collector binary not found: $BIN"
fi

section "Collector Actions"
configctl starlink status 2>&1 || true

section "Database Snapshot"
if [ -f "$DB" ]; then
  ls -lh "$DB"
  PAGE_COUNT="$(sqlite3 "$DB" "pragma page_count;" 2>/dev/null || echo "")"
  PAGE_SIZE="$(sqlite3 "$DB" "pragma page_size;" 2>/dev/null || echo "")"
  [ -n "$PAGE_COUNT" ] && echo "page_count=$PAGE_COUNT"
  [ -n "$PAGE_SIZE" ] && echo "page_size=$PAGE_SIZE"
  case "$PAGE_COUNT:$PAGE_SIZE" in
    *[!0-9:]*|:|*:) ;;
    *) echo "db_bytes=$((PAGE_COUNT * PAGE_SIZE))" ;;
  esac
  sqlite3 "$DB" "select count(*) as samples from samples;"
  sqlite3 "$DB" "select count(*) as outages from outages;"
  sqlite3 "$DB" "select count(*) as details from details;" 2>/dev/null || true
  sqlite3 "$DB" "select timestamp,dish_state,pop_ping_ms,downlink_throughput_bps,uplink_throughput_bps from samples order by timestamp desc limit 10;"
  sqlite3 "$DB" "select id,start_ts,end_ts,duration_s,reason from outages order by start_ts desc limit 10;"
else
  echo "DB not found: $DB"
fi

section "Details Snapshot"
if [ -f "$DB" ]; then
  sqlite3 "$DB" "select timestamp,pop_ping_latency_ms,pop_ping_drop_rate,downlink_throughput_bps,uplink_throughput_bps from details order by timestamp desc limit 10;" 2>/dev/null || true
  sqlite3 "$DB" "select timestamp,length(alerts_json),length(obstruction_stats_json),length(device_state_json),length(history_samples_json) from details order by timestamp desc limit 10;" 2>/dev/null || true
  sqlite3 "$DB" "select timestamp,substr(alerts_json,1,120),substr(obstruction_stats_json,1,120),substr(device_state_json,1,120),substr(history_samples_json,1,120) from details order by timestamp desc limit 3;" 2>/dev/null || true
fi

section "Package File List"
pkg info -l os-starlink-stats 2>/dev/null || pkg info -l os-starlink 2>/dev/null || pkg info -l os-starlink-devel 2>/dev/null || true

section "Done"
