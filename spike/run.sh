#!/bin/sh
# Runs one prompt through the ACP adapter inside a throwaway container.
# The container is removed after each call; work tree and agent session state
# live on two named volumes, so --resume tests "run = volume, not container".
#
#   ./run.sh "Create hello.txt with one line"
#   ./run.sh "What did you just create?" --resume <sessionId>
#   RUNTIME=runsc ./run.sh "..."        # gVisor, once installed
#   ./run.sh --clean                     # drop both volumes
set -eu
cd "$(dirname "$0")"

if [ "${1:-}" = "--clean" ]; then
  docker volume rm -f factory-spike-work factory-spike-home
  exit 0
fi
[ -f .env ] || { echo "Missing spike/.env, see .env.example" >&2; exit 1; }

docker run --rm -i \
  ${RUNTIME:+--runtime="$RUNTIME"} \
  --env-file .env \
  --memory 2g --cpus 2 \
  -v factory-spike-work:/work \
  -v factory-spike-home:/home/node \
  -v "$PWD/acp-client.mjs:/opt/acp-client.mjs:ro" \
  factory-spike node /opt/acp-client.mjs "$@"
