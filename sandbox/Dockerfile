# Default sandbox image: Node.js, git and an ACP agent adapter.
# Factory mounts its own runner binary into the container at start, so any
# image works as long as it has an ACP agent on PATH and a non-root user
# whose home is /home/node and who owns /work.
FROM node:24-bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends git ca-certificates curl ripgrep \
    && rm -rf /var/lib/apt/lists/*
# Docker, for a repository's Compose services. It starts only in sandboxes
# the host runs on gVisor with raw sockets (the runsc-docker runtime); the
# user node may use it. Inside gVisor, iptables works in its legacy form,
# and runc needs flags that Factory's binary adds: runc on the PATH is a
# link to it, mounted at start. The containerd image store fails to unmount
# its temporary mounts in gVisor, so images live in overlay2.
RUN install -m 0755 -d /etc/apt/keyrings \
    && curl -fsSL https://download.docker.com/linux/debian/gpg -o /etc/apt/keyrings/docker.asc \
    && echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/debian bookworm stable" \
        > /etc/apt/sources.list.d/docker.list \
    && apt-get update && apt-get install -y --no-install-recommends \
        docker-ce docker-ce-cli containerd.io docker-compose-plugin docker-buildx-plugin iptables \
    && rm -rf /var/lib/apt/lists/* \
    && update-alternatives --set iptables /usr/sbin/iptables-legacy \
    && update-alternatives --set ip6tables /usr/sbin/ip6tables-legacy \
    && usermod -aG docker node \
    && ln -s /factory/factory /usr/local/bin/runc \
    && mkdir -p /etc/docker \
    && printf '{"storage-driver": "overlay2", "features": {"containerd-snapshotter": false}}\n' > /etc/docker/daemon.json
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
