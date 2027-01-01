#!/usr/bin/env bash
# Every check of the Rust code, next to a real PostgreSQL, a real S3 storage and a real SFTP one: ./test.sh        Only some tests: ./test.sh -p sound
set -e
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")" && pwd)
docker network inspect omega-net >/dev/null 2>&1 || docker network create omega-net >/dev/null
running() { [ -n "$(docker ps -q -f "name=^$1\$")" ] || { docker rm -f "$1" >/dev/null 2>&1; false; }; }
running omega-db || docker run -d --name omega-db --network omega-net --memory 512m -e POSTGRES_USER=omega -e POSTGRES_PASSWORD=omega postgres:17-alpine -c fsync=off -c synchronous_commit=off >/dev/null
running omega-s3 || docker run -d --name omega-s3 --network omega-net --memory 600m --entrypoint sh chrislusf/seaweedfs -c \
	'echo "{\"identities\":[{\"name\":\"omega\",\"credentials\":[{\"accessKey\":\"omega\",\"secretKey\":\"omega-omega\"}],\"actions\":[\"Admin\",\"Read\",\"Write\",\"List\",\"Tagging\"]}]}" > /etc/s3.json; exec weed server -s3 -s3.config=/etc/s3.json -dir=/data -volume.max=20 -master.volumeSizeLimitMB=300' >/dev/null
bucket() { docker exec omega-s3 sh -c 'echo "s3.bucket.create -name music" | weed shell >/dev/null 2>&1; echo s3.bucket.list | weed shell 2>/dev/null' | grep -q "^ *music"; }
for _ in $(seq 30); do bucket && break; sleep 1; done
running omega-far || { docker build -q -t omega-proftpd "$(cygpath -m "$here" 2>/dev/null || echo "$here")/crates/store/tests/proftpd" >/dev/null && docker run -d --name omega-far --network omega-net --memory 200m omega-proftpd >/dev/null; }
export OMEGA_ARGS="--network omega-net -e TEST_DATABASE=postgres://omega:omega@omega-db/postgres -e TEST_S3=http://omega:omega-omega@omega-s3:8333/music -e TEST_PROFTPD=omega-far:2222"
[ $# -gt 0 ] || "$here/dev.sh" sh -ec 'cargo fmt --check; cargo clippy --workspace --all-targets --locked -- -D warnings'
"$here/dev.sh" cargo test --locked --no-fail-fast "${@:---workspace}"
