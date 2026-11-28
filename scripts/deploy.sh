#!/usr/bin/env bash
# Runs on the deployment host. Usage: ./scripts/deploy.sh <image:tag>
# Pulls the image, restarts the bot, waits for the healthcheck and rolls back
# to the previous image when the new one does not become healthy.
set -euo pipefail

image="${1:?usage: deploy.sh <image:tag>}"
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

state_file=".current_image"
previous="$(cat "$state_file" 2>/dev/null || true)"

echo "==> deploying $image"
printf '%s' "$image" > "$state_file"
export BOT_IMAGE="$image"

docker compose pull bot
# --no-deps keeps an externally managed WuzAPI untouched.
docker compose up -d --no-deps --remove-orphans bot

echo "==> waiting for healthcheck"
for attempt in $(seq 1 30); do
  if docker compose exec -T bot /app/bot -healthcheck >/dev/null 2>&1; then
    echo "==> healthy after ${attempt} attempt(s)"
    exit 0
  fi
  sleep 2
done

echo "!! new image is unhealthy" >&2
docker compose logs --tail=80 bot >&2 || true

if [ -n "$previous" ]; then
  echo "==> rolling back to $previous" >&2
  printf '%s' "$previous" > "$state_file"
  export BOT_IMAGE="$previous"
  docker compose pull bot || true
  docker compose up -d --no-deps bot || true
fi

exit 1
