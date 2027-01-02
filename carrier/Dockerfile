# The carrier keeps the lives connected to the platforms while OpenRegia is updated: backend/internal/carry.
# Its image has a number of its own, carry.Protocol, and is built again only when that changes: an update of OpenRegia then
# leaves it running. Build it from the root of the repository: docker build -f carrier/Dockerfile .
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS program
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
COPY backend/cmd/carrier cmd/carrier
COPY backend/internal/carry internal/carry
COPY backend/internal/flv internal/flv
COPY backend/internal/guard internal/guard
COPY backend/internal/visitor internal/visitor
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /carrier ./cmd/carrier

# FFmpeg with nothing but what it takes to send a video over RTMP: the same version OpenRegia uses, in 5 MB instead of 500.
FROM alpine:3.25 AS ffmpeg
RUN apk add --no-cache build-base linux-headers openssl-dev openssl-libs-static xz
WORKDIR /src
ADD --checksum=sha256:d1406dea139dba8b99409d78222272fe25fe30cc5dad7e11c70874f45e4ed17f https://ffmpeg.org/releases/ffmpeg-7.1.6.tar.xz ffmpeg.tar.xz
RUN tar -xJf ffmpeg.tar.xz --strip-components=1 && ./configure --disable-everything --disable-autodetect --disable-doc --disable-x86asm --disable-ffplay --disable-ffprobe \
    --enable-version3 --enable-openssl --enable-static --disable-shared --extra-ldflags=-static --pkg-config-flags=--static \
    --enable-protocol=pipe,tcp,tls,rtmp,rtmps --enable-demuxer=flv --enable-muxer=flv --enable-parser=h264,hevc,av1,aac --enable-decoder=h264,aac \
    --enable-bsf=aac_adtstoasc,h264_mp4toannexb,extract_extradata,null >/dev/null \
 && make -j"$(nproc)" ffmpeg >/dev/null 2>&1 && strip ffmpeg

FROM alpine:3.25 AS files
RUN install -d -m 0755 -o 100 -g 101 /out/carrier && install -d -m 0755 /out/etc && echo 'carrier:x:100:101::/:/sbin/nologin' > /out/etc/passwd

FROM scratch
LABEL org.opencontainers.image.source=https://github.com/BranchScope/openregia org.opencontainers.image.licenses=AGPL-3.0-only
COPY --from=files /out /
COPY --from=ffmpeg /src/ffmpeg /src/COPYING.LGPLv3 /bin/
COPY --from=program /carrier /bin/carrier
ENV PATH=/bin
USER 100:101
HEALTHCHECK --interval=15s --timeout=4s --start-period=10s --start-interval=1s CMD ["/bin/carrier", "check"]
ENTRYPOINT ["/bin/carrier"]
