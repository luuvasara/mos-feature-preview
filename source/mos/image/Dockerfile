# syntax=docker/dockerfile:1@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183
# Puts our parts into the released MOS image. Run through build.sh.
# Pinned: base image by digest, Debian packages by snapshot date, MOS image by sha256.
FROM debian:trixie@sha256:db311a288aef4e4e0a3c2c1de9a948150774c7a16ac449fc117c899faff8902c AS tools
ARG SNAPSHOT=20261218T000000Z
RUN sed -i -e "s|^URIs: http://deb.debian.org/debian-security|URIs: http://snapshot.debian.org/archive/debian-security/$SNAPSHOT|" \
        -e "s|^URIs: http://deb.debian.org/debian$|URIs: http://snapshot.debian.org/archive/debian/$SNAPSHOT|" \
        /etc/apt/sources.list.d/debian.sources \
    && apt-get -o Acquire::Check-Valid-Until=false -o Acquire::Retries=5 update -q \
    && apt-get install -qy --no-install-recommends mtools xz-utils cpio jq

FROM scratch AS release
ARG VERSION
ARG IMAGE_SHA256
ADD --checksum=sha256:${IMAGE_SHA256} https://github.com/mos-nas/mos-releases/releases/download/${VERSION}/mos_amd64.img.xz /release.img.xz

FROM tools AS build
ARG SOURCE_DATE_EPOCH
COPY . /in
RUN --mount=type=bind,from=release,source=/release.img.xz,target=/release.img.xz sh /in/image.sh

FROM scratch
COPY --from=build /out/ /
