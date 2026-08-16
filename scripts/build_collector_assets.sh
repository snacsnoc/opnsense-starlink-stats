#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
COLLECTOR_DIR="${ROOT_DIR}/starlink-cli"
OUT_DIR="${ROOT_DIR}/net/starlink-stats/src/opnsense/scripts/starlink"

if [[ ! -d "${COLLECTOR_DIR}" ]]; then
  echo "Missing starlink-cli directory at ${COLLECTOR_DIR}" >&2
  exit 1
fi

mkdir -p "${OUT_DIR}"

build_target() {
  local goarch="$1"
  local output="$2"
  echo "Building freebsd/${goarch} -> ${output}"
  (
    cd "${COLLECTOR_DIR}"
    GOOS=freebsd GOARCH="${goarch}" CGO_ENABLED=0 \
      go build -buildvcs=false -trimpath -ldflags='-s -w' \
      -o "${output}" ./cmd/opnsense-collector
  )
}

build_target amd64 "${OUT_DIR}/starlink-collector.freebsd-amd64"

chmod 0755 "${OUT_DIR}/starlink-collector.freebsd-amd64"

# Remove stale targets so the package contains only the supported amd64 build.
find "${OUT_DIR}" -maxdepth 1 -type f -name 'starlink-collector.freebsd-*' \
  ! -name 'starlink-collector.freebsd-amd64' -delete

echo "Collector binary staged in ${OUT_DIR}"
