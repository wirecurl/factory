#!/bin/sh
# Like run.sh, but the sandbox has no credential and no internet access.
# Its only way out is the proxy container, which holds the real credential.
set -eu
cd "$(dirname "$0")"
NET=factory-spike-net
PROXY=factory-spike-proxy

docker network inspect "$NET" >/dev/null 2>&1 || docker network create --internal "$NET" >/dev/null
if ! docker ps --format '{{.Names}}' | grep -qx "$PROXY"; then
  docker rm -f "$PROXY" >/dev/null 2>&1 || true
  docker run -d --name "$PROXY" --env-file .env -e PLACEHOLDER=sandbox-placeholder \
    -v "$PWD/proxy.mjs:/opt/proxy.mjs:ro" factory-spike node /opt/proxy.mjs >/dev/null
  docker network connect "$NET" "$PROXY"
fi
# gVisor does not resolve Docker's embedded DNS names on this setup, so use the proxy's IP.
PROXY_IP=$(docker inspect -f "{{(index .NetworkSettings.Networks \"$NET\").IPAddress}}" "$PROXY")

docker run --rm -i \
  ${RUNTIME:+--runtime="$RUNTIME"} \
  --network "$NET" \
  -e CLAUDE_CODE_OAUTH_TOKEN=sandbox-placeholder \
  -e ANTHROPIC_BASE_URL="http://$PROXY_IP:8080" \
  -e PROXY_IP="$PROXY_IP" \
  --memory 2g --cpus 2 \
  -v factory-spike-work:/work \
  -v factory-spike-home:/home/node \
  -v "$PWD/acp-client.mjs:/opt/acp-client.mjs:ro" \
  factory-spike "${@:-sh}"
