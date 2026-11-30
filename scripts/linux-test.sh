#!/bin/sh
# Run the Go tests on Linux, in podman, while GitHub CI is off (the owner's
# decision of 2026-11-30): go vet and go test of every package, cmd/weft with
# -short (its full tests drive npm and Chrome, which run on the Mac), and
# dbtest against PostgreSQL 18 and MySQL 8.4.
#
# Everything runs from images already pulled (--pull=never):
#   docker.io/library/golang:1.26-alpine, docker.io/library/postgres:18-alpine
#   and docker.io/library/mysql:8.4.
# The podman machine has 2 GB of memory, and compiling modernc.org/sqlite
# takes most of it, so the work is in two phases: first every test but
# dbtest, and dbtest compiled, with no database running; then the databases
# start and the compiled dbtest runs against them. The phases share one
# volume made for this run; it, the pod and every container are removed when
# the script ends, even on a failure or Ctrl-C, so nothing stays on disk.
# The tree is copied in (no node_modules, .worktrees or site releases), so
# nothing here is written to. The page builds Go embeds must exist first:
# scripts/playground.sh build, scripts/site.sh build and
# pnpm --filter weft-bench build.
# Usage: scripts/linux-test.sh
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"

fail() {
	echo "linux-test: $1" >&2
	exit 1
}

[ $# -eq 0 ] || fail "$1 is not taken; usage: scripts/linux-test.sh."
command -v podman >/dev/null 2>&1 || fail "podman is not on PATH; install podman, or run the Go tests on the Mac only."
go_image=docker.io/library/golang:1.26-alpine
pg_image=docker.io/library/postgres:18-alpine
my_image=docker.io/library/mysql:8.4
for image in "$go_image" "$pg_image" "$my_image"; do
	podman image exists "$image" || fail "podman has no $image; pull it once with podman pull $image."
done
for built in playground/web/dist site-src/dist bench/weft/dist; do
	[ -d "$built" ] || fail "$built is missing; run scripts/playground.sh build, scripts/site.sh build and pnpm --filter weft-bench build first."
done

run=weft-linux-test-$$
cleanup() {
	podman pod rm -f "$run" >/dev/null 2>&1 || true
	podman rm -f "$run-build" >/dev/null 2>&1 || true
	podman volume rm -f "$run" >/dev/null 2>&1 || true
}
trap cleanup EXIT INT TERM
podman volume create --label weft-linux-test="$run" "$run" >/dev/null

# Phase 1. In a worktree .git is a file naming the main checkout, which the
# container cannot reach, so it is left out there (the tests that read git
# skip). COPYFILE_DISABLE keeps macOS tar from adding AppleDouble ._* files,
# which Go and the docs tests would read as source; ._* already on disk (an
# external volume keeps them) are left out too.
skip_git=
[ -d "$root/.git" ] || skip_git=--exclude=./.git
COPYFILE_DISABLE=1 tar -C "$root" -cf - $skip_git --exclude='._*' \
	--exclude=./node_modules --exclude='*/node_modules' --exclude=./.worktrees \
	--exclude=./site/releases --exclude=./site/pushed \
	--exclude=./coord.md --exclude=./findings.md . |
	podman run -i --rm --pull=never --name "$run-build" -v "$run:/w" \
		-e GOFLAGS=-buildvcs=false -e GOPATH=/w/cache/go -e GOCACHE=/w/cache/build \
		"$go_image" sh -euc 'mkdir -p /w/work /w/cache && tar -C /w/work -xf - && exec sh /w/work/scripts/linux-test-inside.sh build'

# Phase 2. The Go container reaches the databases at 127.0.0.1 in the pod,
# which the postgres image would trust without a password, so its host lines
# ask for one, as they do for the dbtest harness on the Mac.
podman pod create --name "$run" --label weft-linux-test="$run" >/dev/null
podman run -d --rm --pull=never --pod "$run" --name "$run-pg" -v /var/lib/postgresql \
	-e POSTGRES_USER=weft -e POSTGRES_PASSWORD=weft -e POSTGRES_DB=weft \
	-e POSTGRES_INITDB_ARGS=--auth-host=scram-sha-256 \
	"$pg_image" >/dev/null
podman run -d --rm --pull=never --pod "$run" --name "$run-mysql" -v /var/lib/mysql \
	-e MYSQL_ROOT_PASSWORD=weft -e MYSQL_DATABASE=weft \
	"$my_image" --innodb-buffer-pool-size=64M --performance-schema=OFF >/dev/null
podman run --rm --pull=never --pod "$run" --name "$run-db" -v "$run:/w" \
	-e WEFT_TEST_PG_DSN='postgres://weft:weft@127.0.0.1:5432/weft?sslmode=disable' \
	-e WEFT_TEST_MYSQL_DSN='root:weft@tcp(127.0.0.1:3306)/weft?parseTime=true&loc=UTC' \
	"$go_image" sh /w/work/scripts/linux-test-inside.sh db
echo "linux-test: every Go test passed on Linux."
