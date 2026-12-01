#!/bin/sh
# Succeed when GitHub has release VERSION whole: its Release v<VERSION> holds
# the SHA256SUMS the site at URL serves for VERSION, byte for byte, and every
# file that lists, each with the checksum listed. The site serves one
# release, so a push takes the one it serves now off it, and the site's
# server sends a request for it to GitHub: scripts/publish-site.sh and
# scripts/rollback-site.sh run this for that release before they push, so
# WEFT_VERSION=<it> and `weft update --version` keep working. It downloads
# each file to hash it, so a file cut short or of another build is not taken
# for the release. It fails, in one sentence that says what to do, when the
# Release or a file is missing or differs, and says so apart when GitHub or
# the site could not be reached, which proves nothing either way.
# The repository is the one site-src/main.go sends requests to (olderReleases),
# whatever WEFT_GITHUB_REPO names: a Release elsewhere proves nothing of the
# address a user is sent to.
# Usage: scripts/mirrored-release.sh URL VERSION
set -eu
url="${1:-}"
version="${2:-}"
repo=flakerimi/weft
fail() {
	echo "mirrored-release: $1" >&2
	exit 1
}
sh "$(dirname "$0")/version.sh" "$version" && [ -n "$url" ] ||
	fail "give the site and a version like 0.0.1; usage: scripts/mirrored-release.sh URL VERSION."
mirror="https://github.com/$repo/releases/download/v$version"
why="and the next push takes $version off $url, so installing $version would stop working"

# The SHA-256 of standard input, as hexadecimal.
hash() {
	if command -v sha256sum >/dev/null; then sha256sum; else shasum -a 256; fi | cut -d ' ' -f 1
}
# GitHub's answer is read by its HTTP status, not curl's exit status, which
# differs between curl versions for a file that is not there (22, or 56):
# 200 is the file, 404 is no such file, and anything else, no answer
# included, proves nothing. status prints it for the file $1 of the Release.
status() {
	curl -sSIL -o /dev/null -w '%{http_code}' "$mirror/$1" 2>/dev/null || true
}
unknown() {
	case "$2" in '' | 000) said="no answer" ;; *) said="HTTP $2" ;; esac
	fail "cannot reach $mirror/$1 ($said), so cannot tell whether GitHub has release $version whole; run it again when GitHub answers."
}

served=$(curl -fsSL "$url/releases/$version/SHA256SUMS" 2>/dev/null) && [ -n "$served" ] ||
	fail "cannot read $url/releases/$version/SHA256SUMS, so cannot tell whether GitHub has release $version whole; run it again when the site answers."
code=$(status SHA256SUMS)
case "$code" in
200) ;;
404) fail "GitHub has no Release v$version with a SHA256SUMS ($mirror/SHA256SUMS is not there), $why; run scripts/github-release.sh $version first." ;;
*) unknown SHA256SUMS "$code" ;;
esac
# Hashed as they come, both of them: a variable would drop a trailing newline.
[ "$(curl -sSL "$mirror/SHA256SUMS" 2>/dev/null | hash)" = "$(curl -fsSL "$url/releases/$version/SHA256SUMS" 2>/dev/null | hash)" ] ||
	fail "the GitHub Release v$version has other checksums than $url serves for $version, $why; make that Release hold the files of site/releases/$version first."
printf '%s\n' "$served" | while read -r sum name; do
	name=${name#\*} # shasum's mark of a file read in binary mode
	[ -n "$name" ] || continue
	code=$(status "$name")
	case "$code" in
	200) ;;
	404) fail "the GitHub Release v$version lacks $name, which its SHA256SUMS lists, $why; add it first: gh release upload v$version site/releases/$version/$name --repo $repo." ;;
	*) unknown "$name" "$code" ;;
	esac
	[ "$(curl -sSL "$mirror/$name" 2>/dev/null | hash)" = "$sum" ] ||
		fail "the GitHub Release v$version holds a $name that is not the one its SHA256SUMS lists (another build, or cut short), $why; replace it first: gh release upload v$version site/releases/$version/$name --clobber --repo $repo."
done
