#!/bin/sh
set -eu

BASE_DIR="/usr/local/opnsense/scripts/starlink"
COLLECTOR_BIN="${BASE_DIR}/starlink-collector.freebsd-amd64"

case "$(uname -m)" in
  amd64|x86_64)
    ;;
  *)
    echo "Unsupported architecture: $(uname -m) (os-starlink-stats is amd64-only)" >&2
    exit 1
    ;;
esac

if [ ! -x "${COLLECTOR_BIN}" ]; then
  echo "Missing collector binary: ${COLLECTOR_BIN}" >&2
  exit 1
fi

if [ "${STARLINK_ADDR:-}" != "" ]; then
  exec "${COLLECTOR_BIN}" --addr "${STARLINK_ADDR}" "$@"
fi

exec "${COLLECTOR_BIN}" "$@"
