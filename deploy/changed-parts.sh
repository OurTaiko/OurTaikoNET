#!/usr/bin/env bash
# Which parts of a release differ between two commits, for deploy.yml: prints backend=, website=,
# rooms=, duo= and world=, each true or false.
#
#   deploy/changed-parts.sh <before> <after>
#
# rooms, duo and world are the containers whose rooms live in memory (Multi-Enso, remote
# two-player play, world mode): replacing one closes them, so each counts as changed only when
# what it is built from did, or its own definition in the Compose file; not when another service
# was added or changed there.
set -euo pipefail
before=$1 after=$2
compose=deploy/compose.production.yml

# What the Compose file of a commit says of one service: its block, and everything outside
# `services`, which it may refer to. Comment lines and empty ones do not count.
definition() {
  git show "$1:$compose" 2>/dev/null | awk -v service="$2" '
    /^[[:space:]]*(#|$)/ { next }
    /^[^ ]/ { inside = ($0 ~ /^services:/); if (!inside) print; next }
    !inside { print; next }
    /^  [^ ]/ { own = ($0 == "  " service ":") }
    own { print }' || true
}
redefined() { [ "$(definition "$before" "$1")" != "$(definition "$after" "$1")" ]; }

# Taken first, so that a comparison that fails fails the script. A file moved is one removed and
# one added: what it was part of counts, too.
files=$(git diff --name-only --no-renames "$before" "$after")

backend=false website=false rooms=false duo=false world=false
while IFS= read -r file; do
  [ -n "$file" ] || continue
  # What cmd/rooms, cmd/duo and cmd/world are built from; each has a test that it depends on
  # nothing else of this repository.
  case "$file" in
    *_test.go | */testdata/* | *.md) ;;
    cmd/rooms/*) rooms=true ;;
    internal/multiplay/*) rooms=true duo=true world=true ;;
    cmd/duo/*) duo=true ;;
    internal/duo/*) duo=true world=true ;;
    cmd/world/* | internal/world/*) world=true ;;
    "$compose")
      if redefined rooms; then rooms=true; fi
      if redefined duo; then duo=true; fi
      if redefined world; then world=true; fi
      ;;
  esac
  case "$file" in
    *.md | .github/workflows/rollback.yml) ;;
    contracts/* | .github/workflows/deploy.yml) backend=true website=true ;;
    web/* | deploy/publish-web.sh) website=true ;;
    *) backend=true ;;
  esac
done <<< "$files"
printf '%s\n' "backend=$backend" "website=$website" "rooms=$rooms" "duo=$duo" "world=$world"
