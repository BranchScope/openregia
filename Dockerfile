# syntax=docker/dockerfile:1
# The image of OpenRegia. The carrier, the bots and the updater have theirs: see their folders.
ARG VERSION=2.0.0-dev

# 1. Interface
FROM --platform=$BUILDPLATFORM node:26-alpine AS web
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
COPY locales /src/locales
RUN npm run build

# 2. Speech recognition (whisper.cpp), for the words of the short videos: it uses whatever the processor offers
FROM --platform=$BUILDPLATFORM golang:1.27-trixie AS speech
ARG TARGETARCH
RUN apt-get update && apt-get install -y --no-install-recommends cmake g++ $([ "$TARGETARCH" != arm64 ] || [ "$(dpkg --print-architecture)" = arm64 ] || echo g++-aarch64-linux-gnu)
ADD https://github.com/ggml-org/whisper.cpp.git#v1.9.6 /w
WORKDIR /w
RUN if [ "$TARGETARCH" = arm64 ] && [ "$(uname -m)" != aarch64 ]; then cross="-DCMAKE_SYSTEM_NAME=Linux -DCMAKE_SYSTEM_PROCESSOR=aarch64 -DCMAKE_C_COMPILER=aarch64-linux-gnu-gcc -DCMAKE_CXX_COMPILER=aarch64-linux-gnu-g++"; fi \
 && cmake -B b -DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=ON -DGGML_NATIVE=OFF -DGGML_BACKEND_DL=ON -DGGML_CPU_ALL_VARIANTS=ON -DGGML_OPENMP=OFF \
    -DWHISPER_BUILD_TESTS=OFF -DWHISPER_BUILD_SERVER=OFF -DCMAKE_INSTALL_RPATH='$ORIGIN' -DCMAKE_BUILD_WITH_INSTALL_RPATH=ON $cross \
 && cmake --build b -j "$(nproc)" \
 && mkdir /out && cp -a b/bin/whisper-cli LICENSE /out/ && find b -name '*.so*' ! -name 'libparakeet*' -exec cp -a {} /out/ \;

# 3. AAC: a program of its own, see sound/aac.c
FROM --platform=$BUILDPLATFORM golang:1.27-trixie AS aac
ARG TARGETARCH
RUN apt-get update && apt-get install -y --no-install-recommends cmake g++ $([ "$TARGETARCH" != arm64 ] || [ "$(dpkg --print-architecture)" = arm64 ] || echo g++-aarch64-linux-gnu)
ADD https://github.com/mstorsjo/fdk-aac.git#v2.0.3 /f
COPY sound/aac.c /s/
WORKDIR /f
RUN if [ "$TARGETARCH" = arm64 ] && [ "$(uname -m)" != aarch64 ]; then to=aarch64-linux-gnu-; cross="-DCMAKE_SYSTEM_NAME=Linux -DCMAKE_SYSTEM_PROCESSOR=aarch64 -DCMAKE_C_COMPILER=${to}gcc -DCMAKE_CXX_COMPILER=${to}g++"; fi \
 && cmake -B b -DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=OFF -DBUILD_PROGRAMS=OFF -DCMAKE_INSTALL_PREFIX=/i -DCMAKE_INSTALL_LIBDIR=lib $cross \
 && cmake --build b -j "$(nproc)" && cmake --install b >/dev/null \
 && mkdir /out && ${to}g++ -O2 -Wall -Wextra -Wno-unused-function -I/i/include -o /out/aac -x c /s/aac.c -x none /i/lib/libfdk-aac.a -lm -static-libstdc++ -static-libgcc && cp NOTICE /out/

# 4. The tools (also used on its own by the tests: docker build --target base)
FROM debian:trixie-slim AS base
# The user has the numbers of the one of 1.x: the files on the volumes stay its own.
# The postgresql-client version must match the database in docker-compose.yml.
RUN groupadd -g 101 openregia && useradd -u 100 -g 101 -d /var/openregia -s /usr/sbin/nologin openregia \
 && apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl ffmpeg fonts-dejavu-core fonts-droid-fallback fonts-nanum postgresql-client-17 quickjs tzdata \
 && rm -rf /var/lib/apt/lists/* \
 && find /usr/share/fonts/truetype/nanum -type f ! -name NanumGothic.ttf ! -name NanumGothicBold.ttf -delete \
 && install -d -o openregia -g openregia /var/openregia /updates /carrier \
 && install -d -m 0700 -o openregia -g openregia /certs /bots /keys
COPY --from=speech /out /opt/whisper
COPY --from=aac /out /opt/aac
USER openregia
WORKDIR /var/openregia

# 5. Server
FROM --platform=$BUILDPLATFORM rust:1-slim-trixie AS server
ARG TARGETARCH
RUN apt-get update && apt-get install -y --no-install-recommends cmake g++ make pkg-config $([ "$TARGETARCH" != arm64 ] || [ "$(dpkg --print-architecture)" = arm64 ] || echo g++-aarch64-linux-gnu) \
 && rustup target add "$([ "$TARGETARCH" = arm64 ] && echo aarch64 || echo x86_64)-unknown-linux-gnu"
ARG VERSION
ENV OPENREGIA_VERSION=${VERSION} CARGO_TARGET_AARCH64_UNKNOWN_LINUX_GNU_LINKER=aarch64-linux-gnu-gcc
WORKDIR /src/rust
COPY apps /src/apps
COPY rust/Cargo.toml rust/Cargo.lock ./
COPY rust/crates ./crates
RUN --mount=type=cache,target=/usr/local/cargo/registry --mount=type=cache,target=/src/rust/target \
    t="$([ "$TARGETARCH" = arm64 ] && echo aarch64 || echo x86_64)-unknown-linux-gnu" && cargo build --release --locked --target "$t" -p openregia && install -D "target/$t/release/openregia" /out/openregia

# 6. The program for the computers of people, for every system: one compiler makes them all
FROM --platform=$BUILDPLATFORM rust:1-slim-trixie AS cross
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl g++ make xz-utils \
 && case $(uname -m) in \
      x86_64) sum=3581863e3cbcfd0fce0efc682ce7e9e93da96668a977791d356a26d2a7e9b17a ;; \
      aarch64) sum=a1546d5646eb184437918d6635ca6b762a0e889eac09cef720ee7a1ed3fe7795 ;; \
    esac \
 && curl -fsSL -o /zig.tar.xz "https://ziglang.org/download/0.17.1/zig-$(uname -m)-linux-0.17.1.tar.xz" && echo "$sum  /zig.tar.xz" | sha256sum -c - \
 && mkdir /opt/zig && tar -xJf /zig.tar.xz -C /opt/zig --strip-components=1 && rm /zig.tar.xz && ln -s /opt/zig/zig /usr/local/bin/zig \
 && cargo install --locked --version 0.25.1 cargo-zigbuild \
 && rustup target add x86_64-pc-windows-gnu aarch64-apple-darwin x86_64-apple-darwin x86_64-unknown-linux-musl aarch64-unknown-linux-musl

FROM cross AS programs
ARG VERSION
ENV OPENREGIA_VERSION=${VERSION}
WORKDIR /src
COPY rust/programs.sh rust/Cargo.toml rust/Cargo.lock ./
COPY rust/crates ./crates
RUN --mount=type=cache,target=/usr/local/cargo/registry --mount=type=cache,id=programs,target=/src/target ./programs.sh /out

# 7. Final image
FROM base
ARG VERSION
USER root
RUN echo "${VERSION}" > /dev/null && apt-get update && apt-get upgrade -y --no-install-recommends && rm -rf /var/lib/apt/lists/* /var/log/apt /var/log/dpkg.log /var/cache/debconf/*-old
USER openregia
COPY --from=server /out/openregia /usr/local/bin/openregia
COPY --from=web /src/frontend/dist /app/web
COPY locales /app/locales
COPY --from=programs /out /app/programs
ENV CERT_DIR=/certs
VOLUME /var/openregia
LABEL org.opencontainers.image.title="OpenRegia" org.opencontainers.image.description="Self-hosted web radio management" org.opencontainers.image.source="https://github.com/BranchScope/openregia" org.opencontainers.image.licenses="AGPL-3.0-or-later"
EXPOSE 8080 8443 8000 8000/udp 8001 2022
HEALTHCHECK --interval=60s --start-interval=2s --start-period=90s --timeout=6s --retries=3 CMD ["openregia", "healthcheck"]
ENTRYPOINT ["openregia"]
CMD ["serve"]
