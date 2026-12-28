#!/bin/sh
# Build the nonraid modules with two faults fixed: md-nonraid.ko and nonraid6_pq.ko.
#
#   build.sh [NONRAID_DIR]
#
# NONRAID_DIR  nonraid checkout (git) or unpacked source tree; it is never modified.
#              Without it the pinned commit is cloned from NONRAID_URL (needs git).
# KVER         kernel release to build for (default: uname -r; needs 6.11 or newer)
# KDIR         kernel build directory (default: /lib/modules/$KVER/build)
# OUT          work and output directory (default: build/ next to this script)
set -eu

PIN=b649240d8dcd6efd69fcf5d22fd806adbc1e50ff
NONRAID_URL=${NONRAID_URL:-https://github.com/qvr/nonraid}
HERE=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
KVER=${KVER:-$(uname -r)}
KDIR=${KDIR:-/lib/modules/$KVER/build}
OUT=${OUT:-$HERE/build}

die() { echo "build.sh: $*" >&2; exit 1; }

major=${KVER%%.*}
rest=${KVER#*.}
minor=${rest%%[!0-9]*}
[ "$major" -gt 6 ] || { [ "$major" -eq 6 ] && [ "$minor" -ge 11 ]; } ||
	die "kernel $KVER: the ported sources (md_nonraid/6.18) need 6.11 or newer"
[ -d "$KDIR" ] || die "no kernel headers at $KDIR"

src=${1:-}
mkdir -p "$OUT"
OUT=$(CDPATH= cd -- "$OUT" && pwd)
if [ -z "$src" ]; then
	src=$OUT/nonraid
	[ -d "$src/.git" ] || git clone --quiet "$NONRAID_URL" "$src"
fi
[ -d "$src" ] || die "$src is not a directory"

tree=$OUT/tree
rm -rf "$tree"
mkdir "$tree"
if [ -e "$src/.git" ]; then
	git -C "$src" cat-file -e "$PIN^{commit}" 2>/dev/null || die "$src does not contain commit $PIN"
	git -C "$src" archive -o "$OUT/pin.tar" "$PIN" Makefile md_nonraid raid6
	tar -x -f "$OUT/pin.tar" -C "$tree"
	rm "$OUT/pin.tar"
else
	cp -R "$src/Makefile" "$src/md_nonraid" "$src/raid6" "$tree/"
fi

(cd "$tree" && sha256sum --quiet -c "$HERE/nonraid.sha256") ||
	die "sources differ from the pinned commit $PIN"

for p in "$HERE"/patches/*.patch; do
	patch -d "$tree" -p1 --forward --fuzz=0 --quiet -i "$p" || die "$(basename "$p") did not apply"
done

make -C "$KDIR" M="$tree" KVERSION="$KVER" CONFIG_UBSAN=n modules
cp "$tree/md_nonraid/md-nonraid.ko" "$tree/raid6/nonraid6_pq.ko" "$OUT/"
echo "built: $OUT/nonraid6_pq.ko $OUT/md-nonraid.ko (kernel $KVER)"
echo "load with: modprobe xor; insmod nonraid6_pq.ko; insmod md-nonraid.ko super=..."
