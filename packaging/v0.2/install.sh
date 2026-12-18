#!/usr/bin/env bash
set -euo pipefail
src="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
dest="${1:-$HOME/.local/bin}"
binaries=()
for binary in mumax3-server-gmag mumax3-admin; do
  if [[ -f "$src/$binary" && ! -L "$src/$binary" ]]; then binaries+=("$binary"); fi
done
if [[ ${#binaries[@]} != 1 ]]; then echo "Expected exactly one packaged executable" >&2; exit 1; fi
binary="${binaries[0]}"
(cd "$src" && sha256sum --check SHA256SUMS)
mkdir -p -- "$dest"
target="$dest/$binary"
if [[ -e "$target" || -L "$target" ]]; then
  echo "Already installed: $target. Stop and drain the existing service before updating." >&2; exit 1
fi
# noclobber also protects a concurrently created destination.
(set -o noclobber; cat -- "$src/$binary" > "$target")
chmod 755 -- "$target"
printf 'Installed %s\n' "$target"
