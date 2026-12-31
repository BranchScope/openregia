# Where the Rust server is built and tested: ./dev.sh cargo test
FROM golang:1.27-trixie AS aac
RUN apt-get update && apt-get install -y --no-install-recommends cmake g++
ADD https://github.com/mstorsjo/fdk-aac.git#v2.0.3 /f
COPY sound/aac.c /s/
RUN cmake -S /f -B /b -DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=OFF -DCMAKE_INSTALL_PREFIX=/i -DCMAKE_INSTALL_LIBDIR=lib && cmake --build /b -j4 --target install \
 && mkdir /out && g++ -O2 -I/i/include -o /out/aac -x c /s/aac.c -x none /i/lib/libfdk-aac.a -lm -static-libstdc++ -static-libgcc

FROM rust:1-slim-trixie
RUN apt-get update && apt-get install -y --no-install-recommends cmake g++ make pkg-config ffmpeg curl ca-certificates postgresql-client openssh-server python3 python3-numpy fonts-dejavu-core tzdata \
 && rustup component add clippy rustfmt
COPY --from=aac /out /opt/aac
WORKDIR /src/rust
