# Source of the changes

Everything the package puts on a MOS system is made from public commits of MOS, the patches in this folder and the build scripts here.

| What | Upstream and commit | Patches | Licence |
|---|---|---|---|
| API | [mos-nas/mos-api](https://github.com/mos-nas/mos-api), `mos/pins` | `mos/patches/mos-api` | [AGPL-3.0](../LICENSE) |
| Web pages | [mos-nas/mos-frontend](https://github.com/mos-nas/mos-frontend), `mos/pins` | `mos/patches/mos-frontend` | [AGPL-3.0](../LICENSE) |
| Start scripts | [mos-nas/mos-rootfs](https://github.com/mos-nas/mos-rootfs), `mos/pins` | `mos/patches/mos-rootfs` | [GPL-3.0](licenses/GPL-3.0) |
| Parity driver | [qvr/nonraid](https://github.com/qvr/nonraid), commit in `driver/build.sh` | `driver/patches` | [GPL-2.0](licenses/GPL-2.0) |

The released files of MOS 0.6.4 correspond to the commits in `../release.json`; the commits in `mos/pins` are newer, so the set also holds what MOS changed after that release.

## Build

Needs git, Docker with BuildKit and network access. `DOCKER="docker --context x"` builds on another machine.

```sh
# clones of mos-api, mos-rootfs and mos-frontend in one folder
export MOS_SRC=/path/to/clones
sh mos/driver/build.sh /path/to/driver-out
sh mos/image/build.sh /path/to/driver-out/nonraid_*.deb /path/to/image-out
cd .. && IMAGE_OUT=/path/to/image-out DRIVER=/path/to/driver-out/nonraid_20260926+preview1-1+mos_amd64.deb ./build.sh
```

The image build downloads the released MOS image, checks its checksum, and fails when the released files differ from the stated commits.
