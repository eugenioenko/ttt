#!/usr/bin/env bash
set -euo pipefail
archive=$(mktemp)
trap 'rm -f "$archive"' EXIT
curl -fsSL --retry 3 https://github.com/rogalmic/vscode-bash-debug/releases/download/untagged-438733f35feb8659d939/bash-debug-0.3.9.vsix -o "$archive"
echo "7605265eb3de643f0817d9b1870eec0d36a7de5a0d50628edb59937f1515fabc  $archive" | sha256sum -c -
mkdir -p "$DAP_TOOLS/bash-debug"
unzip -oq "$archive" 'extension/*' -d "$DAP_TOOLS/bash-debug"
