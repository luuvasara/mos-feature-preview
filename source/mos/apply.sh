#!/bin/sh
# Check out MOS at the pinned commits and apply the patches.
#
#   apply.sh DIR [-n]    DIR/mos-api, DIR/mos-rootfs, DIR/mos-frontend: patched; -n: pinned commits only, no patches
#
# MOS_SRC=/path uses local clones (MOS_SRC/<name>) instead of the URLs in mos/pins.
set -eu
here=$(cd "$(dirname -- "$0")" && pwd)
dir=${1:?usage: apply.sh DIR [-n]}
plain=${2:-}
mkdir -p "$dir"
dir=$(cd "$dir" && pwd)
grep -v '^#' "$here/pins" | while read -r name url commit; do
	[ -n "$name" ] || continue
	[ ! -e "$dir/$name" ] || { echo "apply.sh: $dir/$name exists already" >&2; exit 1; }
	git init -q "$dir/$name"
	# git runs in the new tree only; the patches never touch an existing clone
	(
		cd "$dir/$name"
		[ -z "${MOS_SRC:-}" ] || url=$MOS_SRC/$name
		git fetch -q --depth 1 "$url" "$commit"
		git checkout -q FETCH_HEAD
		[ "$plain" != -n ] || exit 0
		for p in "$here/patches/$name"/*.patch; do
			[ -e "$p" ] || continue
			git -c user.name=dev -c user.email=dev@localhost am -q --whitespace=nowarn "$p"
		done
	)
	echo "$name: $(git -C "$dir/$name" log --oneline | wc -l) commit(s) on $commit"
done
