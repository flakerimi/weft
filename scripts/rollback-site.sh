#!/bin/sh
# Roll weft.base.al back to a version published before: push again the tree
# scripts/publish-site.sh kept for it in site/pushed/<version>/ after its push
# was verified, and wait until the site serves it.
# Usage: scripts/rollback-site.sh [--dry-run] <version>
#   --dry-run  check everything, print the tree, and stop before the push
# The site serves one release, so the tree need hold only its own, as
# site/releases has it: one changed since is refused. The release the site
# serves now leaves it, so GitHub must have that one whole first
# (scripts/mirrored-release.sh). A tree kept before the site sent older
# releases to GitHub (its site-src/main.go has no olderReleases) serves only
# what it holds: it must hold every published release, as before, or a
# version published since would answer 404.
set -eu
dry=
if [ "${1:-}" = --dry-run ]; then
	dry=1
	shift
fi
version="${1:-}"
root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"

fail() {
	echo "rollback: $1" >&2
	exit 1
}

# --dry-run counts only before the version: one anywhere else, an option this
# script does not know, or a second argument is refused before anything is
# done, so a dry run asked for in the wrong place never pushes.
for arg in "$@"; do
	case "$arg" in -*) fail "$arg is not taken, since no argument but --dry-run may begin with - and --dry-run goes first, before the version; usage: scripts/rollback-site.sh [--dry-run] <version>." ;; esac
done
[ $# -le 1 ] ||
	fail "takes one version and nothing after it; usage: scripts/rollback-site.sh [--dry-run] <version>."

scripts/version.sh "$version" ||
	fail "give a version like 0.0.1 or 0.1.0-alpha.1; usage: scripts/rollback-site.sh [--dry-run] <version>."
tree="$root/site/pushed/$version"
[ -f "$tree/Dockerfile" ] ||
	fail "site/pushed/$version holds no pushed tree; only a version scripts/publish-site.sh published from this checkout can be rolled back to."

# The releases the tree serves: from site-src/releases, which the image has in
# /data/releases; a tree kept before releases moved out of the binary embeds
# them in its build instead.
served="$tree/site-src/releases/releases"
[ -d "$tree/site-src/releases" ] || served="$tree/site-src/dist/releases"
# Every file, not only the checksums: a tarball changed in place through a link keeps them.
diff -r "site/releases/$version" "$served/$version" >/dev/null 2>&1 ||
	fail "the tree kept for $version does not serve the release $version as site/releases/$version has it, so pushing it would change a release its users have checksums for; publish a new version with scripts/publish-site.sh instead."

# The release the site serves now, which this push takes off it unless the
# tree serves it too.
url=https://weft.base.al
live=$(curl -fsSL "$url/releases/latest" 2>/dev/null | tr -d ' \r\n') || live=
if ! scripts/version.sh "$live"; then
	[ -n "$dry" ] ||
		fail "cannot read the live release from $url/releases/latest, so cannot check that it stays installable once it leaves the site; roll back again when the site answers."
	live=
fi
if grep -q olderReleases "$tree/site-src/main.go" 2>/dev/null; then
	# This tree's server sends a request for another release to GitHub.
	[ -z "$live" ] || [ "$live" = "$version" ] || scripts/mirrored-release.sh "$url" "$live" || exit 1
else
	# This tree's server serves only what the tree holds: every published
	# release, and the live one though the list missed it.
	{
		cat site/releases.txt
		echo "$live"
	} | while IFS= read -r v; do
		[ -n "$v" ] || continue
		diff -r "site/releases/$v" "$served/$v" >/dev/null 2>&1 ||
			fail "the tree kept for $version is from before the site sent older releases to GitHub, and does not serve the release $v as site/releases has it, so installing $v would stop working; publish a new version with scripts/publish-site.sh instead."
	done
fi

echo "rollback tree: $tree"
if [ -n "$dry" ]; then
	echo "dry run: not pushed"
	exit 0
fi

lisa server push --name weft "$tree"
scripts/wait-live.sh "$version" || exit 1
echo "rolled weft.base.al back to $version"
