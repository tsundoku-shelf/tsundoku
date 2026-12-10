#!/usr/bin/env bash
# Print the CHANGELOG.md section of one version (without its heading), e.g.: changelog-section.sh 0.1.0
# Prints nothing (exit 0) if there is no such section.
set -euo pipefail
version="${1:?usage: changelog-section.sh <version>}"
file="${2:-CHANGELOG.md}"
awk -v v="$version" '
  /^## / {
    if (found) exit
    if (index($0, "## [" v "]") == 1) { found = 1; next }
  }
  found { print }
' "$file"
