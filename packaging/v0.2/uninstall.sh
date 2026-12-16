#!/usr/bin/env bash
set -euo pipefail
src="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
dest="${1:-$HOME/.local/bin}"
binaries=()
for binary in mumax3-server-gmag mumax3-admin; do
  if [[ -f "$src/$binary" && ! -L "$src/$binary" ]]; then binaries+=("$binary"); fi
done
if [[ ${#binaries[@]} != 1 ]]; then echo "Expected exactly one packaged executable" >&2; exit 1; fi
target="$dest/${binaries[0]}"
if [[ -L "$target" || ( -e "$target" && ! -f "$target" ) ]]; then echo "Refusing non-regular file: $target" >&2; exit 1; fi
if [[ -f "$target" ]]; then rm -- "$target"; fi
printf 'Removed executable only: %s\n' "$target"
