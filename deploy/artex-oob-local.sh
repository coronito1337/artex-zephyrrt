#!/usr/bin/env bash
# Run a local ARTEX OOB node for the secure Docker Compose stack.
#
# The panel reaches the admin API over the Docker host gateway; the public
# listeners bind 0.0.0.0. Set ARTEX_OOB_TOKEN to the node admin token (the same
# token you register in System -> OOB). For a remote target, set
# ARTEX_OOB_PUBLIC_HOST to the address the target can reach.
set -euo pipefail

: "${ARTEX_OOB_TOKEN:?set ARTEX_OOB_TOKEN to the node admin token}"

cd "$(dirname "$0")/.."

go build -o bin/artex-oob ./cmd/artex-oob

exec bin/artex-oob \
  -token "$ARTEX_OOB_TOKEN" \
  -admin-addr "${ARTEX_OOB_ADMIN_ADDR:-172.17.0.1:8797}" \
  -data-dir "${ARTEX_OOB_DATA_DIR:-./oob-node-data}" \
  -base-domain "${ARTEX_OOB_BASE_DOMAIN:-oob.local}" \
  -public-host "${ARTEX_OOB_PUBLIC_HOST:-127.0.0.1}" \
  serve
