package engine

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"mos-feature-preview/needs"
)

// Three files: one changed at both levels, one changed at level 2 only, one added at level 2.
var stock = map[string]string{"usr/a": "a0", "usr/b": "b0"}
var level1 = map[string]string{"usr/a": "a1", "usr/b": "b0"}
var level2 = map[string]string{"usr/a": "a2", "usr/b": "b2", "usr/new/c": "c2"}

func sumOf(s string) string {
	if s == "" {
		return ""
	}
	return sum([]byte(s))
}

func put(t *testing.T, root, name, data string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T) *Engine {
	t.Helper()
	root := t.TempDir()
	put(t, root, "etc/mos-release.json", `{"mos":{"version":"0.6.4","channel":"stable"}}`)
	put(t, root, "boot/config/system.json", "{}")
	for p, d := range stock {
		put(t, root, p, d)
	}
	blobs := fstest.MapFS{}
	m := Manifest{Release: "0.6.4-stable", Levels: []Level{
		{Name: "fixes", Features: []needs.Ref{{Feature: "one", Revision: 1}}},
		{Name: "everything", Features: []needs.Ref{{Feature: "two", Revision: 1}}},
	}}
	for _, p := range []string{"usr/a", "usr/b", "usr/new/c"} {
		f := File{Path: p, Stock: sumOf(stock[p]), Mode: 0o755}
		for _, l := range []map[string]string{level1, level2} {
			f.Level = append(f.Level, sumOf(l[p]))
			if l[p] != "" {
				blobs[sumOf(l[p])] = &fstest.MapFile{Data: []byte(l[p])}
			}
		}
		m.Files = append(m.Files, f)
	}
	blobs[sumOf("deb")] = &fstest.MapFile{Data: []byte("deb")}
	m.Driver = &Driver{Kernel: "6.1-mos", File: "d.deb", Version: "1+set", SHA256: sumOf("deb"), Level: 2}
	return &Engine{Root: root, M: m, Blobs: blobs}
}

// check fails the test unless the three files are exactly those of want
func check(t *testing.T, e *Engine, want map[string]string) {
	t.Helper()
	for _, p := range []string{"usr/a", "usr/b", "usr/new/c"} {
		b, err := os.ReadFile(e.path(p))
		if want[p] == "" {
			if !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s should not exist: %q %v", p, b, err)
			}
		} else if string(b) != want[p] {
			t.Errorf("%s is %q, want %q (%v)", p, b, want[p], err)
		}
		if _, err := os.Stat(e.path(p) + part); err == nil {
			t.Errorf("%s: a temporary file is left", p)
		}
	}
}

func listed(e *Engine) bool {
	ok, _ := needs.Check(e.Root, needs.Need{What: "x", Features: []needs.Ref{{Feature: "one", Revision: 1}}})
	return ok
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestLevelsAndBack(t *testing.T) {
	e := setup(t)
	for _, step := range []struct {
		level int
		want  map[string]string
	}{{1, level1}, {2, level2}, {2, level2}, {1, level1}, {2, level2}, {0, stock}} {
		_, err := e.Set(step.level, true)
		must(t, err)
		check(t, e, step.want)
		if e.Applied() != step.level || listed(e) != (step.level > 0) {
			t.Errorf("level %d: applied %d, listed %v", step.level, e.Applied(), listed(e))
		}
		_, err = os.Stat(e.path(e.driverPath()))
		if (err == nil) != (step.level == 2) {
			t.Errorf("level %d: driver on the stick: %v", step.level, err)
		}
	}
}

// A file that is there keeps its mode, whatever the manifest says: a script that loses its exec bit
// does not run. A new file takes the manifest's.
func TestModesAreKept(t *testing.T) {
	e := setup(t)
	must(t, os.Chmod(e.path("usr/a"), 0o750))
	for i := range e.M.Files {
		e.M.Files[i].Mode = 0o644
	}
	e.M.Files[2].Mode = 0o755 // usr/new/c, not in stock
	for _, level := range []int{2, 0} {
		_, err := e.Set(level, true)
		must(t, err)
		info, err := os.Stat(e.path("usr/a"))
		must(t, err)
		if got := info.Mode().Perm(); got != 0o750 {
			t.Errorf("level %d: usr/a has mode %o, it had 750", level, got)
		}
		if level == 2 {
			info, err = os.Stat(e.path("usr/new/c"))
			must(t, err)
			if got := info.Mode().Perm(); got != 0o755 {
				t.Errorf("the new file has mode %o, want 755", got)
			}
		}
	}
}

func TestRefusedUntouched(t *testing.T) {
	cases := map[string]func(*Engine){
		"wrong checksum": func(e *Engine) { put(t, e.Root, "usr/b", "edited by hand") },
		"unknown release": func(e *Engine) {
			put(t, e.Root, "etc/mos-release.json", `{"mos":{"version":"0.6.5","channel":"stable"}}`)
		},
		"a new file that is already there": func(e *Engine) { put(t, e.Root, "usr/new/c", "someone's") },
		"a link": func(e *Engine) {
			must(t, os.Rename(e.path("usr/b"), e.path("usr/real-b")))
			must(t, os.Symlink("real-b", e.path("usr/b")))
		},
		"damaged blob": func(e *Engine) { e.Blobs.(fstest.MapFS)[sumOf("b2")].Data = []byte("cut") },
	}
	for name, breakIt := range cases {
		e := setup(t)
		breakIt(e)
		before, _ := os.ReadFile(e.path("usr/a"))
		if _, err := e.Set(2, false); err == nil {
			t.Errorf("%s: applied", name)
		}
		after, _ := os.ReadFile(e.path("usr/a"))
		if string(before) != "a0" || string(after) != "a0" || listed(e) {
			t.Errorf("%s: something was changed", name)
		}
	}
}

var steps = []string{"write usr/b", "verify usr/b", "rename usr/a", "rename usr/b", "rename usr/new/c"}

func TestFailureAtEveryStepLeavesStock(t *testing.T) {
	for _, at := range append(steps, "write "+needs.ListFile) {
		e := setup(t)
		hit := false
		e.Fault = func(step string) error {
			if step == at && !hit {
				hit = true
				return errors.New("no space left")
			}
			return nil
		}
		if _, err := e.Set(2, false); err == nil || !hit {
			t.Errorf("%s: err=%v hit=%v", at, err, hit)
		}
		check(t, e, stock)
		if listed(e) {
			t.Errorf("%s: features still listed", at)
		}
	}
}

// A panic stands for the process being killed: nothing after it runs, also not the cleaning up.
func TestKilledInTheMiddle(t *testing.T) {
	for _, at := range steps {
		e := setup(t)
		e.Fault = func(step string) error {
			if step == at {
				panic("killed")
			}
			return nil
		}
		func() {
			defer func() { recover() }()
			e.Apply(2)
		}()
		e.Fault = nil
		if listed(e) {
			t.Errorf("%s: features listed after a kill", at)
		}
		_, err := e.Restore()
		must(t, err)
		check(t, e, stock)
		_, err = e.Apply(2)
		must(t, err)
		check(t, e, level2)
	}
}

func TestRestoreLeavesForeignChange(t *testing.T) {
	e := setup(t)
	_, err := e.Set(2, false)
	must(t, err)
	put(t, e.Root, "usr/a", "somebody else")
	_, err = e.Restore()
	if err == nil || !strings.Contains(err.Error(), "/usr/a") {
		t.Fatal(err)
	}
	check(t, e, map[string]string{"usr/a": "somebody else", "usr/b": "b0"})
}

func TestSecondRunRefused(t *testing.T) {
	e := setup(t)
	unlock, err := e.Lock()
	must(t, err)
	if _, err := e.Set(1, false); err == nil || !strings.Contains(err.Error(), "in progress") {
		t.Fatal(err)
	}
	unlock()
	_, err = e.Set(1, false)
	must(t, err)
}

// restart puts the RAM part back to stock, the stick (boot/) stays
func restart(t *testing.T, e *Engine) {
	must(t, os.RemoveAll(e.path("run")))
	must(t, os.RemoveAll(e.path("usr/new")))
	for p, d := range stock {
		put(t, e.Root, p, d)
	}
}

func TestBootAndLoopGuard(t *testing.T) {
	e := setup(t)
	_, err := e.Set(2, false)
	must(t, err)
	restart(t, e)
	check(t, e, stock)
	if msg := e.Boot(); msg != "" || !e.Trying() {
		t.Fatal(msg)
	}
	check(t, e, level2)
	must(t, e.Confirmed()) // the API answered
	restart(t, e)
	if msg := e.Boot(); msg != "" {
		t.Fatal(msg)
	}
	// no Confirmed: the next start must not try again
	restart(t, e)
	if msg := e.Boot(); !strings.Contains(msg, "Stock MOS is back") {
		t.Fatal(msg)
	}
	check(t, e, stock)
	if s, _ := e.Settings(); s.Blocked == "" || s.Level != 2 {
		t.Fatal(s)
	}
	restart(t, e)
	e.Boot()
	check(t, e, stock)
	_, err = e.Set(2, false) // chosen again by the user
	must(t, err)
	check(t, e, level2)
}

const imported = `[{"name":"old","type":"nonraid","automount":true,"extra":12345678901234567,"data_devices":[{"slot":1,"array_id":"X_1"}]},{"name":"plain","type":"btrfs","automount":true}]`

func TestGuardsForPools(t *testing.T) {
	e := setup(t)
	_, err := e.Set(2, false)
	must(t, err)
	put(t, e.Root, poolsFile, imported)
	if _, err := e.Set(0, true); err == nil || !strings.Contains(err.Error(), "automount") {
		t.Fatal("imported pool with automount must stop the switch, also when confirmed:", err)
	}
	check(t, e, level2)
	put(t, e.Root, poolsFile, strings.Replace(imported, `"automount":true,"extra"`, `"automount":false,"extra"`, 1))
	if _, err := e.Set(1, false); err == nil || !strings.Contains(err.Error(), "Confirm") {
		t.Fatal(err)
	}
	var all []string
	for _, g := range e.Guards(0) {
		all = append(all, g.Text)
	}
	if s := strings.Join(all, " "); !strings.Contains(s, "old") || strings.Contains(s, "plain") {
		t.Fatal(s)
	}
	_, err = e.Set(1, true)
	must(t, err)
	check(t, e, level1)
}

func TestNewReleaseProtectsForeignPools(t *testing.T) {
	e := setup(t)
	_, err := e.Set(2, false)
	must(t, err)
	put(t, e.Root, poolsFile, imported)
	restart(t, e)
	put(t, e.Root, "etc/mos-release.json", `{"mos":{"version":"0.7.0","channel":"stable"}}`)
	msg := e.Boot()
	if !strings.Contains(msg, "made for MOS 0.6.4-stable") || !strings.Contains(msg, "Automount was switched off for old") {
		t.Fatal(msg)
	}
	check(t, e, stock)
	b, _ := os.ReadFile(e.path(poolsFile))
	if !strings.Contains(string(b), "12345678901234567") {
		t.Fatal("a field of pools.json was lost:", string(b))
	}
	pools, err := e.pools()
	must(t, err)
	if pools[0]["automount"] != false || pools[1]["automount"] != true {
		t.Fatal(pools)
	}
	if _, err := os.Stat(e.path(e.driverPath())); err == nil {
		t.Fatal("the driver is still on the stick")
	}
}

func TestOffFileAndSettingsCopy(t *testing.T) {
	e := setup(t)
	put(t, e.Root, "boot/config/api/a-secret.json", "secret")
	_, err := e.Set(2, false)
	must(t, err)
	b, err := os.ReadFile(e.path(backupDir + "/0.6.4-stable/config/api/a-secret.json"))
	if string(b) != "secret" || e.Backup() == "" {
		t.Fatal(err, e.Backup())
	}
	restart(t, e)
	put(t, e.Root, "boot/feature-preview.off.txt", "")
	if msg := e.Boot(); !strings.Contains(msg, "off file /boot/feature-preview.off.txt") {
		t.Fatal(msg)
	}
	check(t, e, stock)
	if _, err := e.Set(2, false); err == nil {
		t.Fatal("switched on with the off file there")
	}
	must(t, os.Remove(e.path("boot/feature-preview.off.txt")))
	_, err = e.Set(2, false)
	must(t, err)
	check(t, e, level2)
}

// Without the copy of the settings nothing is switched on.
func TestNoCopyNoSwitch(t *testing.T) {
	e := setup(t)
	put(t, e.Root, "boot/config/system.json", "{}")
	e.Fault = func(step string) error {
		if strings.HasPrefix(step, "write "+backupDir) {
			return errors.New("no space left")
		}
		return nil
	}
	if _, err := e.Set(2, false); err == nil || !strings.Contains(err.Error(), "nothing is switched on") {
		t.Fatal(err)
	}
	check(t, e, stock)
}

// MOS installs the packages in the order of their paths and its own folder is nonraid-driver.
func TestDriverOrderAndState(t *testing.T) {
	e := setup(t)
	if "boot/optional/drivers/nonraid-driver/" >= driverDir {
		t.Fatal("our package would be installed before MOS's and lose")
	}
	dpkg := func(version string) {
		put(t, e.Root, "var/lib/dpkg/status", "Package: other\nStatus: install ok installed\nVersion: 1+set\n\nPackage: nonraid-driver\nStatus: install ok installed\nVersion: "+version+"\n")
	}
	dpkg("1")
	if wrong, note := e.DriverState(); wrong || note != "" {
		t.Fatal("plain MOS with its own driver:", note)
	}
	put(t, e.Root, driverDir+"/6.1-mos/old.deb", "old")
	_, err := e.Set(2, false)
	must(t, err)
	if _, err := os.Stat(e.path(driverDir + "/6.1-mos/old.deb")); err == nil {
		t.Fatal("the package of an earlier version stays")
	}
	if wrong, note := e.DriverState(); !wrong || !strings.Contains(note, "NOT the tested set") || !strings.Contains(note, "restart") {
		t.Fatal("MOS's driver with the patched files:", wrong, note)
	}
	dpkg("1+set")
	if wrong, note := e.DriverState(); wrong || note != "" {
		t.Fatal("control: the set's driver:", note)
	}
	put(t, e.Root, "var/lib/dpkg/status", "Package: nonraid-driver\nStatus: deinstall ok config-files\nVersion: 1+set\n")
	if wrong, note := e.DriverState(); !wrong || !strings.Contains(note, "none") {
		t.Fatal("removed package:", wrong, note)
	}
	dpkg("1+set")
	_, err = e.Set(0, true)
	must(t, err)
	if wrong, note := e.DriverState(); wrong || !strings.Contains(note, "until a restart") {
		t.Fatal("switched off, not restarted:", wrong, note)
	}
	if _, err := os.Stat(e.path(driverDir)); err == nil {
		t.Fatal("an empty driver folder stays")
	}
}

func TestUninstallAndDependentPlugins(t *testing.T) {
	e := setup(t)
	_, err := e.Set(2, false)
	must(t, err)
	put(t, e.Root, needsDir+"/x.json", `{"name":"x","needs":[{"what":"two","features":[{"feature":"two","revision":1}]}]}`)
	put(t, e.Root, needsDir+"/y.json", `{"name":"y","needs":[{"what":"one","features":[{"feature":"one","revision":1}]}]}`)
	put(t, e.Root, needsDir+"/broken.json", `{`)
	if got := e.Plugins(1); len(got) != 1 || got[0] != "x" {
		t.Fatal(got)
	}
	if got := e.Plugins(0); len(got) != 2 {
		t.Fatal(got)
	}
	_, says, err := e.Uninstall()
	must(t, err)
	if len(says) != 2 {
		t.Fatal(says)
	}
	check(t, e, stock)
	if _, err := os.Stat(e.path(e.driverPath())); err == nil || listed(e) {
		t.Fatal("something is left")
	}
}
