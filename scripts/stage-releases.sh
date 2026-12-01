#!/bin/sh
# Copy what the installers and `weft update` fetch into OUT: SITE/install,
# SITE/install.ps1 and one release, the latest: LATEST, the one being
# published, from SITE/releases, named by releases/latest. The site serves no
# other release: an older one is fetched from its GitHub Release, where the
# site's server sends a request for it (site-src/main.go), so a push stays
# the size of one release however many were published. Without LATEST, the
# release SITE's own releases/latest names is the one staged, when
# SITE/releases has it; a test build (a version ending in -test) never is.
# OUT may hold an earlier staging; a release in it that is not the one to
# stage, or that SITE has with other contents, is refused, never removed or
# merged into, so the site cannot serve a release by mistake.
# With --link-from KEPT, a release KEPT already holds (KEPT/<version>, as
# scripts/publish-site.sh keeps each pushed release once) is hard-linked from
# there instead of copied, so it is kept once however many trees hold it; one
# KEPT holds with other contents than SITE is refused. A release is never
# linked to SITE/releases itself: rebuilding one there would change it in
# every tree.
# A release holding a dot-named file (Finder's .DS_Store) is refused: the
# site's server refuses to start with one.
# With --new-from DIR, LATEST is read from DIR/LATEST rather than
# SITE/releases/LATEST: a dry run builds it there, leaving SITE as it was.
# With --check, only check, and stage nothing; OUT_DIR is then not given.
# Usage: scripts/stage-releases.sh [--link-from KEPT] [--new-from DIR] [--check] SITE_DIR [OUT_DIR] [LATEST_VERSION]
set -eu
kept=
check=
new_from=
while :; do
	case "${1:-}" in
	--link-from)
		kept="$2"
		shift 2
		;;
	--new-from)
		new_from="$2"
		shift 2
		;;
	--check)
		check=1
		shift
		;;
	-*)
		echo "stage-releases: $1 is not an option; usage: scripts/stage-releases.sh [--link-from KEPT] [--new-from DIR] [--check] SITE_DIR [OUT_DIR] [LATEST_VERSION]" >&2
		exit 1
		;;
	*) break ;;
	esac
done
site="$1"
if [ -n "$check" ]; then
	out=
	latest="${2:-}"
else
	out="$2"
	latest="${3:-}"
fi
fail() {
	echo "stage-releases: $1" >&2
	exit 1
}
# Where release $1 is: SITE/releases, or DIR for the new one with --new-from.
from() {
	if [ -n "$new_from" ] && [ "$1" = "$latest" ]; then
		printf '%s' "$new_from/$1"
	else
		printf '%s' "$site/releases/$1"
	fi
}
real() {
	case "$1" in '' | *-test) return 1 ;; esac
	[ -d "$(from "$1")" ]
}
if [ -n "$latest" ]; then
	real "$latest" || fail "$(from "$latest") does not exist or is a test build"
fi
# The one release to stage: the one being published, or the one SITE names latest.
named=
if [ -z "$latest" ] && [ -f "$site/releases/latest" ]; then
	named=$(tr -d ' \r\n' <"$site/releases/latest")
	if real "$named"; then
		latest=$named
	else
		echo "stage-releases: $site/releases/latest names $named, which $site/releases does not have (or is a test build); no release is staged" >&2
	fi
fi
versions=$latest
staged() {
	case " $versions " in *" $1 "*) return 0 ;; esac
	return 1
}
for v in $versions; do
	dir=$(from "$v")
	dot=$(cd "$dir" && find . -name '.?*' | head -n 1)
	[ -z "$dot" ] ||
		fail "$dir holds ${dot#./}, named with a leading dot, which the site does not serve; move it out"
done
for dir in ${out:+"$out"/releases/*/}; do
	[ -d "$dir" ] || continue
	v=$(basename "$dir")
	staged "$v" || fail "$out/releases/$v is not the release to stage (the site serves only the latest, ${latest:-and none is named}); move it out by hand"
	diff -r "$(from "$v")" "$dir" >/dev/null 2>&1 ||
		fail "$out/releases/$v differs from $(from "$v"), so staging would merge two releases; remove it by hand"
done
if [ -n "$kept" ]; then
	for v in $versions; do
		dir=$(from "$v")
		[ -d "$kept/$v" ] || continue
		diff -r "$dir" "$kept/$v" >/dev/null 2>&1 ||
			fail "$dir differs from $kept/$v, the release $v a verified push served, whose users have its checksums; put $kept/$v back in $dir"
	done
fi
[ -z "$check" ] || exit 0

mkdir -p "$out"
cp "$site/install" "$out/install"
cp "$site/install.ps1" "$out/install.ps1"
for v in $versions; do
	# Already staged, and the same (checked above).
	[ ! -d "$out/releases/$v" ] || continue
	mkdir -p "$out/releases"
	if [ -n "$kept" ] && [ -d "$kept/$v" ]; then
		sh "$(dirname "$0")/link-release.sh" "$kept/$v" "$out/releases/$v"
	else
		cp -R "$(from "$v")" "$out/releases/"
	fi
done
if [ -n "$latest" ]; then
	mkdir -p "$out/releases"
	printf '%s\n' "$latest" >"$out/releases/latest"
elif [ -f "$out/releases/latest" ]; then
	v=$(tr -d ' \r\n' <"$out/releases/latest")
	staged "$v" || fail "$out/releases/latest names $v, which is not the release to stage; move it out by hand"
fi
