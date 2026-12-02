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
# mise and uv, which install the language versions a repository pins
# (mise.toml, .tool-versions, .python-version) into the run's home, and a
# few libraries Python projects commonly load at run time (WeasyPrint's
# Pango and HarfBuzz, PostgreSQL's client library; Chromium's dependencies
# above bring the rest). No language versions are installed here: a run
# gets those its repository asks for, and only those.
ARG MISE_VERSION=2026.12.0
ARG UV_VERSION=0.13.10
RUN apt-get update && apt-get install -y --no-install-recommends libpangoft2-1.0-0 libharfbuzz-subset0 libpq5 \
    && rm -rf /var/lib/apt/lists/* \
    && case "$(dpkg --print-architecture)" in \
        amd64) mise_arch=x64 mise_sum=b917962e5d89fb23b9b7ae313bcae836b8270f52a8627b2c62451bb36db0615c \
               uv_arch=x86_64 uv_sum=bf65ac1a0af10f92c522d91ac096c7c0a39657647b155577e7836c2cbbb4526c ;; \
        arm64) mise_arch=arm64 mise_sum=bb784e9341029db819b14cbcd18ab3b9ae3741e3b9d8cd7a1eefcbb3c0a9767e \
               uv_arch=aarch64 uv_sum=14590f644805a6234ffe071154340669e38137f38e60aa9629690119704107d2 ;; \
        *) echo "no mise and uv for $(dpkg --print-architecture)" >&2; exit 1 ;; \
       esac \
    && curl -fsSL -o /usr/local/bin/mise "https://github.com/jdx/mise/releases/download/v${MISE_VERSION}/mise-v${MISE_VERSION}-linux-${mise_arch}" \
    && echo "${mise_sum}  /usr/local/bin/mise" | sha256sum -c - \
    && chmod 755 /usr/local/bin/mise \
    && curl -fsSL -o /tmp/uv.tar.gz "https://github.com/astral-sh/uv/releases/download/${UV_VERSION}/uv-${uv_arch}-unknown-linux-gnu.tar.gz" \
    && echo "${uv_sum}  /tmp/uv.tar.gz" | sha256sum -c - \
    && tar -xzf /tmp/uv.tar.gz -C /usr/local/bin --strip-components=1 \
    && rm /tmp/uv.tar.gz
# Tools mise installs are found by every shell through its shims: those
# a run installs in its home, and those a repository's image has in
# /usr/local/share/mise. The repository's mise.toml is trusted, as the run
# works in it anyway, and .nvmrc and .python-version count as well.
ENV PATH=/home/node/.local/share/mise/shims:/usr/local/share/mise/shims:/home/node/.local/bin:$PATH \
    MISE_TRUSTED_CONFIG_PATHS=/work \
    MISE_IDIOMATIC_VERSION_FILE_ENABLE_TOOLS=node,python \
    MISE_YES=1
RUN mkdir -p /work && chown node:node /work
USER node
WORKDIR /work
