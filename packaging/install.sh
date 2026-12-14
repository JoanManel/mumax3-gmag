#!/usr/bin/env bash
set -euo pipefail
src="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
dest="${1:-$HOME/.local/bin}"
mkdir -p -- "$dest"
target="$dest/mumax3-server-gmag"
if [[ -e "$target" || -L "$target" ]]; then
  echo "Already installed: $target. Remove the GMAG version explicitly before reinstalling." >&2
  exit 1
fi
(cd "$src" && sha256sum --check SHA256SUMS)
install -m 755 -- "$src/mumax3-server-gmag" "$target"
printf 'Installed %s\n' "$target"
