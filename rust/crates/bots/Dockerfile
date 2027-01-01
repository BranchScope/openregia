# Optional part of OpenRegia: it joins the calls of Telegram and Discord to play the station there, and reads announcements aloud.
#   docker build -f rust/crates/bots/Dockerfile rust

# What the voices need: eSpeak NG says how words are pronounced (the version that Piper uses), ONNX Runtime does the sums.
FROM debian:trixie-slim AS voices
RUN apt-get update && apt-get install -y --no-install-recommends cmake g++ libsonic-dev make
ADD https://github.com/espeak-ng/espeak-ng.git#724808c5a83f9ef95fdd0db886ba7ba537ff224a /e
RUN cmake -S /e -B /b -DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=ON -DENABLE_TESTS=OFF -DUSE_ASYNC=OFF -DUSE_MBROLA=OFF -DUSE_LIBSONIC=OFF -DUSE_LIBPCAUDIO=OFF \
       -DUSE_KLATT=OFF -DUSE_SPEECHPLAYER=OFF -DCMAKE_INSTALL_PREFIX=/i -DCMAKE_INSTALL_LIBDIR=lib \
 && cmake --build /b -j4 && cmake --install /b && mkdir -p /voices && cp -L /i/lib/libespeak-ng.so /voices/ && strip /voices/libespeak-ng.so \
 && cd /i/share && for f in espeak-ng-data/*_dict; do case "$f" in */de_*|*/en_*|*/es_*|*/fr_*|*/it_*|*/nl_*|*/pl_*|*/pt_*|*/ro_*|*/ru_*|*/uk_*) ;; *) rm "$f" ;; esac; done \
 && rm -rf espeak-ng-data/voices && cp -r espeak-ng-data /voices/
FROM voices AS onnx-amd64
ADD --checksum=sha256:bb169b7e374731730d2ae406fb39de7be4b315f413a9132efe896261c31bb503 https://github.com/microsoft/onnxruntime/releases/download/v1.32.0/onnxruntime-linux-x64-1.32.0.tgz /o.tgz
FROM voices AS onnx-arm64
ADD --checksum=sha256:81a46251dd90da4122f4b9ceb4433f836fbc79ee1eddffca7c09033af81a1939 https://github.com/microsoft/onnxruntime/releases/download/v1.32.0/onnxruntime-linux-aarch64-1.32.0.tgz /o.tgz
ARG TARGETARCH
FROM onnx-$TARGETARCH AS libraries
RUN tar -xzf /o.tgz --strip-components=1 -C /tmp && cp -L /tmp/lib/libonnxruntime.so /voices/

FROM --platform=$BUILDPLATFORM rust:1-slim-trixie AS program
ARG TARGETARCH
RUN apt-get update && apt-get install -y --no-install-recommends cmake g++ make pkg-config $([ "$TARGETARCH" != arm64 ] || [ "$(dpkg --print-architecture)" = arm64 ] || echo g++-aarch64-linux-gnu) \
 && rustup target add "$([ "$TARGETARCH" = arm64 ] && echo aarch64 || echo x86_64)-unknown-linux-gnu"
ENV CARGO_TARGET_AARCH64_UNKNOWN_LINUX_GNU_LINKER=aarch64-linux-gnu-gcc
WORKDIR /src
COPY Cargo.toml Cargo.lock ./
COPY crates ./crates
RUN --mount=type=cache,target=/usr/local/cargo/registry --mount=type=cache,target=/src/target \
    t="$([ "$TARGETARCH" = arm64 ] && echo aarch64 || echo x86_64)-unknown-linux-gnu" && cargo build --release --locked --target "$t" -p bots && install -D "target/$t/release/openregia-bots" /out/openregia-bots

FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates tini && rm -rf /var/lib/apt/lists/* && install -d -m 0700 -o 100 -g 101 /bots
# The corrections that Debian released since the step above was built, at every version of OpenRegia
ARG VERSION=
RUN echo "${VERSION}" > /dev/null && apt-get update && apt-get upgrade -y --no-install-recommends && rm -rf /var/lib/apt/lists/*
COPY --from=libraries /voices /opt/voices
COPY --from=program /out/openregia-bots /usr/local/bin/
USER 100:101
WORKDIR /tmp
# The library that runs the voices would tell Microsoft how it is used
ENV ORT_DISABLE_TELEMETRY=1
ENTRYPOINT ["tini", "--", "openregia-bots"]
