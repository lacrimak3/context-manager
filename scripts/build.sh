#!/bin/sh
set -eu
cd "$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
eval "$(python3 scripts/prepare-native.py)"
if [ "$#" -eq 0 ]; then
    set -- build --release --locked
fi
exec "${CARGO:-cargo}" "$@"
