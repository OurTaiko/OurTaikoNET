#!/bin/sh
# Runs the backend for local development: http://127.0.0.1:8090, configured by .env (see
# README, "Local development"). The website is web/: `pnpm dev` there serves
# http://127.0.0.1:5173 and passes /api on to this server.
#
# Starts the local PostgreSQL first when it is not running and its data directory is where
# Homebrew puts it (PGDATA_DIR to say otherwise).
#
# DUO=1 runs remote two-player play (cmd/duo) beside it, on http://127.0.0.1:50062, and has the
# site send games there. Besides the site's own player (DEV_USER_ID) it lets in those of
# DUO_DEV_PLAYERS, by default the two tools/duo-smoke plays as. WORLD=1 does the same with world
# mode (cmd/world), on http://127.0.0.1:50064, and WORLD_DEV_PLAYERS.
set -eu
cd "$(dirname "$0")/.."
[ -f .env ] || { echo "dev.sh: no .env here; see README, \"Local development\"" >&2; exit 1; }
# Uploads decode audio, images and video.
for dir in /opt/homebrew/opt/ffmpeg-full/bin; do
  [ -d "$dir" ] && PATH="$dir:$PATH"
done
export PATH
for tool in ffmpeg ffprobe cwebp; do
  command -v "$tool" >/dev/null || echo "dev.sh: $tool is not on PATH; uploads will fail" >&2
done
if ! pg_isready -q -h /tmp; then
  data="${PGDATA_DIR:-/opt/homebrew/var/postgresql@18}"
  [ -d "$data" ] || { echo "dev.sh: PostgreSQL is not running and $data does not exist; start it, or set PGDATA_DIR" >&2; exit 1; }
  echo "dev.sh: starting PostgreSQL in $data (stop it with: pg_ctl -D $data stop)"
  LC_ALL=en_US.UTF-8 pg_ctl -D "$data" -l "$data/server.log" -w start >/dev/null
fi
[ "${DUO:-}" = 1 ] || [ "${WORLD:-}" = 1 ] || exec go run ./cmd/server

mkdir -p .data
players=d0000000000000000000000000000001,d0000000000000000000000000000002
trap 'kill $(jobs -p) 2>/dev/null' EXIT
trap 'exit 130' INT TERM
if [ "${DUO:-}" = 1 ]; then
  go build -o .data/ourtaiko-duo ./cmd/duo
  export DUO_INTERNAL_ADDR=127.0.0.1:50063 DUO_PUBLIC_URL="${DUO_PUBLIC_URL:-http://127.0.0.1:50062}"
  DUO_LISTEN_ADDR=127.0.0.1:50062 DUO_SITE_INTERNAL_URL="http://$DUO_INTERNAL_ADDR" \
    DUO_DEV_PLAYERS="${DUO_DEV_PLAYERS:-$players}" .data/ourtaiko-duo &
fi
if [ "${WORLD:-}" = 1 ]; then
  go build -o .data/ourtaiko-world ./cmd/world
  export WORLD_INTERNAL_ADDR=127.0.0.1:50065 WORLD_PUBLIC_URL="${WORLD_PUBLIC_URL:-http://127.0.0.1:50064}"
  export WORLD_ADMIN_URL=http://127.0.0.1:8087
  WORLD_LISTEN_ADDR=127.0.0.1:50064 WORLD_ADMIN_ADDR=127.0.0.1:8087 \
    WORLD_SITE_INTERNAL_URL="http://$WORLD_INTERNAL_ADDR" \
    WORLD_DEV_PLAYERS="${WORLD_DEV_PLAYERS:-$players}" .data/ourtaiko-world &
fi
go run ./cmd/server
