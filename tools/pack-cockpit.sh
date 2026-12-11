#!/bin/sh
# Packs the cockpit into this binary's build: fills cockpit/dist, which
# cockpit/cockpit.go embeds, with the cockpit's `npm run build` output.
#
#   tools/pack-cockpit.sh v0.5.4        build the cockpit at that tag (a release: goreleaser runs this)
#   tools/pack-cockpit.sh COMMIT        build it at that commit: its full 40-character id
#   tools/pack-cockpit.sh --from DIR    copy DIR, a cockpit's dist folder you built yourself
#
# Fetch from COCKPIT_REPO (a URL or local checkout), then run npm ci and
# npm run build with your environment. Only build code you trust.
# Requires git and Node.js 20.19+ or 22.12+.
#
#   COCKPIT_COMMIT=ID       the commit the tag must be: any other fails the build
#   COCKPIT_ALLOW_SCRIPTS=1 let npm ci run the dependencies' install scripts;
#                           without it npm ci runs with --ignore-scripts
#
# Git ignores everything in cockpit/dist but .keep, so a packed tree is
# still clean.
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
out="$root/cockpit/dist"
repo=${COCKPIT_REPO:-https://github.com/StaysUp/agentbus-cockpit.git}

usage() {
	echo "usage: tools/pack-cockpit.sh TAG | COMMIT | --from DIR" >&2
	exit 2
}

# is_commit: $1 is a full commit id, 40 lowercase hex digits.
is_commit() {
	[ ${#1} -eq 40 ] || return 1
	case "$1" in *[!0-9a-f]*) return 1 ;; esac
}

[ $# -ge 1 ] || usage
tmp=""
case "$1" in
--from)
	[ $# -eq 2 ] || usage
	src=$2
	;;
-*)
	usage
	;;
*)
	[ $# -eq 1 ] || usage
	# A local checkout's path, made absolute: the fetch below runs elsewhere.
	if [ -d "$repo" ]; then repo=$(cd "$repo" && pwd); fi
	tmp=$(mktemp -d "${TMPDIR:-/tmp}/agentbus-cockpit.XXXXXX")
	trap 'rm -rf "$tmp"' EXIT
	# Git works on $tmp/cockpit only, whatever repository the caller is in.
	unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_COMMON_DIR GIT_OBJECT_DIRECTORY GIT_ALTERNATE_OBJECT_DIRECTORIES
	# A direct fetch of refs/tags/X can fall back to a branch named refs/tags/X.
	pin=${COCKPIT_COMMIT:-}
	if is_commit "$1"; then
		oid=$1
		[ -z "$pin" ] || [ "$pin" = "$oid" ] || { echo "pack-cockpit: conflicting pins" >&2; exit 1; }
		pin=$oid
	else
		tag=refs/tags/$1
		git check-ref-format "$tag" || usage
		oid=$(git ls-remote --refs --tags -- "$repo" "$tag" | awk -v tag="$tag" '$2 == tag { print $1 }')
		is_commit "$oid" || { echo "pack-cockpit: cannot resolve $tag" >&2; exit 1; }
	fi
	git -c init.defaultBranch=main init --quiet "$tmp/cockpit"
	git -C "$tmp/cockpit" fetch --quiet --depth 1 --no-tags -- "$repo" "$oid"
	head=$(git -C "$tmp/cockpit" rev-parse --verify "$oid^{commit}")
	if [ -n "$pin" ] && [ "$head" != "$pin" ]; then
		echo "pack-cockpit: commit $head does not match the pin" >&2
		exit 1
	fi
	git -C "$tmp/cockpit" checkout --quiet --detach "$head"
	echo "pack-cockpit: commit $head"
	ignore=true
	if [ "${COCKPIT_ALLOW_SCRIPTS:-}" = 1 ]; then ignore=false; fi
	(cd "$tmp/cockpit" && npm ci --ignore-scripts="$ignore" --no-audit --no-fund && npm run build)
	src="$tmp/cockpit/dist"
	;;
esac

if [ ! -f "$src/index.html" ]; then
	echo "pack-cockpit: $src has no index.html; is it a cockpit build?" >&2
	exit 1
fi
# Only the last build's files: Vite names them by content, so an old one
# would stay in the binary for nothing.
find "$out" -mindepth 1 ! -name .keep -exec rm -rf {} +
cp -R "$src/." "$out/"
echo "pack-cockpit: packed $(find "$out" -type f ! -name .keep | wc -l | tr -d ' ') files into cockpit/dist"
