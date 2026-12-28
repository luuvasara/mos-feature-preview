#!/bin/sh
# Inside the build container. /in holds: release (settings), tree/ (MOS at the pins
# with our patches), released/ (MOS as released), extras/ (files for the stick),
# Writes /out. The released root file system is kept byte for byte;
# a second cpio archive with only the files that differ is appended, which the
# kernel unpacks on top of the first.
set -eu
: "${SOURCE_DATE_EPOCH:?}"
export LC_ALL=C TZ=UTC MTOOLS_SKIP_CHECK=1
umask 022
. /in/release
w=$(mktemp -d) || exit 1
trap 'rm -rf "$w"' EXIT
mkdir -p /out "$w/old" "$w/new" "$w/stick"

xz -dc /release.img.xz | dd of="$w/mos_amd64.img" bs=1M conv=sparse iflag=fullblock status=none
mcopy -i "$w/mos_amd64.img" ::/rootfs "$w/rootfs.release"
mcopy -i "$w/mos_amd64.img" ::/rootfs.md5 "$w/rootfs.release.md5"
[ "$(md5sum <"$w/rootfs.release" | cut -d' ' -f1)" = "$(cut -c1-32 "$w/rootfs.release.md5")" ] || { echo "release rootfs does not match its md5" >&2; exit 1; }

# source folder, folder in the root file system
trees="mos-rootfs/rootfs_files:. mos-api/src:usr/local/lib/mos-api/src mos-api/package.json:usr/local/lib/mos-api/package.json"

# every path either source has, and only those are taken from the release
: >"$w/paths.all"
for t in $trees; do
	src=${t%:*} dst=${t#*:}
	for side in tree released; do
		if [ -d "/in/$side/$src" ]; then
			(cd "/in/$side/$src" && find . -type f -o -type l) >"$w/list"
			sed "s|^\./|$dst/|; s|^\./||" "$w/list" >>"$w/paths.all"
		else
			echo "$dst" >>"$w/paths.all"
		fi
	done
done
sort -u "$w/paths.all" >"$w/paths"
(cd "$w/old" && xz -dc "$w/rootfs.release" | cpio -idm --quiet --no-absolute-filenames -E "$w/paths")

# control: the release holds exactly the commits we say it does
n=0
for t in $trees; do
	src=${t%:*} dst=${t#*:}
	if [ -d "/in/released/$src" ]; then
		(cd "/in/released/$src" && find . -type f) >"$w/list"
		sed 's|^\./||' "$w/list" >"$w/files"
	else
		echo . >"$w/files"
	fi
	while IFS= read -r f; do
		if [ "$f" = . ]; then a=/in/released/$src b=$dst; else a=/in/released/$src/$f b=$dst/$f; fi
		b=${b#./}
		cmp -s "$a" "$w/old/$b" || { echo "release differs from the stated commit: $b" >&2; exit 1; }
		n=$((n + 1))
	done <"$w/files"
done
echo "release equals the stated commits in $n files"

printf 'state\trelease_sha256\tnew_sha256\tpath\n' >/out/differences.tsv
while IFS= read -r p; do
	new="" old=""
	for t in $trees; do
		src=${t%:*} dst=${t#*:}
		if [ "$dst" = . ]; then c=/in/tree/$src/$p
		elif [ "$p" = "$dst" ]; then c=/in/tree/$src
		else case $p in "$dst"/*) c=/in/tree/$src/${p#"$dst"/} ;; *) continue ;; esac; fi
		if [ -f "$c" ]; then new=$c; break; fi
	done
	[ -e "$w/old/$p" ] && old=$w/old/$p
	# a file cannot be taken away by appending
	[ -n "$new" ] || { echo "in the release but not in the new tree: $p" >&2; exit 1; }
	[ -z "$old" ] || ! cmp -s "$old" "$new" || continue
	mkdir -p "$w/new/$(dirname "$p")"
	cp "$new" "$w/new/$p"
	if [ -n "$old" ]; then
		chmod "$(stat -c %a "$old")" "$w/new/$p"
		printf 'changed\t%s\t%s\t%s\n' "$(sha256sum <"$old" | cut -d' ' -f1)" "$(sha256sum <"$new" | cut -d' ' -f1)" "$p"
	else
		chmod 755 "$w/new/$p"
		printf 'added\t-\t%s\t%s\n' "$(sha256sum <"$new" | cut -d' ' -f1)" "$p"
	fi >>/out/differences.tsv
done <"$w/paths"

# the web page, built from its patched source; files of the released page that it no longer uses stay and are not loaded
(cd /in/www && find . -type f) >"$w/list"
sed 's|^\./|var/www/|' "$w/list" | sort >"$w/www"
(cd "$w/old" && xz -dc "$w/rootfs.release" | cpio -idm --quiet --no-absolute-filenames -E "$w/www")
[ -s "$w/old/var/www/index.html" ] || { echo "the release has no web page at /var/www" >&2; exit 1; }
while IFS= read -r p; do
	new=/in/www/${p#var/www/} old=$w/old/$p state=changed was=-
	if [ -e "$old" ]; then
		! cmp -s "$old" "$new" || continue
		was=$(sha256sum <"$old" | cut -d' ' -f1)
	else
		state=added
	fi
	mkdir -p "$w/new/$(dirname "$p")"
	cp "$new" "$w/new/$p"
	chmod 644 "$w/new/$p"
	printf '%s\t%s\t%s\t%s\n' "$state" "$was" "$(sha256sum <"$new" | cut -d' ' -f1)" "$p" >>/out/differences.tsv
done <"$w/www"

# MOS shows version and channel, and updates and upgrade.sh compare them, so they stay. build and name
# say that this is not the release: build is the fixed time of this build and what went into it.
(cd "$w/old" && xz -dc "$w/rootfs.release" | cpio -idm --quiet --no-absolute-filenames etc/mos-release.json)
build=$(date -u -d "@$SOURCE_DATE_EPOCH" +%Y%m%d-%H%M)-$(sha256sum </in/preview-release | cut -c1-7)
mkdir -p "$w/new/etc"
jq --arg build "$build" --arg name "$IMAGE_NAME" '.mos.build = $build | .mos.name = $name' "$w/old/etc/mos-release.json" >"$w/new/etc/mos-release.json"
chmod "$(stat -c %a "$w/old/etc/mos-release.json")" "$w/new/etc/mos-release.json"
printf 'changed\t%s\t%s\tetc/mos-release.json\n' "$(sha256sum <"$w/old/etc/mos-release.json" | cut -d' ' -f1)" "$(sha256sum <"$w/new/etc/mos-release.json" | cut -d' ' -f1)" >>/out/differences.tsv
cp /in/preview-release "$w/new/etc/preview-release"
chmod 644 "$w/new/etc/preview-release"
(cd "$w/new" && find . -type f -exec touch -d "@$SOURCE_DATE_EPOCH" {} + && find . -type f) >"$w/list"
sed 's|^\./||' "$w/list" >"$w/files"
# the kernel makes no missing folders while it unpacks: it leaves the files in them out without a word.
# So a folder the release does not have goes in too (one it has stays out, to keep its mode and date).
xz -dc "$w/rootfs.release" | cpio -it --quiet >"$w/names"
sed 's|^\./||' "$w/names" | sort >"$w/released.names"
grep -qx "usr/local/lib/mos-api/src" "$w/released.names" || { echo "the release's list of files looks wrong" >&2; exit 1; }
(cd "$w/new" && find . -mindepth 1 -type d) >"$w/list"
sed 's|^\./||' "$w/list" | sort | comm -23 - "$w/released.names" >"$w/new.folders"
while IFS= read -r d; do
	chmod 755 "$w/new/$d"
	touch -d "@$SOURCE_DATE_EPOCH" "$w/new/$d"
	echo "new folder: $d"
	echo "$d" >>"$w/files"
done <"$w/new.folders"
sort "$w/files" >"$w/list"
(cd "$w/new" && cpio -o -H newc --quiet --reproducible -R 0:0) <"$w/list" >"$w/overlay.cpio"
xz -T1 -9 --check=crc32 <"$w/overlay.cpio" >"$w/overlay.cpio.xz"
size=$(stat -c %s "$w/rootfs.release")
[ $((size % 4)) = 0 ] || { echo "release rootfs size is not a multiple of 4" >&2; exit 1; }
cat "$w/rootfs.release" "$w/overlay.cpio.xz" >"$w/rootfs"
md5sum <"$w/rootfs" | cut -d' ' -f1 >"$w/rootfs.md5"

# what goes on the stick next to the root file system
cp -R /in/extras/. "$w/stick/"
cp "$w/rootfs" "$w/rootfs.md5" "$w/stick/"
find "$w/stick" -exec touch -h -d "@$SOURCE_DATE_EPOCH" {} +

img=$w/mos_amd64.img
mdel -i "$img" ::/rootfs ::/rootfs.md5
(cd "$w/stick" && find . -mindepth 1 -type d) >"$w/list"
sed 's|^\./||' "$w/list" >"$w/files"
sort "$w/files" >"$w/list"
while IFS= read -r d; do
	mdir -i "$img" "::/$d" >/dev/null 2>&1 || mmd -i "$img" "::/$d"
done <"$w/list"
(cd "$w/stick" && find . -type f) >"$w/list"
sed 's|^\./||' "$w/list" >"$w/files"
sort "$w/files" >"$w/list"
while IFS= read -r f; do
	mcopy -m -i "$img" "$w/stick/$f" "::/$f"
done <"$w/list"
xz -T2 -3 --block-size=64MiB <"$img" >/out/mos_amd64.img.xz

cp "$w/overlay.cpio.xz" /out/
{
	echo "rootfs.release $size $(sha256sum <"$w/rootfs.release" | cut -d' ' -f1)"
	echo "rootfs $(stat -c %s "$w/rootfs") $(sha256sum <"$w/rootfs" | cut -d' ' -f1)"
} >/out/rootfs.info
(cd /out && sha256sum mos_amd64.img.xz overlay.cpio.xz differences.tsv rootfs.info >SHA256SUMS)
