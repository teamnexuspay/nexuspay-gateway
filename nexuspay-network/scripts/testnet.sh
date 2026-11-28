#!/usr/bin/env bash
# Phase 1: run the NexusPay chaincode on Drunix's two-organisation test network.
#   Org1 plays the Source IPS operator, Org2 the Destination IPS operator.
# Usage: scripts/testnet.sh up | deploy | down
#   NEXUSPAY_HUB  path to a local clone of nexuspay-hub (default: ../../nexuspay-hub next to this repo)
set -euo pipefail
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TN="$HERE/../drunix-network/test-network"
HUB="${NEXUSPAY_HUB:-$HERE/../../nexuspay-hub}"
CHANNEL="nexuspay"

case "${1:-}" in
  up)
    (cd "$TN" && ./network.sh up createChannel -c "$CHANNEL") ;;
  deploy)
    [ -d "$HUB/chaincode" ] || { echo "nexuspay-hub chaincode not found at $HUB/chaincode (set NEXUSPAY_HUB)" >&2; exit 1; }
    # Default endorsement: majority of the two orgs, i.e. both must endorse.
    (cd "$TN" && ./network.sh deployCC -c "$CHANNEL" -ccn nexuspay -ccp "$HUB/chaincode" -ccl go) ;;
  down)
    (cd "$TN" && ./network.sh down) ;;
  *)
    echo "usage: $0 up | deploy | down" >&2; exit 2 ;;
esac
