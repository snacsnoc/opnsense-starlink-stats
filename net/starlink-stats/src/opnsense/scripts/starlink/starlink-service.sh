#!/bin/sh
set -eu

PIDFILE="/var/run/starlink-collector.pid"
ENFILE="/var/db/starlink/enabled"
DBDIR="/var/db/starlink"
COLLECTOR="/usr/local/opnsense/scripts/starlink/collector_go.sh"
DBPATH="/var/db/starlink/starlink.db"

read_enabled() {
    if [ ! -f "$ENFILE" ]; then
        echo "1"
        return
    fi
    val=$(tr -cd '01' < "$ENFILE" | head -c 1)
    if [ -n "$val" ]; then
        echo "$val"
    else
        echo "1"
    fi
}

do_start() {
    enabled=$(read_enabled)
    if [ "$enabled" != "1" ]; then
        echo "disabled"
        exit 0
    fi

    if [ -f "$PIDFILE" ]; then
        pid=$(cat "$PIDFILE" 2>/dev/null || true)
        if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then
            echo "already running pid=$pid"
            exit 0
        fi
        rm -f "$PIDFILE"
    fi

    mkdir -p "$DBDIR"

    /usr/sbin/daemon -f -P "$PIDFILE" "$COLLECTOR" --db "$DBPATH" --emit-json=false

    sleep 1
    pid=$(cat "$PIDFILE" 2>/dev/null || true)
    if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then
        echo "started pid=$pid"
        exit 0
    fi
    echo "failed to start collector" >&2
    exit 1
}

do_stop() {
    if [ ! -f "$PIDFILE" ]; then
        echo "not running"
        exit 0
    fi
    pid=$(cat "$PIDFILE" 2>/dev/null || true)
    if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then
        kill "$pid" 2>/dev/null || true
        sleep 1
        if kill -0 "$pid" 2>/dev/null; then
            kill -9 "$pid" 2>/dev/null || true
        fi
    fi
    rm -f "$PIDFILE"
    echo "stopped"
}

do_restart() {
    do_stop
    do_start
}

do_running() {
    if [ ! -f "$PIDFILE" ]; then
        echo "not running"
        exit 1
    fi
    pid=$(cat "$PIDFILE" 2>/dev/null || true)
    if [ -z "$pid" ]; then
        echo "not running"
        exit 1
    fi
    if kill -0 "$pid" 2>/dev/null; then
        echo "running pid=$pid"
        exit 0
    fi
    echo "stale pidfile"
    exit 1
}

do_enabled() {
    echo "$(read_enabled)"
}

do_enable() {
    mkdir -p "$DBDIR"
    echo 1 > "$ENFILE"
    echo "enabled"
}

do_disable() {
    mkdir -p "$DBDIR"
    echo 0 > "$ENFILE"
    echo "disabled"
}

do_status() {
    exec "$COLLECTOR" --db "$DBPATH" --once
}

action="${1:-}"
case "$action" in
    start)   do_start   ;;
    stop)    do_stop    ;;
    restart) do_restart ;;
    running) do_running ;;
    enabled) do_enabled ;;
    enable)  do_enable  ;;
    disable) do_disable ;;
    status)  do_status  ;;
    *)
        echo "usage: $0 {start|stop|restart|running|enabled|enable|disable|status}" >&2
        exit 1
        ;;
esac
