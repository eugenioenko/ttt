#!/bin/bash
set -e
rustup update stable
rustup default stable
rustup component add rust-analyzer rust-src
