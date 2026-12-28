#!/bin/sh
# Builds the .deb in containers.
#   MOS_SRC=/path IMAGE_OUT=/path/out DRIVER=/path/nonraid_...deb ./build.sh
# IMAGE_OUT is the output of source/mos/image/build.sh (source/README.md),
# its web pages go into the last level. DOCKER="docker --context x" builds elsewhere.
set -eu
cd "$(dirname "$0")"
here=$(pwd)
image_out=${IMAGE_OUT:?set IMAGE_OUT} driver=${DRIVER:?set DRIVER}
DOCKER=${DOCKER:-docker}
node=node:22-bookworm-slim@sha256:c88745c2d38bc82ba20d2bdfdb18423b1d2b8968dbcfc6dbae140044ed14b31e
golang=golang:1.27-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e
limits="--memory=1500m --memory-swap=1500m"
version=$(sed -n "s/^ *version: '\([0-9]*\.[0-9]*\.[0-9]*\)',.*/\1/p" page/plugin.config.js)
[ -n "$version" ] || { echo "page/plugin.config.js needs a version N.N.N" >&2; exit 1; }
kernel=$(sed -n 's/^ *"kernel": *"\(.*\)".*/\1/p' release.json)
epoch=${SOURCE_DATE_EPOCH:-$(git log -1 --format=%ct)}
mkdir -p dist
tmp=$(mktemp -d "$here/dist/build.XXXXXX")
trap 'rm -rf -- "$tmp"' EXIT

./trees.sh "$tmp/trees"
xz -dc "$image_out/overlay.cpio.xz" >"$tmp/overlay.cpio"
mkdir "$tmp/in"
cp "$image_out/differences.tsv" "$tmp/overlay.cpio" "$tmp/in/"
cp "$driver" "$tmp/in/"
mv "$tmp/trees" "$tmp/in/trees"

tar -c page/package.json page/package-lock.json page/plugin.config.js page/vite.config.js page/index.html page/src |
	$DOCKER run --rm -i $limits "$node" sh -euc 'mkdir /w; cd /w; tar x; cd page; npm ci --no-audit --no-fund >&2; npm run build >&2; tar c dist' >"$tmp/page.tar"

deb=mos-feature-preview-$version-1+mos-plugin_amd64.deb
tar -c --exclude=.git LICENSE source/licenses go.mod main.go internal needs levels -C "$tmp" page.tar in |
	$DOCKER run --rm -i $limits -e V="$version" -e E="$epoch" -e D="$deb" -e K="$kernel" "$golang" sh -euc 'mkdir /w; cd /w; tar x
		r=root
		mkdir -p $r/DEBIAN $r/usr/bin/plugins $r/usr/share/mos-feature-preview $r/usr/share/doc/mos-feature-preview $r/var/www/mos-plugins
		CGO_ENABLED=0 GOARCH=amd64 go build -p 2 -trimpath -buildvcs=false -ldflags="-s -w -buildid= -X main.version=$V" -o $r/usr/bin/plugins/mos-feature-preview . >&2
		go run ./internal/gen -levels levels/sets.json -changes levels/changes.tsv -stock in/trees/stock $(for d in in/trees/[0-9]*; do printf " -level %s" "$d"; done) \
			-image in/differences.tsv -overlay in/overlay.cpio -driver in/*.deb -driver-version "$(dpkg-deb -f in/*.deb Version)" -kernel "$K" -out set >&2
		cp -R set/. $r/usr/share/mos-feature-preview/
		tar -xf page.tar; cp -R dist/feature-preview $r/var/www/mos-plugins/
		cp LICENSE $r/usr/share/doc/mos-feature-preview/copyright
		cp source/licenses/* $r/usr/share/doc/mos-feature-preview/
		printf "%s\n" "Package: mos-feature-preview" "Version: $V-1+mos-plugin" "Architecture: amd64" "Maintainer: luuvasara <dev@localhost>" "Description: Changes waiting to be merged into MOS, on a released MOS, and back" >$r/DEBIAN/control
		printf "%s\n" "#!/bin/sh" "# removed by hand: stock MOS first" "[ \"\$1\" != remove ] || /usr/bin/plugins/mos-feature-preview uninstall || true" >$r/DEBIAN/prerm
		find $r -type d -exec chmod 755 {} +
		find $r -type f -exec chmod 644 {} +
		chmod 755 $r/usr/bin/plugins/mos-feature-preview $r/DEBIAN/prerm
		find $r -exec touch -h -d @$E {} +
		du -sk $r/usr/share/mos-feature-preview >&2
		SOURCE_DATE_EPOCH=$E DPKG_DEB_THREADS_MAX=1 dpkg-deb --root-owner-group -Zxz --build $r $D >&2
		cat $D' >"dist/$deb.part"
mv "dist/$deb.part" "dist/$deb"
(cd dist && md5sum "$deb" | awk '{print $1}' >"$deb.md5" && sha256sum "$deb" && ls -l "$deb")
