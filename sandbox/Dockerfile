# Default sandbox image: Node.js, git and an ACP agent adapter.
# Factory mounts its own runner binary into the container at start, so any
# image works as long as it has an ACP agent on PATH and a non-root user
# whose home is /home/node and who owns /work.
FROM node:24-bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends git ca-certificates curl ripgrep \
    && rm -rf /var/lib/apt/lists/*
RUN npm install -g @agentclientprotocol/claude-agent-acp@0.109.0
# A headless Chromium and the system libraries it needs, so agents can look
# at the interfaces they build (Playwright). Agents have no root rights and
# could not install the libraries themselves. Projects that pin another
# Playwright version download their own browser into the same place.
ENV PLAYWRIGHT_BROWSERS_PATH=/ms-playwright
RUN npx -y playwright@1 install --with-deps chromium \
    && chmod -R a+rwX /ms-playwright && rm -rf /var/lib/apt/lists/* /root/.npm
RUN mkdir -p /work && chown node:node /work
USER node
WORKDIR /work
