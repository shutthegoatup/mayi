#!/usr/bin/env bash
# Usage: next-version.sh [commit]
# Prints the version to release at a commit on main, such as v0.2.0, or nothing if there is
# none to make. A commit already released gets its own version again, so a release that
# failed part of the way through can be run again.
# The bump is the largest that any pull request merged since the last release asks for, by
# its Conventional Commits title: a breaking change (type!:) or a feat is a minor version,
# anything else a patch. From v1 a breaking change needs a new module path, so it is refused.
set -euo pipefail

target=${1:-HEAD}
# What the modules and the packages ship.
paths=('*.go' '*go.mod' '*go.sum' 'js/packages/*/src/*' 'js/packages/*/package.json' ':!*_test.go' ':!internal/*')

newest() { grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | sort -V | tail -n 1 || true; }

released=$(git tag --points-at "$target" | newest)
if [ -n "$released" ]; then
  echo "$released"
  exit 0
fi
# An older commit's run can finish after a newer one has released it.
if [ -n "$(git tag --contains "$target" | newest)" ]; then
  exit 0
fi
last=$(git tag --merged "$target" | newest)
if [ -z "$last" ]; then
  echo v0.1.0
  exit 0
fi
if git diff --quiet "$last" "$target" -- "${paths[@]}"; then
  exit 0
fi

IFS=. read -r major minor patch <<<"${last#v}"
titles=
while IFS= read -r -d '' commit; do
  commit=${commit#$'\n'}
  title=${commit%%$'\n'*}
  # A merge commit's subject names the branch; GitHub puts the pull request's title below it.
  if [[ $title == "Merge pull request #"* ]]; then
    title=${commit#*$'\n'}
    title=${title%%$'\n'*}
  fi
  titles+=$title$'\n'
done < <(git log --first-parent --format='%s%n%b%x00' "$last..$target" -- "${paths[@]}")
breaking=$(grep -E '^[a-z]+(\([^)]*\))?!:' <<<"$titles" || true)
if [ -n "$breaking" ] && [ "$major" -ge 1 ]; then
  echo "a breaking change after $last needs the module path to end in /v$((major + 1)): $breaking" >&2
  exit 1
fi
if [ -n "$breaking" ] || grep -qE '^feat(\([^)]*\))?:' <<<"$titles"; then
  echo "v$major.$((minor + 1)).0"
else
  echo "v$major.$minor.$((patch + 1))"
fi
