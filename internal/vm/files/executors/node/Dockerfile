# Node executor (LTS; TypeScript runs with Node's built-in type stripping).
# Plain on purpose: the image pipeline adds the guest agent and aoc settings.
FROM node:24-trixie-slim@sha256:af02d57b57719b9657a45199a79264a9437940cd55b3c7b3fc99615654f124a0
RUN apt-get update && apt-get install -y --no-install-recommends make && rm -rf /var/lib/apt/lists/*
