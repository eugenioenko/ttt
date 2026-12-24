#!/bin/bash
set -e
# The latest gopls can need a newer Go than the one ttt is built with.
GOTOOLCHAIN=auto go install golang.org/x/tools/gopls@latest
