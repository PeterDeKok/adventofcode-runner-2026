# Builds the pinned guest kernel. Output (docker build -o DIR): bzImage, config.
FROM debian:trixie-slim@sha256:a72b4433de1cf7d6bae0c4cee74d0547f58601a643b3375f070c51600d63b6b2 AS build
RUN apt-get update \
 && apt-get install -y --no-install-recommends build-essential flex bison bc libelf-dev libssl-dev curl xz-utils ca-certificates \
 && rm -rf /var/lib/apt/lists/*
ARG KVER=6.6.162
ARG KSHA256=4aa89f3652fc131e5d39990f3bcd4b9e131028af3f315dbe83f3a8557dc06f06
RUN curl -fsSLo /linux.tar.xz "https://cdn.kernel.org/pub/linux/kernel/v6.x/linux-${KVER}.tar.xz" \
 && echo "${KSHA256}  /linux.tar.xz" | sha256sum -c - \
 && tar -xJf /linux.tar.xz -C / && mv "/linux-${KVER}" /linux && rm /linux.tar.xz
COPY aoc.config /aoc.config
WORKDIR /linux
ENV KBUILD_BUILD_TIMESTAMP="2026-01-01" KBUILD_BUILD_USER=aoc KBUILD_BUILD_HOST=aoc
RUN make ARCH=x86_64 tinyconfig >/dev/null \
 && scripts/kconfig/merge_config.sh -m .config /aoc.config >/dev/null \
 && make ARCH=x86_64 olddefconfig >/dev/null \
 && missing=$(grep -E '^CONFIG_[A-Z0-9_]+=y$' /aoc.config | while read -r l; do grep -qx "$l" .config || echo "$l"; done) \
 && { [ -z "$missing" ] || { echo "kernel config lost: $missing"; exit 1; }; } \
 && make ARCH=x86_64 -j"$(nproc)" bzImage >/dev/null
FROM scratch
COPY --from=build /linux/arch/x86/boot/bzImage /bzImage
COPY --from=build /linux/.config /config
