#!/usr/bin/env bash
# Usage: next-version.sh [commit]
# Prints the version to release at a commit on main, or nothing if there is none to make.
# A commit already tagged gets its own version again, so a release that failed part of the
# way through can be run again.
set -euo pipefail

target=${1:-HEAD}
series=v0.1.0-alpha
# What the modules and the packages ship.
paths=('*.go' '*go.mod' '*go.sum' 'js/packages/*/src/*' 'js/packages/*/package.json' ':!*_test.go' ':!internal/*')

released=$(git tag --points-at "$target" --list "$series.*" | sort -V | tail -n 1)
if [ -n "$released" ]; then
  echo "$released"
  exit 0
fi
# An older commit's run can finish after a newer one has released it.
if [ -n "$(git tag --contains "$target" --list "$series.*")" ]; then
  exit 0
fi
last=$(git tag --list "$series.*" | sort -V | tail -n 1)
if [ -n "$last" ] && git diff --quiet "$last" "$target" -- "${paths[@]}"; then
  exit 0
fi
n=${last##*.}
echo "$series.$((${n:-0} + 1))"
