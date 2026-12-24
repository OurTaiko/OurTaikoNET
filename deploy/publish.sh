#!/usr/bin/env bash
# Runs on the server, sent by the deploy and rollback workflows: loads the image they
# uploaded and replaces the site's container with it, and those that keep rooms in memory
# (Multi-Enso's `rooms`, remote two-player play's `duo`, world mode's `world`) when they changed.
#
#   DEPLOY_REVISION       full commit SHA the image was built from
#   DEPLOY_IMAGE_SHA256   checksum of the uploaded archive
#   DEPLOY_ROOMS          true: replace Multi-Enso's container as well, after the rounds under
#                         way have ended (at most DEPLOY_ROOMS_WAIT, default 20m)
#   DEPLOY_DUO            true: the same for remote two-player play's
#   DEPLOY_WORLD          true: the same for world mode's
#   DEPLOY_BASE_PATH      default /opt/ourtaiko-net
#
# The archive and the Compose file are in $base/incoming/$revision/.
set -euo pipefail
base=${DEPLOY_BASE_PATH:-/opt/ourtaiko-net}
revision=${DEPLOY_REVISION:-}
[[ "$revision" =~ ^[0-9a-f]{40}$ ]] || { echo 'DEPLOY_REVISION must be a full Git commit SHA'; exit 1; }
[[ "${DEPLOY_IMAGE_SHA256:-}" =~ ^[0-9a-f]{64}$ ]] || { echo 'DEPLOY_IMAGE_SHA256 must be a SHA-256'; exit 1; }
incoming="$base/incoming/$revision"
archive="$incoming/net-image.tar.gz"

# One publish at a time, automatic or by hand.
exec 9>"$base/publish.lock"
flock -n 9 || { echo 'Another OurTaikoNet deployment is running'; exit 1; }

rooms=${DEPLOY_ROOMS:-false} duo=${DEPLOY_DUO:-false} world=${DEPLOY_WORLD:-false}
compose=(sudo -n docker compose -f "$base/compose.production.yml")
# The services to replace beside the site. Of each, the container and its image are named
# ourtaiko-net-<service> and the program in it ourtaiko-<service>.
live=()
if [ "$rooms" = true ]; then live+=(rooms); fi
if [ "$duo" = true ]; then live+=(duo); fi
if [ "$world" = true ]; then live+=(world); fi
# Found out before anything has changed (deploy/server/update-ci-sudoers.sh allows it).
for service in ${live[@]+"${live[@]}"}; do
  if ! sudo -n -l docker compose -f "$base/compose.production.yml" up -d --wait --no-deps "$service" >/dev/null; then
    echo "This server does not let the deploy account publish the service $service: run deploy/server/update-ci-sudoers.sh"
    exit 1
  fi
done

exists() { sudo -n docker container inspect "ourtaiko-net-$1" --format '{{.Id}}' >/dev/null 2>&1; }

# Lets the songs under way end, then replaces the service's container.
publish_service() {
  local service=$1 name="ourtaiko-net-$1"
  if exists "$service"; then
    sudo -n docker exec "$name" "ourtaiko-$service" drain -wait "${DEPLOY_ROOMS_WAIT:-20m}" \
      || echo "$name could not be asked to wait for its rounds; replacing it anyway"
  fi
  "${compose[@]}" up -d --wait --no-deps "$service" || { echo "$name did not come up"; return 1; }
  sudo -n docker image ls "$name" --format '{{.Tag}}' | while read -r tag; do
    if [ "$tag" != release ] && [ "$tag" != "$revision" ] && [ "$tag" != '<none>' ]; then
      sudo -n docker image rm "$name:$tag" >/dev/null || true
    fi
  done
}

# Publishes several at once: each may wait for its own rounds. One that fails does not cut the
# others short; the release fails once all are done.
publish_services() {
  local service pid pids=() failed=0
  for service in "$@"; do
    publish_service "$service" &
    pids+=("$!")
  done
  for pid in ${pids[@]+"${pids[@]}"}; do wait "$pid" || failed=1; done
  return "$failed"
}

actual=$(sha256sum -- "$archive")
test "${actual%% *}" = "$DEPLOY_IMAGE_SHA256" || { echo 'Image archive checksum mismatch'; exit 1; }
sudo -n docker load < "$archive"
label=$(sudo -n docker image inspect "ourtaiko-net:$revision" --format '{{ index .Config.Labels "org.opencontainers.image.revision" }}')
test "$label" = "$revision" || { echo 'Image revision mismatch'; exit 1; }
sudo -n docker tag "ourtaiko-net:$revision" ourtaiko-net:release
install -m 0644 "$incoming/compose.production.yml" "$base/compose.production.yml"

# The rooms go first: the site tells the game which protocol they speak, so it must not name
# one they do not know yet. One that is not there yet goes after the site, whose port it may take
# over.
present=() new=()
for service in ${live[@]+"${live[@]}"}; do
  sudo -n docker tag "ourtaiko-net:$revision" "ourtaiko-net-$service:$revision"
  sudo -n docker tag "ourtaiko-net:$revision" "ourtaiko-net-$service:release"
  if exists "$service"; then present+=("$service"); else new+=("$service"); fi
done
publish_services ${present[@]+"${present[@]}"}
"${compose[@]}" up -d --wait --no-deps net
curl -fsS http://127.0.0.1:8096/readyz
publish_services ${new[@]+"${new[@]}"}
echo "Published OurTaikoNet $revision (rooms: $rooms, duo: $duo, world: $world)"

rm -f -- "$archive" "$incoming/compose.production.yml"
rmdir -- "$incoming"
# Every published image is kept in ourtaiko-private (net/images/<commit>.tar.gz) for
# rollback.yml, not here: drop every other local tag; Docker deletes an image with its last tag.
sudo -n docker image ls ourtaiko-net --format '{{.Tag}}' | while read -r tag; do
  if [ "$tag" != release ] && [ "$tag" != "$revision" ] && [ "$tag" != '<none>' ]; then
    sudo -n docker image rm "ourtaiko-net:$tag" >/dev/null || true
  fi
done
