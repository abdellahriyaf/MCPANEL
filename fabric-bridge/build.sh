#!/bin/sh
set -eu
if ! command -v gradle >/dev/null 2>&1; then
  echo "Gradle 8.6+ (running on Java 17) is required to build this Fabric project; install Gradle and rerun ./build.sh." >&2
  exit 127
fi
exec gradle --no-daemon clean build
