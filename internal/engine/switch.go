package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"mos-feature-preview/needs"
)

const (
	settingsFile = dir + "/settings.json"
	tryingFile   = dir + "/boot-trying"
	needsDir     = "usr/share/mos-needs" // one JSON file per plugin: {"name": ..., "needs": [...], "optional": [...]}
	poolsFile    = "boot/config/pools.json"
	configDir    = "boot/config"
	backupDir    = "boot/feature-preview-backup" // outside the plugin folder: it stays after an uninstall
	backupLimit  = 256 << 20
)

// Settings is what the user chose; Blocked says why it is not in effect.
type Settings struct {
	Level   int    `json:"level"`
	Blocked string `json:"blocked,omitempty"`
}

func (e *Engine) Settings() (Settings, error) {
	var s Settings
	b, err := os.ReadFile(e.path(settingsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil // never set: stock
	}
	if err == nil {
		err = json.Unmarshal(b, &s)
	}
	if err != nil {
		return Settings{}, fmt.Errorf("settings.json cannot be read, so MOS stays stock: %w", err)
	}
	return s, nil
}

func (e *Engine) saveSettings(s Settings) error { return e.writeJSON(settingsFile, s) }

// pools reads pools.json keeping every field, so that writing it back loses nothing.
func (e *Engine) pools() ([]map[string]any, error) {
	b, err := os.ReadFile(e.path(poolsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var p []map[string]any
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.UseNumber()
	return p, d.Decode(&p)
}

// foreignPool says why stock MOS would mount this pool wrongly, or "".
func foreignPool(p map[string]any) string {
	if p["type"] != "nonraid" {
		return ""
	}
	var why []string
	if c, _ := p["config"].(map[string]any); fmt.Sprint(c["readonly"]) == "true" {
		why = append(why, "it is set read-only and stock MOS mounts it writable")
	}
	var ids, unmounted bool
	for _, key := range []string{"data_devices", "parity_devices"} {
		list, _ := p[key].([]any)
		for _, d := range list {
			m, _ := d.(map[string]any)
			if s, _ := m["array_id"].(string); s != "" {
				ids = true
			}
			if m["mount"] == false {
				unmounted = true
			}
		}
	}
	if ids {
		why = append(why, "it is an imported array, which stock MOS does not recognise and can start with disks missing")
	}
	if unmounted {
		why = append(why, "it has a disk that must not be mounted and stock MOS mounts it")
	}
	return strings.Join(why, "; ")
}

// Guard is one thing that has to be said, or done, before going back.
type Guard struct {
	Text    string `json:"text"`
	Refused bool   `json:"refused"` // not possible until the user changes something
}

// Guards says what going from the applied level down to target means on this system, now.
func (e *Engine) Guards(target int) []Guard {
	var out []Guard
	for _, p := range e.Plugins(target) {
		out = append(out, Guard{Text: "The plugin " + p + " needs a feature that goes away with this and will stop working."})
	}
	last := len(e.M.Levels) // the disk changes are in the highest level
	if target >= last {
		return out
	}
	pools, err := e.pools()
	if err != nil {
		return append(out, Guard{"pools.json cannot be read, so it is not known whether stock MOS can mount your pools.", true})
	}
	for _, p := range pools {
		if why := foreignPool(p); why != "" {
			name := fmt.Sprint(p["name"])
			if p["automount"] == false {
				out = append(out, Guard{Text: "Pool " + name + ": " + why + ". Do not mount it on stock MOS."})
			} else {
				out = append(out, Guard{"Pool " + name + ": " + why + ". Switch off automount for it (Pools page) first.", true})
			}
		}
	}
	return out
}

// Plugins lists installed plugins that have their needs met now and would not at the target level.
func (e *Engine) Plugins(target int) []string {
	gone := map[string]bool{}
	for i, l := range e.M.Levels {
		for _, r := range l.Features {
			if i >= target {
				gone[r.Feature] = true
			}
		}
	}
	files, _ := filepath.Glob(e.path(needsDir + "/*.json")) // the only error is a bad pattern
	var out []string
	for _, f := range files {
		var p struct {
			Name     string       `json:"name"`
			Needs    []needs.Need `json:"needs"`
			Optional []needs.Need `json:"optional"`
		}
		b, err := os.ReadFile(f)
		if err != nil || json.Unmarshal(b, &p) != nil || p.Name == "" {
			continue
		}
		mos, _ := needs.MOS(e.Root) // unknown version is never enough
		for _, n := range append(p.Needs, p.Optional...) {
			met, _ := needs.Check(e.Root, n)
			byMOS := n.MinMOS != "" && needs.AtLeast(mos, n.MinMOS)
			loses := slices.ContainsFunc(n.Features, func(r needs.Ref) bool { return gone[r.Feature] })
			if met && !byMOS && loses && !slices.Contains(out, p.Name) {
				out = append(out, p.Name)
			}
		}
	}
	sort.Strings(out)
	return out
}

// protect keeps stock MOS from mounting a pool it would get wrong: automount off. It returns the
// names of the pools it changed.
func (e *Engine) protect() ([]string, error) {
	pools, err := e.pools()
	if err != nil {
		return nil, err
	}
	var names []string
	for _, p := range pools {
		if foreignPool(p) != "" && p["automount"] != false {
			p["automount"] = false
			names = append(names, fmt.Sprint(p["name"]))
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	return names, e.writeJSON(poolsFile, pools)
}

// MOS installs the driver packages of the stick in the order of their paths, so the last one of a
// package name wins. MOS's own nonraid package is in drivers/nonraid-driver: ours must sort after it.
const driverDir = "boot/optional/drivers/zz-feature-preview"

func (e *Engine) driverPath() string {
	d := e.M.Driver
	return driverDir + "/" + d.Kernel + "/" + d.File
}

// driver puts the module package on the stick, or takes it off. MOS installs it at the next start.
// Any other package in our folder, ex. of an earlier version of this plugin, is removed.
func (e *Engine) driver(level int) error {
	d := e.M.Driver
	if d == nil {
		return nil
	}
	want := ""
	if level >= d.Level {
		want = e.path(e.driverPath())
	}
	debs, err := filepath.Glob(e.path(driverDir + "/*/*.deb"))
	if err != nil {
		return err
	}
	for _, deb := range debs {
		if deb != want {
			if err := os.Remove(deb); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	if want == "" {
		// only empty folders go; MOS lists a folder left here as a driver
		dirs, _ := filepath.Glob(e.path(driverDir + "/*")) // the pattern is fixed
		for _, dir := range append(dirs, e.path(driverDir)) {
			os.Remove(dir)
		}
		return nil
	}
	if have, _, err := e.content(e.driverPath()); err != nil || have == d.SHA256 {
		return err
	}
	data, err := fs.ReadFile(e.Blobs, d.SHA256)
	if err != nil || sum(data) != d.SHA256 {
		return errors.New("the driver package is missing or damaged; install this package again")
	}
	return e.replace(e.driverPath(), data, 0o644)
}

// installed returns the version of an installed package, "" when it is not installed.
func (e *Engine) installed(name string) (string, error) {
	b, err := os.ReadFile(e.path("var/lib/dpkg/status"))
	if err != nil {
		return "", err
	}
	for _, block := range strings.Split(string(b), "\n\n") {
		field := map[string]string{}
		for _, line := range strings.Split(block, "\n") {
			if k, v, ok := strings.Cut(line, ": "); ok {
				field[k] = v
			}
		}
		if field["Package"] == name && strings.HasSuffix(field["Status"], " installed") {
			return field["Version"], nil
		}
	}
	return "", nil
}

// DriverState compares the installed parity driver with what belongs to the files on the system.
// wrong means: switched on, but this is not the tested set. note is a sentence for the user.
func (e *Engine) DriverState() (wrong bool, note string) {
	d := e.M.Driver
	if d == nil {
		return false, ""
	}
	on := e.Applied() >= d.Level
	have, err := e.installed("nonraid-driver")
	if err != nil {
		return on, "It cannot be told which parity driver is installed: " + err.Error()
	}
	switch {
	case on && have != d.Version:
		if have == "" {
			have = "none"
		}
		why := "MOS installs drivers only at a start: restart the server. If this is still shown after a restart, another package was installed after ours."
		if _, err := os.Stat(e.path(e.driverPath())); err != nil {
			why = "The package of the set is not on the boot stick: switch off and on again, then restart."
		}
		return true, "NOT the tested set: the installed parity driver is " + have + ", the set has " + d.Version + ". " + why
	case !on && have == d.Version:
		return false, "The files are those of plain MOS, but the parity driver of the set (" + d.Version + ") stays installed until a restart."
	}
	return false, ""
}

// OffFiles switch everything off at the next start when one of them exists on the stick. A person
// makes it on another computer, with any content; editors like to add ".txt".
var OffFiles = []string{"boot/feature-preview.off", "boot/feature-preview.off.txt"}

// Off returns the off file that exists, or "".
func (e *Engine) Off() string {
	for _, f := range OffFiles {
		if _, err := os.Lstat(e.path(f)); !errors.Is(err, fs.ErrNotExist) {
			return "/" + f // also when it cannot be looked at: off is the safe side
		}
	}
	return ""
}

// Backup returns the folder with the copy of the settings taken for this release, or "".
func (e *Engine) Backup() string {
	p := backupDir + "/" + e.M.Release
	if _, err := os.Stat(e.path(p + "/complete")); err != nil {
		return ""
	}
	return "/" + p
}

// backup copies /boot/config once per release, before the first switch-on. The files hold passwords
// and keys: they stay on the same stick, and nothing of their content is printed.
func (e *Engine) backup() error {
	if e.Backup() != "" {
		return nil
	}
	to := backupDir + "/" + e.M.Release
	var size int64
	err := filepath.WalkDir(e.path(configDir), func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err // links and sockets are not settings
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if size += int64(len(data)); size > backupLimit {
			return errors.New("/boot/config holds more than 256 MiB")
		}
		rel, err := filepath.Rel(e.path(configDir), p)
		if err != nil {
			return err
		}
		return e.replace(to+"/config/"+filepath.ToSlash(rel), data, 0o600)
	})
	if err != nil {
		return fmt.Errorf("the settings could not be copied, so nothing is switched on: %w", err)
	}
	return e.replace(to+"/complete", []byte("copy of /boot/config taken before Feature Preview was first switched on\n"), 0o600)
}

// Set is the switch: 0 is stock. It returns the changed paths. confirm: the user has read the
// sentences of Guards.
func (e *Engine) Set(level int, confirm bool) ([]string, error) {
	if level < 0 || level > len(e.M.Levels) {
		return nil, fmt.Errorf("there is no level %d", level)
	}
	unlock, err := e.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if level < e.Applied() {
		for _, g := range e.Guards(level) {
			if g.Refused {
				return nil, errors.New(g.Text)
			}
			if !confirm {
				return nil, errors.New(g.Text + " Confirm to go on.")
			}
		}
	}
	if level > 0 {
		if f := e.Off(); f != "" {
			return nil, errors.New("the off file " + f + " exists; delete it to switch the preview on")
		}
		if e.Applied() == 0 {
			if err := e.Release(); err != nil {
				return nil, err
			}
			if err := e.backup(); err != nil {
				return nil, err
			}
		}
	}
	var changed []string
	if level == 0 {
		changed, err = e.Restore()
	} else {
		changed, err = e.Apply(level)
	}
	if err != nil {
		return changed, err
	}
	if err := e.driver(level); err != nil {
		if level == 0 {
			return changed, err
		}
		undone, _ := e.Restore() // Restore reports by itself what it could not undo at the next look
		return append(changed, undone...), fmt.Errorf("the driver could not be put on the stick, stock MOS again: %w", err)
	}
	return changed, e.saveSettings(Settings{Level: level})
}

// Fail puts stock back after something went wrong, remembers why and keeps the level from being
// applied again until the user chooses it once more. It returns the message for a notification.
func (e *Engine) Fail(reason string) ([]string, string) {
	s, err := e.Settings()
	if err != nil {
		reason += "; " + err.Error()
	}
	s.Blocked = reason
	msg := "Stock MOS is back: " + reason
	changed, err := e.Restore()
	if err != nil {
		msg += ". Not everything could be put back (" + err.Error() + "): restart the server"
	}
	if err := e.driver(0); err != nil {
		msg += ". The driver package could not be removed from the stick: " + err.Error()
	}
	if names, err := e.protect(); err != nil {
		msg += ". Your pools could not be checked: " + err.Error()
	} else if len(names) > 0 {
		msg += ". Automount was switched off for " + strings.Join(names, ", ") + ", stock MOS would mount it wrongly"
	}
	if err := e.saveSettings(s); err != nil {
		msg += ". This could not be saved: " + err.Error()
	}
	return changed, msg
}

// Boot runs from mos_start, before the pools are mounted and the API starts. A marker on the stick
// stays until Verify has seen the API answer: a start that never got that far is not tried again.
func (e *Engine) Boot() (msg string) {
	unlock, err := e.Lock()
	if err != nil {
		return err.Error()
	}
	defer unlock()
	s, err := e.Settings()
	if err != nil {
		_, msg = e.Fail(err.Error())
		return msg
	}
	if s.Level == 0 {
		return ""
	}
	if f := e.Off(); f != "" {
		_, msg = e.Fail("the off file " + f + " exists. A parity driver that was already installed at this start goes at the next")
		return msg
	}
	if s.Blocked != "" {
		_, msg = e.Fail(s.Blocked)
		return msg
	}
	if _, err := os.Stat(e.path(tryingFile)); err == nil {
		os.Remove(e.path(tryingFile))
		_, msg = e.Fail("the last start with the changes did not get as far as a working API")
		return msg
	}
	if err := e.writeJSON(tryingFile, s); err != nil {
		_, msg = e.Fail("the stick cannot be written: " + err.Error())
		return msg
	}
	_, err = e.Apply(s.Level)
	if err == nil {
		err = e.driver(s.Level)
	}
	if err != nil {
		os.Remove(e.path(tryingFile))
		_, msg = e.Fail(err.Error())
		return msg
	}
	return ""
}

// Trying says whether Boot applied something that Verify has not yet confirmed.
func (e *Engine) Trying() bool { _, err := os.Stat(e.path(tryingFile)); return err == nil }

func (e *Engine) Confirmed() error {
	err := os.Remove(e.path(tryingFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Uninstall leaves stock files, no driver package and no pool that stock MOS would mount wrongly.
// MOS removes the plugin whatever happens here, so nothing is refused.
func (e *Engine) Uninstall() ([]string, []string, error) {
	unlock, err := e.Lock()
	if err != nil {
		return nil, nil, err
	}
	defer unlock()
	var says []string
	for _, g := range e.Guards(0) {
		says = append(says, g.Text)
	}
	names, perr := e.protect()
	if len(names) > 0 {
		says = append(says, "Automount was switched off for "+strings.Join(names, ", ")+".")
	}
	changed, err := e.Restore()
	return changed, says, errors.Join(err, perr, e.driver(0), e.Confirmed())
}
