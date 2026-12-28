#!/bin/sh
# Build MOS with our parts in it: a whole boot stick; the plugin takes overlay.cpio.xz and differences.tsv from it.
#
#   build.sh DRIVER_DEB [OUT_DIR]      default OUT_DIR: out/ next to this script
#
# DRIVER_DEB is made by mos/driver/build.sh. Needs docker with BuildKit, git and
# network access; DOCKER may name another context. MOS_SRC as in mos/apply.sh.
# NOCACHE=1 assembles again, to check that the result is the same.
set -eu
here=$(cd "$(dirname -- "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
DOCKER=${DOCKER:-docker}
deb=${1:?usage: build.sh DRIVER_DEB [OUT_DIR]}
out=${2:-$here/out}
. "$here/release"
echo "$DRIVER_SHA256  $deb" | sha256sum -c - >&2
# one fixed time, so that the same inputs give the same bytes
SOURCE_DATE_EPOCH=${SOURCE_DATE_EPOCH:-$EPOCH}

ctx=$(mktemp -d)
trap 'rm -rf "$ctx"' EXIT
cp "$here/release" "$here/image.sh" "$ctx/"
"$repo/mos/apply.sh" "$ctx/tree" >&2
for r in mos-api:$API_COMMIT mos-rootfs:$ROOTFS_COMMIT; do
	name=${r%:*} commit=${r#*:}
	url=$(awk -v n="$name" '$1 == n {print $2}' "$repo/mos/pins")
	[ -z "${MOS_SRC:-}" ] || url=$MOS_SRC/$name
	git init -q "$ctx/released/$name"
	git -C "$ctx/released/$name" fetch -q --depth 1 "$url" "$commit"
	git -C "$ctx/released/$name" checkout -q FETCH_HEAD
done

# MOS's web page from its patched source; npm checks every package against the lock file
mkdir "$ctx/www"
tar -C "$ctx/tree/mos-frontend" -c --exclude=./.git . |
	$DOCKER run --rm -i --memory=2500m --memory-swap=2500m "$NODE_IMAGE" sh -euc '
		mkdir /w; cd /w; tar x
		npm ci --no-audit --no-fund >&2
		npx vite build >&2
		tar -C dist -c .' >"$ctx/www.tar"
tar -C "$ctx/www" -xf "$ctx/www.tar"
rm "$ctx/www.tar"
[ -s "$ctx/www/index.html" ] || { echo "the web page was not built" >&2; exit 1; }

# the driver must be the only package in its folder
d=$ctx/extras/optional/drivers/nonraid-driver/$KERNEL
mkdir -p "$d"
cp "$deb" "$d/$DRIVER_DEB"

{
	echo "base $VERSION"
	grep -v '^#' "$repo/mos/pins" | awk '{print $1, $3}'
	echo "patches $(cat "$repo"/mos/patches/*/*.patch | sha256sum | cut -d' ' -f1)"
	echo "driver $DRIVER_SHA256"
} >"$ctx/preview-release"

mkdir -p "$out"
$DOCKER buildx build -f "$here/Dockerfile" --progress=plain \
	${NOCACHE:+--no-cache-filter=build} \
	--build-arg VERSION="$VERSION" --build-arg IMAGE_SHA256="$IMAGE_SHA256" \
	--build-arg SOURCE_DATE_EPOCH="$SOURCE_DATE_EPOCH" \
	--output "type=local,dest=$out" "$ctx"
cat "$out/SHA256SUMS"
