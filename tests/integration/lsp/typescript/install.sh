#!/bin/bash
set -e
# typescript-language-server needs lib/tsserver.js, which TypeScript 7 lacks.
npm install -g typescript@6 typescript-language-server
npm install --prefix "$(dirname "$0")" --no-save typescript@6
