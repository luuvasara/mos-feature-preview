#!/bin/sh
# Reproducible build of the nonraid package with two faults fixed for the MOS kernel.
#
#   build.sh [OUT_DIR]         default: out/ next to this script
#
# Needs docker with BuildKit and network access; DOCKER may name another context,
# for example DOCKER="docker --context other". NOCACHE=1 compiles again from
# scratch (downloads stay cached), to check that the result is the same.
# PATCHES names another patch directory than driver/patches, for example a folder
# with 0005 only, to test one fix by itself; set VERSION too.
set -eu
here=$(cd "$(dirname -- "$0")" && pwd)
DOCKER=${DOCKER:-docker}
out=${1:-$here/out}
# nonraid commit date of the pin, then our revision; higher than MOS's own 20260926
VERSION=${VERSION:-20260926+preview1}
SOURCE_DATE_EPOCH=${SOURCE_DATE_EPOCH:-1798351200} # 2026-12-27 06:00 UTC

ctx=$(mktemp -d)
trap 'rm -rf "$ctx"' EXIT
mkdir "$ctx/driver" "$ctx/mos"
cp "$here/../../driver/build.sh" "$here/../../driver/nonraid.sha256" "$ctx/driver/"
cp -R "${PATCHES:-$here/../../driver/patches}" "$ctx/driver/patches"
cp "$here/package.sh" "$ctx/mos/"
chmod 755 "$ctx/driver/build.sh" "$ctx/mos/package.sh"

mkdir -p "$out"
$DOCKER buildx build -f "$here/Dockerfile" --progress=plain \
	${NOCACHE:+--no-cache-filter=build} \
	--build-arg VERSION="$VERSION" --build-arg SOURCE_DATE_EPOCH="$SOURCE_DATE_EPOCH" \
	--output "type=local,dest=$out" "$ctx"
cat "$out"/*.sha256
