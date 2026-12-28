#!/bin/sh
# release/run.sh MOS_IMAGE_DIR DEB : the package on the files of the released image, in a container.
# MOS_IMAGE_DIR holds mos_amd64.img.xz of the release, on the machine DOCKER runs on. Switches on,
# starts the patched API, switches off, removes the package and compares checksums. No hardware.
set -eu
dir=${1:?folder with mos_amd64.img.xz, as the docker host sees it} deb=${2:?the package}
DOCKER=${DOCKER:-docker}
IMAGE=mos-feature-preview-released
trap '$DOCKER image rm -f "$IMAGE" >/dev/null || true' EXIT
$DOCKER run --rm --memory=1500m --memory-swap=1500m -v "$dir:/dl:ro" debian:trixie-slim sh -euc '
	apt-get -qq update >&2; apt-get -qqy install mtools cpio xz-utils >&2
	xz -T1 -dc /dl/mos_amd64.img.xz | dd of=/img bs=1M conv=sparse iflag=fullblock status=none
	mcopy -i /img ::/rootfs /rootfs; rm /img
	mkdir /r; cd /r; rm -f /img; xz -T1 -dc /rootfs | cpio -idm --quiet --no-absolute-filenames; test -e bin/bash -o -e usr/bin/bash; test -x usr/bin/dpkg; tar -c .' |
	$DOCKER import - "$IMAGE" >/dev/null
tar_in() { cat "$deb" | $DOCKER run -i --rm --network none --memory=1500m --memory-swap=1500m "$IMAGE" /bin/bash -c "$script"; }
script='
cat >/root/p.deb
fail=0
ok() { echo "PASS $*"; }
ko() { echo "FAIL $*"; fail=1; }
P=/usr/bin/plugins/mos-feature-preview
files() { find /usr/local/lib/mos-api /usr/local/lib/functions /usr/local/bin /etc/init.d /etc/nginx /etc/mos-release.json /var/www \
	-path /var/www/mos-plugins -prune -o -type f -print0 | sort -z | xargs -0 sha256sum; }
modes() { find /usr/local/lib/mos-api /usr/local/lib/functions /usr/local/bin /etc/init.d /etc/nginx /etc/mos-release.json /var/www \
	-path /var/www/mos-plugins -prune -o -type f -print0 | sort -z | xargs -0 stat -c "%a %n"; }
# every released file has the mode it had: a script without its exec bit does not run
kept_modes() { d=$(modes | diff /root/stock.modes - | grep "^<"); [ -z "$d" ] && ok "$1: every released file keeps its mode" || { ko "$1: modes changed"; echo "$d" | head -n 20; }; }
health() { curl -s -m 5 --unix-socket /run/mos-api.sock http://mos/health; }
wait_api() { for i in $(seq 60); do health >/dev/null && return 0; sleep 1; done; return 1; }
mkdir -p /run /boot/config/system /var/log
echo "{\"webui\":{\"https_enabled\":false}}" >/boot/config/system.json
[ -f /boot/config/network.json ] || echo "{\"interfaces\":[]}" >/boot/config/network.json
# nginx.conf is written by MOS at each start of nginx, from mos.conf: start it first, as MOS has done
/etc/init.d/nginx start >/dev/null
[ -s /etc/nginx/nginx.conf ] && ok "control: nginx runs from its generated file" || ko "control: no nginx.conf"
files >/root/stock.sum
modes >/root/stock.modes
[ -x /usr/local/bin/mos-mount_disks ] && ok "control: the released mos-mount_disks is executable" || ko "control: no released mos-mount_disks"
dpkg -i /root/p.deb >/root/dpkg.log 2>&1 && ok "package installs" || { ko "dpkg"; cat /root/dpkg.log; }
v=$($P status | jq -r .plugin); [ "$v-1+mos-plugin" = "$(dpkg-query -W -f "\${Version}" mos-feature-preview)" ] && ok "program and package are version $v" || ko "program says $v"
[ -z "$(files | diff /root/stock.sum -)" ] && ok "installing changes nothing" || ko "install changed files"
/etc/init.d/api start; wait_api && ok "control: the released API answers: $(health)" || ko "control: no released API"
$P set 1 && ok "switched on" || ko "set 1"
n=$(files | diff /root/stock.sum - | grep -c "^>"); [ "$n" -gt 20 ] && ok "control: $n files differ from the release" || ko "only $n files differ"
kept_modes "switched on"
# the program restarts the API a few seconds after the change
[ "$(jq -r .mos.name /etc/mos-release.json)" = "Feature Preview" ] && [ "$(jq -r .mos.version /etc/mos-release.json)" = 0.6.4 ] && ok "MOS names itself Feature Preview, version unchanged" || ko "mos-release.json: $(cat /etc/mos-release.json)"
sleep 20; wait_api && ok "the patched API answers: $(health)" || { ko "no patched API"; tail -30 /var/log/api/* 2>/dev/null; }
[ "$($P status | jq -r .applied)" = 1 ] && ok "still switched on after its own health check" || ko "applied: $($P status | jq -c "{applied,blocked}")"
grep -q "immutable\";" /etc/nginx/nginx.conf && ok "nginx.conf is made from the patched template" || ko "nginx.conf still from the released template"
$P report | head -n 12
[ "$($P status | jq -r .incomplete)" = true ] && ok "before a restart: says the driver is not from the set" || ko "claims to be complete with no driver installed"
dpkg -i /boot/optional/drivers/zz-feature-preview/*/*.deb >/dev/null 2>&1
[ "$($P status | jq -r .incomplete)" = false ] && ok "complete once that package is installed" || ko "driver: $($P status | jq -r .driver)"
$P set 0 confirm && ok "switched off" || ko "set 0"
# nginx and the API follow a few seconds later; nginx writes nginx.conf when it starts
sleep 20
[ -z "$(files | diff /root/stock.sum -)" ] && ok "every file is the released one again" || { ko "differs"; files | diff /root/stock.sum -; }
kept_modes "switched off"
wait_api && ok "the released API answers again" || ko "no API after off"
$P set 1 >/dev/null && ok "on again" || ko "set 1 again"
sleep 20
dpkg -r mos-feature-preview >/root/dpkg.log 2>&1 && ok "package removed while on" || { ko "dpkg -r"; cat /root/dpkg.log; }
sleep 20
[ -z "$(files | diff /root/stock.sum -)" ] && ok "released files after removal" || { ko "differs after removal"; files | diff /root/stock.sum -; }
kept_modes "after removal"
ls /boot/feature-preview-backup/*/complete >/dev/null && ok "the copy of the settings stays" || ko "copy of settings gone"
exit $fail'
tar_in
