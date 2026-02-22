#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OPNSENSE_ROOT="${OPNSENSE_ROOT:-/bucket/Projects/opnsense-tools}"
PLUGIN_TARGET="${PLUGIN_TARGET:-${OPNSENSE_ROOT}/plugins/net/starlink-stats}"

if [[ ! -d "${OPNSENSE_ROOT}/plugins" ]]; then
  echo "Missing plugins tree at ${OPNSENSE_ROOT}/plugins" >&2
  echo "Set OPNSENSE_ROOT to your opnsense tools root" >&2
  exit 1
fi

if ! command -v rsync >/dev/null 2>&1; then
  echo "rsync is required." >&2
  exit 1
fi

if [[ "$(id -u)" -ne 0 ]] && command -v doas >/dev/null 2>&1; then
  AS_ROOT=(doas)
else
  AS_ROOT=()
fi

echo "Building collector binaries....."
"${REPO_ROOT}/scripts/build_collector_assets.sh"

echo "Syncing plugin source to ${PLUGIN_TARGET}"
mkdir -p "${PLUGIN_TARGET}"
rsync -a --delete "${REPO_ROOT}/net/starlink-stats/" "${PLUGIN_TARGET}/"

echo "Building package..."
(
  cd "${PLUGIN_TARGET}"
  #"${AS_ROOT[@]}" env ROOTDIR="${OPNSENSE_ROOT}" make clean
  "${AS_ROOT[@]}" env ROOTDIR="${OPNSENSE_ROOT}" make package
)

echo
echo "Built package:"
ls -lh "${PLUGIN_TARGET}/work/pkg"/os-starlink-stats*.pkg
