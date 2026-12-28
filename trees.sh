#!/bin/sh
# Makes the source trees the set is built from: released MOS, and MOS with the patches of each level.
#   MOS_SRC=/path/with/mos-api,mos-rootfs ./trees.sh OUT_DIR     (PATCHES: default source/mos)
# Reads both, writes only below OUT_DIR (must not exist). mos-frontend is not needed: the web pages
# come from the image build.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
out=${1:?usage: trees.sh OUT_DIR}
patches=${PATCHES:-$here/source/mos}
src=${MOS_SRC:?set MOS_SRC to the folder with clones of mos-api and mos-rootfs}
mkdir "$out"
out=$(cd "$out" && pwd)
release() { sed -n "s/^ *\"$1\": *\"\([0-9a-f]*\)\".*/\1/p" "$here/release.json"; }
g() { git -c user.name=dev -c user.email=dev@localhost "$@"; }

# every patch is listed exactly once
group() { awk -F '\t' -v id="$1" '$2==id {print $1}' "$here/levels/changes.tsv"; }
for p in "$patches"/patches/*/*.patch; do
	id=$(basename "$(dirname "$p")")/$(basename "$p" | grep -oE '^[0-9]{4}')
	[ "$(group "$id" | wc -l)" = 1 ] || { echo "trees.sh: $id is not listed once in levels/changes.tsv" >&2; exit 1; }
done

pin() { awk -v n="$1" '$1==n {print $3}' "$patches/pins"; }
get() { # get DIR NAME COMMIT
	git init -q "$1/$2"
	(cd "$1/$2" && git fetch -q --depth 1 "$src/$2" "$3" && git checkout -q FETCH_HEAD)
}
for name in mos-api mos-rootfs; do
	get "$out/stock" $name "$(release $name)"
	level=0
	groups=
	while read -r more; do
		level=$((level + 1))
		groups="$groups $more"
		get "$out/$level" $name "$(pin $name)"
		for p in "$patches"/patches/$name/*.patch; do
			id=$name/$(basename "$p" | grep -oE '^[0-9]{4}')
			case " $groups " in *" $(group "$id") "*) ;; *) continue ;; esac
			(cd "$out/$level/$name" && g am -q -3 --whitespace=nowarn "$p") || {
				echo "trees.sh: $id does not apply at level $level without the later patches" >&2
				exit 1
			}
		done
	done <"$here/levels/build.txt"
done
