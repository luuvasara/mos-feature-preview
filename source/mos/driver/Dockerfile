# syntax=docker/dockerfile:1@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183
# Builds the nonraid package for the MOS kernel. Run through build.sh.
# Every input is pinned: base image by digest, Debian packages by snapshot date,
# MOS kernel tree by sha256, nonraid sources by commit (and again by file checksums
# in driver/build.sh).
FROM debian:trixie@sha256:db311a288aef4e4e0a3c2c1de9a948150774c7a16ac449fc117c899faff8902c AS tools
ARG SNAPSHOT=20261218T000000Z
RUN sed -i -e "s|^URIs: http://deb.debian.org/debian-security|URIs: http://snapshot.debian.org/archive/debian-security/$SNAPSHOT|" \
        -e "s|^URIs: http://deb.debian.org/debian$|URIs: http://snapshot.debian.org/archive/debian/$SNAPSHOT|" \
        /etc/apt/sources.list.d/debian.sources \
    && apt-get -o Acquire::Check-Valid-Until=false -o Acquire::Retries=5 update -q \
    && apt-get install -qy --no-install-recommends gcc-14 gcc make patch bc flex bison libelf-dev libssl-dev kmod xz-utils

# The kernel as MOS publishes it: the built source tree, with .config and Module.symvers.
FROM scratch AS kernel-archive
ARG KERNEL=6.18.66-mos
ARG KERNEL_SHA256=9eb3a1815663aaa877349decf51ed1bebd9b7d4dc2eaadf833fb20e562458607
ADD --checksum=sha256:${KERNEL_SHA256} https://github.com/mos-nas/mos-kernel/releases/download/${KERNEL}/${KERNEL}_amd64.tar.xz /kernel.tar.xz

FROM tools AS kernel
# only what building an external module needs; the objects would cost gigabytes.
# One decoder thread: threaded xz takes gigabytes for this archive (3.4 GB seen).
RUN --mount=type=bind,from=kernel-archive,source=/kernel.tar.xz,target=/kernel.tar.xz \
    mkdir /kernel && tar -I 'xz -T1 --memlimit-decompress=1GiB' -xf /kernel.tar.xz -C /kernel \
        --exclude='*.o' --exclude='*.ko' --exclude='*.ko.xz' --exclude='*.a' \
        --exclude='./vmlinux' --exclude='./vmlinux.unstripped' --exclude='./Documentation/*' \
        --exclude='./lib/firmware' --exclude='./arch/x86/boot/compressed/vmlinux*'

FROM scratch AS nonraid-src
ADD --keep-git-dir=false https://github.com/qvr/nonraid.git#b649240d8dcd6efd69fcf5d22fd806adbc1e50ff /

FROM kernel AS build
ARG KERNEL=6.18.66-mos
ARG VERSION
ARG SOURCE_DATE_EPOCH
ENV KBUILD_BUILD_TIMESTAMP=@${SOURCE_DATE_EPOCH} KBUILD_BUILD_USER=preview KBUILD_BUILD_HOST=preview
COPY --from=nonraid-src / /src/nonraid
COPY driver /src/driver
COPY mos /src/mos
RUN /src/mos/package.sh

FROM scratch
COPY --from=build /out/ /
