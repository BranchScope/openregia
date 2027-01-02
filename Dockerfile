# syntax=docker/dockerfile:1
ARG VERSION=1.20.1

# 1. Interface
FROM --platform=$BUILDPLATFORM node:26-alpine AS web
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
COPY locales /src/locales
COPY docs /src/docs
RUN npm run build

# 2. Server. What it takes from others is most of the work: it is compiled before our code, and again only when that list changes.
FROM --platform=$BUILDPLATFORM golang:1.27-trixie AS modules
WORKDIR /src
ENV CGO_ENABLED=0
COPY backend/go.mod backend/go.sum ./
RUN go mod download

FROM modules AS code
COPY backend/cmd ./cmd
COPY backend/internal ./internal
ARG TARGETOS TARGETARCH
# A list for the server and one for each computer the videos can be made on
RUN mkdir -p /others/video && others() { GOOS=${1%-*} GOARCH=${1#*-} go list -deps -f '{{if not (and .Module .Module.Main)}}{{.ImportPath}}{{end}}' "$2" | grep -vx unsafe; } \
 && others $TARGETOS-$TARGETARCH ./cmd/openregia > /others/server \
 && for s in windows-amd64 darwin-arm64 darwin-amd64 linux-amd64 linux-arm64; do others $s ./cmd/video > /others/video/$s || exit 1; done

FROM modules AS server
ARG TARGETOS TARGETARCH
COPY --from=code /others/server /
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath $(cat /server)
COPY backend/cmd ./cmd
COPY backend/internal ./internal
ARG VERSION
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X openregia/internal/core.Version=${VERSION}" -o /out/openregia ./cmd/openregia

# The program that makes the videos on somebody's computer: see backend/cmd/video
FROM modules AS programs
COPY --from=code /others/video /others
RUN for s in $(ls /others); do GOOS=${s%-*} GOARCH=${s#*-} go build -trimpath $(cat /others/$s) || exit 1; done
COPY backend/cmd ./cmd
COPY backend/internal ./internal
ARG VERSION
RUN mkdir -p /out && for s in $(ls /others); do \
      GOOS=${s%-*} GOARCH=${s#*-} go build -trimpath -ldflags "-s -w -X main.Version=${VERSION}" -o /tmp/p ./cmd/video && gzip -9 -n < /tmp/p > /out/openregia-video-$s.gz || exit 1; \
    done

# 3. Speech recognition (whisper.cpp), for the words of the short videos: it uses whatever the processor offers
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

# 4. The sound of the live video: see sound/aac.c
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

# 5. Audio engine and tools (also used on its own by the tests: docker build --target base)
FROM savonet/liquidsoap:v2.4.7 AS base
USER root
# The postgresql-client version must match the database in docker-compose.yml. The last three packages let the graphics cards of Intel and AMD
# make the live videos; what NVIDIA needs comes from its driver, on the server.
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl ffmpeg fonts-dejavu-core fonts-droid-fallback fonts-nanum postgresql-client-17 quickjs tzdata \
    $([ "$(dpkg --print-architecture)" != amd64 ] || echo intel-media-va-driver libmfx-gen1.2 mesa-va-drivers) \
 && rm -rf /var/lib/apt/lists/* \
 && find /usr/share/fonts/truetype/nanum -type f ! -name NanumGothic.ttf ! -name NanumGothicBold.ttf -delete \
 && install -d -o liquidsoap -g liquidsoap /var/openregia \
 && install -d -m 0700 -o liquidsoap -g liquidsoap /certs /bots /keys \
 && install -d -o liquidsoap -g liquidsoap /updates /carrier
# For who has moved to PostgreSQL 18: an older pg_dump refuses it. psql 17 talks to both.
COPY --from=postgres:18-trixie /usr/lib/postgresql/18/bin/pg_dump /usr/lib/postgresql/18/bin/pg_restore /usr/lib/postgresql/18/bin/
COPY --from=speech /out /opt/whisper
COPY --from=aac /out /opt/aac
USER liquidsoap
WORKDIR /var/openregia

# 6. Final image
FROM base
# The corrections that Debian released since the steps above were built. The version makes this run again at every
# release, in a layer of its own: whoever updates doesn't have to download everything again.
ARG VERSION
USER root
RUN echo "${VERSION}" > /dev/null && apt-get update && apt-get upgrade -y --no-install-recommends && rm -rf /var/lib/apt/lists/* /var/log/apt /var/log/dpkg.log /var/cache/debconf/*-old
USER liquidsoap
COPY --from=server /out/openregia /usr/local/bin/openregia
COPY --from=programs /out /app/programs
COPY --from=web /src/frontend/dist /app/web
COPY locales /app/locales
ENV CERT_DIR=/certs
VOLUME /var/openregia
LABEL org.opencontainers.image.title="OpenRegia" org.opencontainers.image.description="Self-hosted web radio management" org.opencontainers.image.source="https://github.com/BranchScope/openregia" org.opencontainers.image.licenses="AGPL-3.0-or-later"
EXPOSE 8080 8443 8000 8000/udp 8001 2022
# Each check is a new process: often while it starts, then once a minute.
HEALTHCHECK --interval=60s --start-interval=2s --start-period=90s --timeout=6s --retries=3 CMD ["openregia", "healthcheck"]
ENTRYPOINT ["openregia"]
CMD ["serve"]
