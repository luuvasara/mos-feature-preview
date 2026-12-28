package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"mos-feature-preview/internal/engine"
)

// newc builds a "newc" cpio archive of regular files.
func newc(files map[string]file) []byte {
	var b bytes.Buffer
	pad := func() {
		for b.Len()%4 != 0 {
			b.WriteByte(0)
		}
	}
	entry := func(name string, f file) {
		fmt.Fprintf(&b, "070701%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X",
			0, 0o100000|f.mode, 0, 0, 1, 0, len(f.data), 0, 0, 0, 0, len(name)+1, 0)
		b.WriteString(name + "\x00")
		pad()
		b.Write(f.data)
		pad()
	}
	for name, f := range files {
		entry(name, f)
	}
	entry("TRAILER!!!", file{})
	return b.Bytes()
}

// The repositories hold the scripts without the exec bit; the released image has it. The set has to
// carry the release's mode, or switching on leaves MOS with scripts that do not run.
func TestModeIsTheReleases(t *testing.T) {
	script, web := []byte("#!/bin/bash\n"), []byte("<body></body>")
	const path = "usr/local/bin/mos-start"
	dir := t.TempDir()
	tsv, overlay := filepath.Join(dir, "differences.tsv"), filepath.Join(dir, "overlay.cpio")
	lines := fmt.Sprintf("state\told\tnew\tpath\nchanged\told\t%s\t%s\nchanged\tweb\t%s\tvar/www/index.html\n", sum(script), path, sum(web))
	for name, data := range map[string][]byte{
		tsv:     []byte(lines),
		overlay: newc(map[string]file{path: {script, 0o755}, "var/www/index.html": {web, 0o644}}),
	} {
		if err := os.WriteFile(name, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]*engine.File{path: {Path: path, Stock: "old", Mode: 0o644, Level: []string{sum(script)}}}
	if _, err := fromImage(tsv, overlay, files, 0); err != nil {
		t.Fatal(err)
	}
	if got := files[path].Mode; got != 0o755 {
		t.Fatalf("mode of /%s is %o, the release has 755", path, got)
	}
}
