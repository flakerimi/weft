#!/bin/sh
# SITE/releases.txt lists every version weft.base.al has published, one per
# line: a version in it is never built or published again. The site serves
# only the latest; an older one is at its GitHub Release.
# Usage: scripts/published-releases.sh add SITE_DIR VERSION
#          list VERSION (once); run only after a push succeeded
set -eu
cmd="${1:-}"
site="${2:-}"
list="$site/releases.txt"
fail() {
	echo "published-releases: $1" >&2
	exit 1
}
[ -n "$site" ] && [ -f "$list" ] || fail "$list does not exist; usage: published-releases.sh add SITE_DIR VERSION"
case "$cmd" in
add)
	version="${3:-}"
	sh "$(dirname "$0")/version.sh" "$version" || fail "give a version like 0.0.1 or 0.1.0-alpha.1 to add."
	grep -qxF "$version" "$list" && exit 0
	# A last line without its newline gets one first, so the version is a line of its own.
	[ ! -s "$list" ] || [ -z "$(tail -c 1 "$list")" ] || printf '\n' >>"$list"
	printf '%s\n' "$version" >>"$list"
	;;
*)
	fail "usage: published-releases.sh add SITE_DIR VERSION"
	;;
esac
