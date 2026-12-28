package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"mos-feature-preview/needs"
)

const (
	dir      = "boot/optional/plugins/feature-preview" // on the stick
	stateDir = "run/mos-feature-preview"               // in RAM, gone at a restart like the changes
	part     = ".feature-preview-new"
)

// Engine works below Root ("/" on a server). Blobs holds the files of the set by SHA-256.
// Fault is for the tests: an error from it is a failure at that step.
type Engine struct {
	Root  string
	M     Manifest
	Blobs fs.FS
	Fault func(step string) error
}

type entry struct {
	Path  string   `json:"path"`
	Stock string   `json:"stock"`
	Mode  uint32   `json:"mode"`
	Ours  []string `json:"ours"` // every content this package may have written there
}

type record struct {
	Level int     `json:"level"`
	Files []entry `json:"files"`
}

func (e *Engine) path(p string) string { return filepath.Join(e.Root, p) }

func (e *Engine) fault(step string) error {
	if e.Fault != nil {
		return e.Fault(step)
	}
	return nil
}

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// content returns the SHA-256 of a regular file, "" when there is none. A link anywhere in the path
// is refused: writing through it would change a file that was never checked.
func (e *Engine) content(p string) (string, []byte, error) {
	if !filepath.IsLocal(p) {
		return "", nil, fmt.Errorf("%s: not a path below the root", p)
	}
	at := e.Root
	parts := strings.Split(p, "/")
	for i, name := range parts {
		at = filepath.Join(at, name)
		info, err := os.Lstat(at)
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil, nil
		}
		if err != nil {
			return "", nil, err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return "", nil, fmt.Errorf("/%s is reached through a link, which stock MOS does not have", p)
		}
		if i == len(parts)-1 && !info.Mode().IsRegular() {
			return "", nil, fmt.Errorf("/%s is not a regular file", p)
		}
	}
	b, err := os.ReadFile(at)
	if err != nil {
		return "", nil, err
	}
	return sum(b), b, nil
}

// prepare writes data beside the target and reads it back. rename puts it in place.
func (e *Engine) prepare(p string, data []byte, mode uint32) error {
	full := e.path(p)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	// A file that is there keeps its mode (the release's: a script without its exec bit does not
	// run); mode is for a new one.
	if info, err := os.Lstat(full); err == nil && info.Mode().IsRegular() {
		mode = uint32(info.Mode().Perm())
	}
	tmp := full + part
	os.Remove(tmp) // a leftover of a run that was killed
	if err := e.fault("write " + p); err != nil {
		return err
	}
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fs.FileMode(mode))
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(fs.FileMode(mode))
	}
	if err == nil {
		err = f.Sync()
	}
	if c := f.Close(); err == nil {
		err = c
	}
	if err == nil {
		err = e.fault("verify " + p)
	}
	if err == nil {
		var back []byte
		back, err = os.ReadFile(tmp)
		if err == nil && sum(back) != sum(data) {
			err = fmt.Errorf("/%s: what was written is not what was read back", p)
		}
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

func (e *Engine) rename(p string) error {
	if err := e.fault("rename " + p); err != nil {
		return err
	}
	return os.Rename(e.path(p)+part, e.path(p))
}

func (e *Engine) replace(p string, data []byte, mode uint32) error {
	if err := e.prepare(p, data, mode); err != nil {
		return err
	}
	return e.rename(p)
}

func (e *Engine) writeJSON(p string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return e.replace(p, b, 0o644)
}

func (e *Engine) readRecord() (record, error) {
	var r record
	b, err := os.ReadFile(e.path(stateDir + "/record.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return r, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &r)
	}
	if err != nil {
		return r, fmt.Errorf("the record of the changed files cannot be read; a restart gives stock MOS: %w", err)
	}
	return r, nil
}

// Lock keeps two runs apart. The second one is refused, it does not wait.
func (e *Engine) Lock() (func(), error) {
	p := e.path(stateDir + "/lock")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(p, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, errors.New("another change is in progress; try again in a minute")
	}
	return func() { f.Close() }, nil
}

// Release says why the set cannot be used on this system, or nil.
func (e *Engine) Release() error {
	v, err := needs.MOS(e.Root)
	if err != nil {
		return fmt.Errorf("the MOS version cannot be read: %w", err)
	}
	if v != e.M.Release {
		return fmt.Errorf("this package is made for MOS %s and this is %s; install a package made for it, or stay on stock", e.M.Release, v)
	}
	return nil
}

// Apply brings the files to a level (1..n). It returns the paths it changed. On any failure the
// files are stock again, or were never touched.
func (e *Engine) Apply(level int) (changed []string, err error) {
	if level < 1 || level > len(e.M.Levels) {
		return nil, fmt.Errorf("there is no level %d", level)
	}
	if err := e.Release(); err != nil {
		return nil, err
	}
	old, err := e.readRecord()
	if err != nil {
		return nil, err
	}
	known := map[string]entry{}
	for _, f := range old.Files {
		known[f.Path] = f
	}
	// 1. Look at everything before touching anything
	cur := map[string]string{}
	orig := map[string][]byte{}
	rec := record{Level: level}
	for _, f := range e.M.Files {
		have, data, err := e.content(f.Path)
		if err != nil {
			return nil, err
		}
		if have != f.Stock && !slices.Contains(f.Level, have) && !slices.Contains(known[f.Path].Ours, have) {
			return nil, fmt.Errorf("/%s is neither stock MOS %s nor from this package: something else changed it, so nothing is changed", f.Path, e.M.Release)
		}
		cur[f.Path] = have
		if have == f.Stock && have != "" {
			orig[f.Path] = data
		}
		if have != f.Stock || f.at(level) != f.Stock {
			ours := slices.Clone(known[f.Path].Ours)
			for _, s := range append(slices.Clone(f.Level), have) {
				if s != "" && s != f.Stock && !slices.Contains(ours, s) {
					ours = append(ours, s)
				}
			}
			rec.Files = append(rec.Files, entry{f.Path, f.Stock, f.Mode, ours})
		}
	}
	// 2. Keep the originals and check the new contents
	blobs := map[string][]byte{}
	for _, f := range e.M.Files {
		if data, ok := orig[f.Path]; ok && f.at(level) != f.Stock {
			if err := e.replace(stateDir+"/originals/"+f.Stock, data, 0o600); err != nil {
				return nil, fmt.Errorf("the original of /%s cannot be kept: %w", f.Path, err)
			}
		}
		want := f.at(level)
		if want == cur[f.Path] || want == "" {
			continue
		}
		var data []byte
		if want == f.Stock {
			data, err = os.ReadFile(e.path(stateDir + "/originals/" + want))
		} else {
			data, err = fs.ReadFile(e.Blobs, want)
		}
		if err != nil || sum(data) != want {
			return nil, fmt.Errorf("the new content of /%s is missing or damaged; install the package again", f.Path)
		}
		blobs[f.Path] = data
	}
	// 3. From here on a failure puts stock back. The record comes first: a run that is killed is
	// undone from it.
	if err := e.writeJSON(stateDir+"/record.json", rec); err != nil {
		return nil, err
	}
	if err := e.unpublish(); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			for _, f := range e.M.Files {
				os.Remove(e.path(f.Path) + part)
			}
			if _, uerr := e.Restore(); uerr != nil {
				err = fmt.Errorf("%w; and putting stock back failed: %v; a restart gives stock MOS", err, uerr)
			}
			changed = nil
		}
	}()
	for _, f := range e.M.Files {
		if data, ok := blobs[f.Path]; ok {
			if err := e.prepare(f.Path, data, f.Mode); err != nil {
				return nil, err
			}
		}
	}
	// New files first, so that nothing that is renamed later asks for a file that is not there yet;
	// files that go are removed last
	for _, added := range []bool{true, false} {
		for _, f := range e.M.Files {
			if _, ok := blobs[f.Path]; ok && (cur[f.Path] == "") == added {
				if err := e.rename(f.Path); err != nil {
					return nil, err
				}
				changed = append(changed, f.Path)
			}
		}
	}
	for _, f := range e.M.Files {
		if f.at(level) == "" && cur[f.Path] != "" {
			if err := os.Remove(e.path(f.Path)); err != nil {
				return nil, err
			}
			changed = append(changed, f.Path)
		}
	}
	if err := e.publish(level); err != nil {
		return nil, err
	}
	return changed, nil
}

// Restore puts the originals back, from the record alone. A file somebody else changed since is
// left as it is and named in the error.
func (e *Engine) Restore() (changed []string, err error) {
	if err := e.unpublish(); err != nil {
		return nil, err
	}
	rec, err := e.readRecord()
	if err != nil {
		return nil, err
	}
	var left []string
	for _, f := range rec.Files {
		os.Remove(e.path(f.Path) + part)
		have, _, err := e.content(f.Path)
		switch {
		case err != nil:
			left = append(left, err.Error())
		case have == f.Stock:
		case have != "" && !slices.Contains(f.Ours, have):
			left = append(left, "/"+f.Path+" was changed by something else and is left as it is")
		case f.Stock == "":
			if err := os.Remove(e.path(f.Path)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				left = append(left, err.Error())
			} else {
				changed = append(changed, f.Path)
			}
		default:
			data, err := os.ReadFile(e.path(stateDir + "/originals/" + f.Stock))
			if err == nil && sum(data) != f.Stock {
				err = errors.New("the kept original is damaged")
			}
			if err == nil {
				err = e.replace(f.Path, data, f.Mode)
			}
			if err != nil {
				left = append(left, "/"+f.Path+": "+err.Error())
			} else {
				changed = append(changed, f.Path)
			}
		}
	}
	if len(left) > 0 {
		return changed, errors.New(strings.Join(left, "; "))
	}
	if err := os.Remove(e.path(stateDir + "/record.json")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return changed, err
	}
	return changed, nil
}

// Applied is the level that is on the system now, 0 for stock.
func (e *Engine) Applied() int {
	r, err := e.readRecord()
	if err != nil {
		return 0
	}
	return r.Level
}

func (e *Engine) unpublish() error {
	err := os.Remove(e.path(needs.ListFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// publish writes the feature list, last and in one step. Every feature of a level is checked by the
// files of the whole level, so a changed file takes all of them off the list.
func (e *Engine) publish(level int) error {
	files := map[string]string{}
	for _, f := range e.M.Files {
		if want := f.at(level); want != f.Stock && want != "" {
			files[f.Path] = want
		}
	}
	var list needs.List
	for _, l := range e.M.Levels[:level] {
		for _, r := range l.Features {
			list.Features = append(list.Features, needs.Provided{Name: r.Feature, Revision: r.Revision, Source: "patched", Files: files})
		}
	}
	return e.writeJSON(needs.ListFile, list)
}
