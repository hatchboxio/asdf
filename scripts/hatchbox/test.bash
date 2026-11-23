#!/usr/bin/env bash
# Runs go vet, the Go tests and the bats integration tests (including the
# Hatchbox .asdf-vars tests) the same way locally and in CI. Installs bats into
# tmp/bats-core on first run, at the version upstream pins in .tool-versions.
set -euo pipefail

cd "$(dirname "$0")/../.."

if ! command -v bats >/dev/null 2>&1; then
  bats_version=$(awk '$1 == "bats" { print $2 }' .tool-versions)
  if [ ! -x tmp/bats-core/bin/bats ]; then
    git clone --quiet --depth 1 --branch "v$bats_version" https://github.com/bats-core/bats-core.git tmp/bats-core
  fi
  PATH="$PWD/tmp/bats-core/bin:$PATH"
fi

go vet ./...
go test -count=1 -race "$@" ./...
