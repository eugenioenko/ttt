#!/bin/bash
set -e
url=$(gh api repos/LuaLS/lua-language-server/releases/latest --jq '.assets[] | select(.name | endswith("linux-x64.tar.gz")) | .browser_download_url')
mkdir -p "$HOME/lua-language-server"
curl -fsSL "$url" | tar -xz -C "$HOME/lua-language-server"
sudo ln -sf "$HOME/lua-language-server/bin/lua-language-server" /usr/local/bin/lua-language-server
