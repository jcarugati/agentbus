#!/bin/sh
# Packs the cockpit into this binary's build: fills cockpit/dist, which
# cockpit/cockpit.go embeds, with the cockpit's `npm run build` output.
#
#   tools/pack-cockpit.sh v0.5.4        build the cockpit at that tag (a release: goreleaser runs this)
#   tools/pack-cockpit.sh COMMIT        build it at that commit: its full 40-character id
#   tools/pack-cockpit.sh --from DIR    copy DIR, a cockpit's dist folder you built yourself
#
# The tag build fetches the commit of exactly refs/tags/TAG (never a branch
# of that name), or the commit given, from COCKPIT_REPO (default the public
# repository; a local checkout's path works too) into a temporary folder,
# runs npm ci and npm run build there, and copies dist. It needs git and Node.js 20.19+ or 22.12+.
# npm run build runs the cockpit's own code with your environment: build
# only a tag or commit you trust.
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
	pin=${COCKPIT_COMMIT:-}
	if [ -n "$pin" ] && ! is_commit "$pin"; then
		echo "pack-cockpit: COCKPIT_COMMIT must be a full 40-character commit id" >&2
		exit 2
	fi
	if is_commit "$1"; then
		[ -z "$pin" ] || [ "$pin" = "$1" ] || { echo "pack-cockpit: $1 is not COCKPIT_COMMIT $pin" >&2; exit 1; }
		pin=$1
	fi
	# A local checkout's path, made absolute: the fetch below runs elsewhere.
	if [ -d "$repo" ]; then repo=$(cd "$repo" && pwd); fi
	tmp=$(mktemp -d "${TMPDIR:-/tmp}/agentbus-cockpit.XXXXXX")
	trap 'rm -rf "$tmp"' EXIT
	# Git works on $tmp/cockpit only, whatever repository the caller is in.
	unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_COMMON_DIR GIT_OBJECT_DIRECTORY GIT_ALTERNATE_OBJECT_DIRECTORIES
	# Only the ref is printed: COCKPIT_REPO may hold a credential.
	echo "pack-cockpit: building the cockpit at $1"
	if is_commit "$1"; then
		want=$1
	else
		# The commit of exactly refs/tags/TAG: its peeled line (^{}) when the
		# tag is annotated, else its own.
		refs=$(git ls-remote "$repo" "refs/tags/$1" "refs/tags/$1^{}")
		want=$(printf '%s\n' "$refs" | awk -v r="refs/tags/$1^{}" '$2 == r { print $1 }')
		[ -n "$want" ] || want=$(printf '%s\n' "$refs" | awk -v r="refs/tags/$1" '$2 == r { print $1 }')
		if ! is_commit "$want"; then
			echo "pack-cockpit: the cockpit has no tag $1" >&2
			exit 1
		fi
	fi
	if [ -n "$pin" ] && [ "$want" != "$pin" ]; then
		echo "pack-cockpit: $1 is commit $want, not COCKPIT_COMMIT $pin" >&2
		exit 1
	fi
	git -c init.defaultBranch=main init --quiet "$tmp/cockpit"
	git -C "$tmp/cockpit" fetch --quiet --depth 1 "$repo" "$want"
	head=$(git -C "$tmp/cockpit" rev-parse --verify --quiet 'FETCH_HEAD^{commit}')
	if [ "$head" != "$want" ]; then
		echo "pack-cockpit: fetched commit $head, not $want" >&2
		exit 1
	fi
	git -C "$tmp/cockpit" -c advice.detachedHead=false checkout --quiet --detach FETCH_HEAD
	echo "pack-cockpit: commit $head"
	# The dependencies' install scripts run only when asked: npm run build
	# below is the one script the build needs.
	ci="npm ci --ignore-scripts --no-audit --no-fund"
	if [ "${COCKPIT_ALLOW_SCRIPTS:-}" = 1 ]; then ci="npm ci --no-audit --no-fund"; fi
	(cd "$tmp/cockpit" && $ci && npm run build)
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
