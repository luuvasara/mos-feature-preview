#!/bin/sh
# Inside the build container: modules through driver/build.sh, then the .deb.
# Layout and names are those of MOS's own nonraid-driver package, which it replaces.
set -eu
: "${KERNEL:?}" "${VERSION:?}" "${SOURCE_DATE_EPOCH:?}"

KDIR=/kernel KVER=$KERNEL OUT=/tmp/build /src/driver/build.sh /src/nonraid
[ "$(cat /kernel/include/config/kernel.release)" = "$KERNEL" ] || { echo "kernel tree is not $KERNEL" >&2; exit 1; }

pkg=/tmp/pkg
md=$pkg/lib/modules/$KERNEL/kernel/drivers/md
pq=$pkg/lib/modules/$KERNEL/kernel/drivers/scsi/raid6
doc=$pkg/usr/share/doc/nonraid
mkdir -p "$md" "$pq" "$doc" "$pkg/DEBIAN" /out
install -m 644 /tmp/build/md-nonraid.ko "$md/"
install -m 644 /tmp/build/nonraid6_pq.ko "$pq/"
for m in "$md/md-nonraid.ko" "$pq/nonraid6_pq.ko"; do
	modinfo -F vermagic "$m" >>/out/vermagic
	# one thread: the output must not depend on the builder's cores
	xz -T1 --check=crc32 --lzma2 "$m"
done
cp /src/nonraid/LICENSE* "$doc/"
for p in /src/driver/patches/*.patch; do cp "$p" "$doc/"; done
chmod 644 "$doc"/*
cat >"$pkg/DEBIAN/control" <<CONTROL
Package: nonraid-driver
Version: $VERSION
Architecture: amd64
Maintainer: luuvasara
Description: nonraid-driver for MOS, with two faults fixed
CONTROL
find "$pkg" -type d -exec chmod 755 {} +
find "$pkg" -exec touch -h -d "@$SOURCE_DATE_EPOCH" {} +

deb=nonraid_$VERSION-1+mos_amd64.deb
dpkg-deb --root-owner-group -Zxz --threads-max=1 --build "$pkg" "/out/$deb"
(cd /out && sha256sum "$deb" >"$deb.sha256")
gcc --version | head -1 >/out/compiler
