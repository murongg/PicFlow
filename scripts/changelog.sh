#!/usr/bin/env bash
set -euo pipefail

if (( $# > 1 )); then
  printf 'Usage: bash scripts/changelog.sh [release-tag]\n' >&2
  exit 2
fi

label=${1:-Unreleased}
tag_options=(--first-parent --tags --abbrev=0 --match 'v[0-9]*')
if [[ $label != *-* ]]; then
  # Include changes that shipped in prereleases when generating the stable notes.
  tag_options+=(--exclude 'v*-*')
fi

if (( $# )); then
  if [[ $label != v[0-9]* ]] || ! target=$(git rev-parse --verify --quiet "refs/tags/${label}^{commit}"); then
    printf 'Unknown release tag %s\n' "$label" >&2
    exit 2
  fi
  search="${target}^"
else
  target=$(git rev-parse --verify HEAD)
  search=$target
fi

range=$target
if previous=$(git describe "${tag_options[@]}" "$search" 2>/dev/null); then
  range="$previous..$target"
fi

printf '## %s\n' "$label"
git log --no-merges --format='%h%x09%s' "$range" | awk '
function category(subject) {
  if (subject ~ /^[[:alnum:]_-]+(\([^)]+\))?!: /) return 1
  if (subject ~ /^feat(\([^)]+\))?: /) return 2
  if (subject ~ /^fix(\([^)]+\))?: /) return 3
  if (subject ~ /^(perf|refactor)(\([^)]+\))?: /) return 4
  return 5
}
BEGIN {
  title[1] = "Breaking changes"
  title[2] = "Features"
  title[3] = "Fixes"
  title[4] = "Improvements"
  title[5] = "Other changes"
}
{
  separator = index($0, "\t")
  hash = substr($0, 1, separator - 1)
  subject = substr($0, separator + 1)
  group = category(subject)
  sub(/^[[:alnum:]_-]+(\([^)]+\))?!?: /, "", subject)
  entries[group] = entries[group] sprintf("- %s (`%s`)\n", subject, hash)
}
END {
  for (i = 1; i <= 5; i++) {
    if (entries[i] != "") printf "\n### %s\n\n%s", title[i], entries[i]
  }
  if (NR == 0) print "\nNo changes."
}'
