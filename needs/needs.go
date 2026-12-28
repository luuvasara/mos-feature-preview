// Package needs tells a plugin whether this MOS can do what the plugin needs. MOS has no field for
// that, so a plugin copies this package (standard library only) and checks at each run.
//
// A need is met by a released MOS from a minimum version on, or by a feature that Feature Preview
// has put on this system. Stock MOS has no feature list; then only the version counts.
package needs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ListFile is written by Feature Preview at each start, below the root of the file system.
const ListFile = "run/mos-features.json"

// Ref names a feature and the lowest revision of it that is enough.
type Ref struct {
	Feature  string `json:"feature"`
	Revision int    `json:"revision"`
}

// Need is one thing a plugin cannot work without. Any of MinMOS or Features is enough.
type Need struct {
	What     string `json:"what"`               // in words, ex. "read-only pools"
	MinMOS   string `json:"min_mos,omitempty"`  // first MOS release that has it, only once verified; ex. "0.7.0-stable"
	Features []Ref  `json:"features,omitempty"` // ex. {"array-import", 1}
}

// Provided is one feature that is on this system now.
type Provided struct {
	Name     string            `json:"name"`
	Revision int               `json:"revision"`
	Source   string            `json:"source"` // "patched"
	Files    map[string]string `json:"files"`  // path below the root: SHA-256
}

// List is the content of ListFile.
type List struct {
	Features []Provided `json:"features"`
}

// version parses "0.6.4-stable": up to three numbers, then alpha < beta < stable.
func version(s string) ([4]int, bool) {
	var v [4]int
	num, channel, _ := strings.Cut(strings.TrimSpace(s), "-")
	switch {
	case channel == "" || channel == "stable":
		v[3] = 3
	case strings.HasPrefix(channel, "beta"):
		v[3] = 2
	case strings.HasPrefix(channel, "alpha"):
		v[3] = 1
	default:
		return v, false
	}
	parts := strings.Split(num, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

// AtLeast says whether version have is min or newer. An unreadable version is never enough.
func AtLeast(have, min string) bool {
	h, ok1 := version(have)
	m, ok2 := version(min)
	if !ok1 || !ok2 {
		return false
	}
	for i := range h {
		if h[i] != m[i] {
			return h[i] > m[i]
		}
	}
	return true
}

// MOS reads the version of the running system, ex. "0.6.4-stable".
func MOS(root string) (string, error) {
	b, err := os.ReadFile(filepath.Join(root, "etc/mos-release.json"))
	if err != nil {
		return "", err
	}
	var r struct {
		MOS struct{ Version, Channel string } `json:"mos"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return "", err
	}
	if r.MOS.Version == "" {
		return "", errors.New("etc/mos-release.json names no version")
	}
	if r.MOS.Channel != "" && !strings.Contains(r.MOS.Version, "-") {
		return r.MOS.Version + "-" + r.MOS.Channel, nil
	}
	return r.MOS.Version, nil
}

func unchanged(root string, p Provided) bool {
	for path, want := range p.Files {
		b, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			return false
		}
		if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != want {
			return false
		}
	}
	return len(p.Files) > 0
}

// Check says whether the need is met. If not, the sentence says why and what to do; a plugin shows
// it on its page, changes nothing and still starts.
func Check(root string, n Need) (bool, string) {
	mos, err := MOS(root)
	if err != nil {
		mos = "of unknown version"
	}
	if n.MinMOS != "" && AtLeast(mos, n.MinMOS) {
		return true, ""
	}
	damaged := ""
	var list List
	b, err := os.ReadFile(filepath.Join(root, ListFile))
	if err == nil {
		err = json.Unmarshal(b, &list)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		damaged = " The list of added features (/" + ListFile + ") cannot be read; a restart writes it again."
	} else {
		for _, want := range n.Features {
			for _, have := range list.Features {
				if have.Name == want.Feature && want.Revision > 0 && have.Revision >= want.Revision && unchanged(root, have) {
					return true, ""
				}
			}
		}
	}
	s := "Needs " + n.What + ". MOS " + mos + " does not have it."
	wait := "wait for a MOS release with it"
	if n.MinMOS != "" {
		wait = "update to MOS " + n.MinMOS + " or newer"
	}
	if len(n.Features) == 0 {
		return false, s + " To use this, " + wait + "." + damaged
	}
	names := make([]string, len(n.Features))
	for i, r := range n.Features {
		names[i] = "\"" + r.Feature + "\" " + strconv.Itoa(r.Revision)
	}
	return false, s + " Install Feature Preview and switch it on (it then has " + strings.Join(names, " or ") + "), or " + wait + "." + damaged
}
