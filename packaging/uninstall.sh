#!/usr/bin/env bash
set -euo pipefail
dest="${1:-$HOME/.local/bin}"
target="$dest/mumax3-server-gmag"
if [[ -L "$target" ]]; then echo "Refusing symbolic link: $target" >&2; exit 1; fi
if [[ -f "$target" ]]; then rm -- "$target"; fi
printf 'Removed GMAG executable only: %s\n' "$target"
