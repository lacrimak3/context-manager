#!/bin/sh
set -eu
cd "$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
sh scripts/build.sh
ctm_prefix="${CTM_PREFIX:-$HOME/.local}"
install -d "$ctm_prefix/bin"
install -m 755 target/release/ctm "$ctm_prefix/bin/ctm"
"$ctm_prefix/bin/ctm" __prepare >/dev/null
printf 'ctm: %s/bin/ctm\n' "$ctm_prefix"
