# Go executor. Plain on purpose: the image pipeline adds the guest agent and
# the aoc settings, so this stays an ordinary, pinned Dockerfile.
FROM golang:1.27-trixie@sha256:f18c3d73a184fb0582828510722e723b63a93f7188d11dd223d9be6f6880e65d
RUN apt-get update && apt-get install -y --no-install-recommends make && rm -rf /var/lib/apt/lists/*
