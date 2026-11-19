# Spike image: Claude Code plus its ACP adapter. Not the final sandbox image.
FROM node:24-bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends git ca-certificates curl ripgrep \
    && rm -rf /var/lib/apt/lists/*
RUN npm install -g @agentclientprotocol/claude-agent-acp@0.109.0 @anthropic-ai/claude-code
RUN mkdir -p /work && chown node:node /work
USER node
WORKDIR /work
