# What agents work in. Projects can bring their own instead.
FROM docker.io/library/node:22-bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends \
      git python3 python3-venv python3-pip make g++ curl ca-certificates procps iproute2 ripgrep \
    && rm -rf /var/lib/apt/lists/* && mkdir -p /work && chown node:node /work
COPY claude link flume /usr/local/bin/
USER node
WORKDIR /work
