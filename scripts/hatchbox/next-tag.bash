#!/usr/bin/env bash
# Prints the next Hatchbox release tag for HEAD: the upstream release it's
# based on plus "-hatchbox.N", e.g. v0.20.2-hatchbox.1. Needs upstream's tags:
#   git fetch --no-tags https://github.com/asdf-vm/asdf.git '+refs/tags/v*:refs/tags/v*'
set -euo pipefail

base=$(git describe --tags --abbrev=0 --exclude '*-hatchbox*' HEAD)
n=1
while git rev-parse --quiet --verify "refs/tags/$base-hatchbox.$n" >/dev/null; do
  n=$((n + 1))
done
echo "$base-hatchbox.$n"
