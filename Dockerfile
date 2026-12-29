# syntax=docker/dockerfile:1

# 1. Interfaccia
FROM --platform=$BUILDPLATFORM node:26-alpine AS web
WORKDIR /src
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

# 2. Gestionale
FROM --platform=$BUILDPLATFORM golang:1.27-trixie AS server
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/cmd ./cmd
COPY backend/internal ./internal
ARG VERSION=1.0.0
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X openregia/internal/core.Version=${VERSION}" -o /out/openregia ./cmd/openregia

# 3. Motore audio e strumenti (usata da sola per le prove: docker build --target base)
FROM savonet/liquidsoap:v2.4.7 AS base
USER root
# La versione di postgresql-client deve essere la stessa del database in docker-compose.yml.
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl ffmpeg postgresql-client-17 tzdata \
 && rm -rf /var/lib/apt/lists/* \
 && install -d -o liquidsoap -g liquidsoap /var/openregia \
 && install -d -m 0700 -o liquidsoap -g liquidsoap /certs
USER liquidsoap
WORKDIR /var/openregia

# 4. Immagine finale
FROM base
COPY --from=server /out/openregia /usr/local/bin/openregia
COPY --from=web /src/dist /app/web
ENV CERT_DIR=/certs
VOLUME /var/openregia
LABEL org.opencontainers.image.title="OpenRegia" org.opencontainers.image.description="Self-hosted web radio management" org.opencontainers.image.source="https://github.com/BranchScope/openregia" org.opencontainers.image.licenses="AGPL-3.0-or-later"
EXPOSE 8080 8443 8000 8001 2022
HEALTHCHECK --interval=30s --timeout=6s --start-period=90s --retries=3 CMD ["openregia", "healthcheck"]
ENTRYPOINT ["openregia"]
CMD ["serve"]
