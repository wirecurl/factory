# Default sandbox image: Node.js, git and an ACP agent adapter.
# Factory mounts its own runner binary into the container at start, so any
# image works as long as it has an ACP agent on PATH and a non-root user
# whose home is /home/node and who owns /work.
FROM node:24-bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends git ca-certificates curl ripgrep \
    && rm -rf /var/lib/apt/lists/*
RUN npm install -g @agentclientprotocol/claude-agent-acp@0.109.0
RUN mkdir -p /work && chown node:node /work
USER node
WORKDIR /work
