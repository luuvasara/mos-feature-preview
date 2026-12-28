package needs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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

func system(t *testing.T, version, channel string) string {
	root := t.TempDir()
	put(t, root, "etc/mos-release.json", `{"mos":{"version":"`+version+`","channel":"`+channel+`"}}`)
	return root
}

func provide(t *testing.T, root string, rev int) {
	put(t, root, "usr/a", "patched")
	sum := sha256.Sum256([]byte("patched"))
	b, _ := json.Marshal(List{[]Provided{{Name: "array-import", Revision: rev, Source: "patched", Files: map[string]string{"usr/a": hex.EncodeToString(sum[:])}}}})
	put(t, root, ListFile, string(b))
}

var need = Need{What: "array import", MinMOS: "0.7.0-stable", Features: []Ref{{"array-import", 2}}}

func TestCheck(t *testing.T) {
	cases := []struct {
		name          string
		version       string
		rev           int // 0: no list, stock MOS
		after         func(string)
		met           bool
		inTheSentence string
	}{
		{"stock, older release", "0.6.4", 0, nil, false, "switch it on"},
		{"stock, the release that has it", "0.7.0", 0, nil, true, ""},
		{"stock, newer release", "0.10.0", 0, nil, true, ""},
		{"feature at the needed revision", "0.6.4", 2, nil, true, ""},
		{"feature of a higher revision", "0.6.4", 3, nil, true, ""},
		{"feature of a lower revision (control)", "0.6.4", 1, nil, false, `"array-import" 2`},
		{"list damaged", "0.6.4", 2, func(r string) { put(t, r, ListFile, "{") }, false, "cannot be read"},
		{"list removed, plugin stays", "0.6.4", 2, func(r string) { os.Remove(filepath.Join(r, ListFile)) }, false, "switch it on"},
		{"file changed under the list", "0.6.4", 2, func(r string) { put(t, r, "usr/a", "stock") }, false, "switch it on"},
		{"file gone under the list", "0.6.4", 2, func(r string) { os.Remove(filepath.Join(r, "usr/a")) }, false, "switch it on"},
		{"no release file", "0.6.4", 0, func(r string) { os.Remove(filepath.Join(r, "etc/mos-release.json")) }, false, "unknown version"},
	}
	for _, c := range cases {
		root := system(t, c.version, "stable")
		if c.rev > 0 {
			provide(t, root, c.rev)
		}
		if c.after != nil {
			c.after(root)
		}
		met, why := Check(root, need)
		if met != c.met || !strings.Contains(why, c.inTheSentence) || met != (why == "") {
			t.Errorf("%s: met=%v why=%q", c.name, met, why)
		}
	}
}

func TestAtLeast(t *testing.T) {
	for _, c := range []struct {
		have, min string
		want      bool
	}{
		{"0.10.0-alpha", "0.6.4-stable", true}, // newer number beats channel
		{"0.6.4-stable", "0.10.0-alpha", false},
		{"0.7.0-beta", "0.7.0-stable", false},
		{"0.7.0-stable", "0.7.0-beta", true},
		{"0.7.0", "0.7.0-stable", true},
		{"0.7.0-nightly", "0.1.0", false},
		{"", "0.1.0", false},
		{"1.0.0", "x", false},
	} {
		if got := AtLeast(c.have, c.min); got != c.want {
			t.Errorf("AtLeast(%q, %q) = %v", c.have, c.min, got)
		}
	}
}
