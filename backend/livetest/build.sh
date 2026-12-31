# What the tests need, built inside the Go container: the server, a caller, and the program for the computers that make the videos.
set -e
go build "$@" -o /out/ ./cmd/openregia ./livetest/caller
v=$(sed -n 's/^var Version = "\(.*\)"/\1/p' internal/core/app.go)
mkdir -p /out/programs
export CGO_ENABLED=0
for s in linux-$(go env GOARCH) windows-amd64; do
  GOOS=${s%-*} GOARCH=${s#*-} go build -ldflags "-s -w -X main.Version=$v" -o /tmp/p ./cmd/video && gzip -1 -n < /tmp/p > /out/programs/openregia-video-$s.gz
done
go build -ldflags "-s -w -X main.Version=0.0.1" -o /out/old-video ./cmd/video # to see it update itself
