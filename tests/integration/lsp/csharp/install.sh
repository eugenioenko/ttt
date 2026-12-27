#!/bin/bash
set -e
dotnet tool install --global roslyn-language-server --prerelease
if [ -n "$GITHUB_PATH" ]; then
  echo "$HOME/.dotnet/tools" >> "$GITHUB_PATH"
fi
