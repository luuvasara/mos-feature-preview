<img src="images/feature-preview.png" alt="Feature Preview icon" width="96" align="right">

# mos-feature-preview

Feature preview for [MOS](https://docs.mos-official.net/), the Modular Operating System for NAS (network-attached storage), home servers and homelabs: our proposed changes to MOS, before they are merged, on a released MOS. Early fixes and features (NonRAID parity array, pools, SnapRAID, UPS, help texts, forms) behind one switch.

## Why this plugin

Without this plugin, a change proposed to MOS can be tried only by building the system yourself. So few people can say whether a change works for them before it is decided on. The plugin was made so that anybody with a test server can try the proposed changes and say what breaks.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/screenshot-1-dark.png">
  <img src="images/screenshot-1.png" alt="Feature Preview page with the switch off: what the changes add, what switching off again does and does not undo, and the Apply button">
</picture>

*Off after installing, and the page says what switching back does not undo before you switch on.*

**See the changes in pictures: [changes to MOS, before and after](https://luuvasara.github.io/mos-changes/).** That page also shows newer changes and plugins that are not in this package.

Not made or endorsed by MOS. It replaces files of a running MOS. Use it where you can restart the server and reach its boot stick.

- Made for exactly MOS 0.6.4 (stable), amd64.
- Off after installing. It is never switched on by itself.
- Off puts the released program files back. Some things do not go back, see below.

## Install

Open Settings, System Configuration, MOS Hub Settings and add [mos-templates](https://github.com/luuvasara/mos-templates), the list of our plugins and app templates: `https://github.com/luuvasara/mos-templates`. Then install "Feature Preview" from the hub. Installing changes nothing.

## Use

Open the plugin page, read "Switching off again", switch "Use the changes" on and press Apply. The MOS API restarts; the page is unreachable for up to two minutes, containers and shares keep running. Restart the server to get the parity driver of the set. A line at the bottom of every page and the version corner say that the system runs changed files.

Before the first switch-on, `/boot/config` is copied to `/boot/feature-preview-backup` on the boot stick. The copy holds passwords and keys.

## What it changes

| Area | In plain words |
|---|---|
| Parity array | A data disk can be taken out; a filled disk can join and parity is built again; a missing data disk is served from parity; no start that would disable a second disk; an existing array can be registered through the API; read-only pools and disks that are not mounted |
| Pools | Scripts before unmount and after mount; mergerfs disks with different file systems; a second yes before a disk is erased |
| SnapRAID | Schedules of every pool are kept; failed runs are reported as failed; what is left out of parity is a setting |
| Settings and start | Settings files are replaced in one step; Docker, LXC and virtual machines are not started when their pool is not mounted, but not yet at a server start ([see below](#at-a-server-start)) |
| UPS | The shutdown timer starts, low limits take effect, stopped services return when power returns, but are not asked back after a server restart ([see below](#at-a-server-start)) |
| Web pages | Help texts for fields, forms as tables, buttons with names, temperatures |
| Parity driver | Two fixes: a disk is compared by its serial number first; a disk stays invalid when parts of it could not be rebuilt |

The plugin page lists every change, and the [changes page](https://luuvasara.github.io/mos-changes/) shows many of them before and after. They are all on or all off.

While it is on, MOS's automatic update is skipped, so that it does not replace the changed system by itself. You still get MOS's notice of a new version; update by hand when you want it.

## At a server start

The plugin puts its files in place while the server is starting, from inside MOS's start script. Whatever runs after that as a program of its own is the changed one. The start script that is already running goes on as it was, so the changes to that script do not act during a server start:

- Docker, LXC and virtual machines are still told to start when their pool is not mounted, and no notification about it is sent.
- After a restart, what was stopped for a UPS power failure is not asked to start again. MOS starts what is set to start at a server start, as usual.

What does act at a server start:

- The folder of a pool that is not mounted is closed, so nothing new can be made in it while it is empty.
- Creating or updating a container with a path on such a pool is refused.
- The UPS shutdown timer and low limits.

Once the server is up, a service of a missing pool that is switched off and on in the web pages is held back, with a notification. What a power failure stopped is started when power returns while the server is still running, and also after the UPS settings are saved.

## What switching off does not undo

Off puts the released program files back. It does not rewrite what the changed system saved or did to your disks.

| Thing | On plain MOS | Before switching off |
|---|---|---|
| A pool set read-only | mounted writable | switch automount off for the pool |
| An imported (registered) array | not recognised; it can start with disks missing | switch automount off for the pool |
| A disk marked not to be mounted | mounted | switch automount off for the pool |
| Files moved, disks formatted, removed or added | stay as they are | |
| Saved settings | stay; MOS ignores what it does not know | |
| The parity driver | the changed one runs until a restart | |

The switch refuses to turn off while one of the first three pools has automount on. A long use of the changes followed by going back has not been tested.

## Switching off without the web page

Make an empty file named `feature-preview.off` in the top folder of the boot stick (on any computer) and start the server. The released files stay, and automount is switched off for pools that plain MOS would mount wrongly. Delete the file to switch on again.

If a start with the changes does not reach a working API, the next start is plain MOS by itself.

## New MOS release, rollback, update

On any other MOS release the plugin stays off, says so, and switches automount off for pools that plain MOS would mount wrongly. That is also what happens after "Update system" or "Rollback MOS" to another release. A new release needs a new version of this plugin.

## Faults

Switch it off and try again first. Report to [our issues](https://github.com/luuvasara/mos-feature-preview/issues), not to MOS, with the text of "Copy report" (or `mos-feature-preview report`). If the fault is there with it off as well, after a restart, it is probably not from these changes.

## Uninstall

Removing the plugin in MOS switches it off first. The copy of your settings stays on the boot stick.

## Licence and source

The plugin is AGPL-3.0. The complete source of what it puts on the system is in [source](source/): the upstream commits, the patches and the build scripts. API and web pages AGPL-3.0, start scripts GPL-3.0, parity driver GPL-2.0.

## Tested

The patches have their own tests. The package was tested in containers on the files of the released MOS 0.6.4 image, and in a virtual machine with virtual disks: switching on and off, restarts, the off file, a start that did not finish, uninstall, and switching off with a read-only array and a disk that is not mounted. Not tested on real hardware.
