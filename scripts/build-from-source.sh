#!/usr/bin/env sh
set -eu
cat <<'EOF'
Build prerequisites (Debian/Ubuntu):
  sudo apt-get update
  sudo apt-get install -y golang-go gcc libsqlite3-dev nodejs npm

Also required:
  - Go 1.22 or newer
  - Node.js 20 or newer and npm
  - Linux for the native release target

This script installs nothing and changes no system configuration.
After installing prerequisites, run from the repository root:
  make release

For a native ARM64 build, run `make release` on the ARM64 host (recommended).
Cross-building with `make release-arm64` additionally needs an ARM64 C compiler
and ARM64 libsqlite3 development headers/libraries.
EOF
