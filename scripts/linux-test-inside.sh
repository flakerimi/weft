#!/bin/sh
# The part of scripts/linux-test.sh that runs inside its golang containers,
# never on the Mac. Usage: linux-test-inside.sh build|db
#   build  as root, add git (for the tests that list files) and curl (for the
#          installer's tests) and a user; then, as that user, go vet and go
#          test every package but dbtest (cmd/weft with -short), and compile
#          dbtest's test binary, with no database running.
#   db     as that user, wait for the pod's databases and run that binary.
# The tests run as a user, not root, as on a CI runner: a test that makes a
# file read-only needs a write to it to fail.
set -eu
phase=${1:-}
case "$phase" in
build | db) ;;
*)
	echo "linux-test-inside: $phase is not a phase; scripts/linux-test.sh runs this with build or db." >&2
	exit 1
	;;
esac
if [ "$(id -u)" = 0 ]; then
	[ -f /run/.containerenv ] || [ -f /.dockerenv ] || {
		echo "linux-test-inside: run scripts/linux-test.sh; this part runs only in its containers." >&2
		exit 1
	}
	[ "$phase" = db ] || apk add --no-cache git curl >/dev/null
	adduser -D -u 1000 -h /home/weft weft
	[ "$phase" = db ] || chown -R weft /w
	exec su weft -s /bin/sh -c "sh /w/work/scripts/linux-test-inside.sh $phase"
fi

cd /w/work
if [ "$phase" = build ]; then
	git config --global --add safe.directory /w/work
	go version
	go vet ./...
	go test -count=1 -timeout 30m $(go list ./... | grep -v '/cmd/weft$')
	go test -count=1 -short -timeout 15m ./cmd/weft
	cd dbtest
	GOGC=50 go vet -p 1 ./...
	GOGC=50 go test -p 1 -c -o /w/dbtest.test .
	exit 0
fi

# The databases were started just before this container; wait for each, at
# most 2 minutes.
i=0
until nc -z 127.0.0.1 5432 && nc -z 127.0.0.1 3306; do
	i=$((i + 1))
	[ $i -lt 120 ] || {
		echo "linux-test: PostgreSQL or MySQL did not open its port in 2 minutes; check podman's memory with podman machine inspect." >&2
		exit 1
	}
	sleep 1
done
cd dbtest
/w/dbtest.test -test.count=1 -test.timeout=20m
