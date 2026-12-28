// Gen writes set/manifest.json and set/blobs: what each level changes on one released MOS.
//
//	gen -levels sets.json -stock TREE -level TREE1 -level TREE2 [-image DIR -overlay CPIO] [-driver DEB] -out set
//
// A TREE holds mos-api and mos-rootfs. TREE1 has the patches of level 1, TREE2 of levels 1 and 2 and
// so on. -image is the output folder of the image build (mos/image/build.sh) for the last level: its
// web pages go into that level, and its differences.tsv has to agree with TREE about the rest.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"mos-feature-preview/internal/engine"
)

type file struct {
	data []byte
	mode uint32
}

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// tree maps the paths of a running MOS to the files of the two repositories, as the image build does.
func tree(dir string) (map[string]file, error) {
	out := map[string]file{}
	add := func(from, to string) error {
		return filepath.WalkDir(filepath.Join(dir, from), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, err := filepath.Rel(filepath.Join(dir, from), p)
			if err != nil {
				return err
			}
			name := filepath.ToSlash(filepath.Join(to, rel))
			if d.Type()&fs.ModeSymlink != 0 {
				target, err := os.Readlink(p)
				out[name] = file{[]byte("link:" + target), 0}
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			b, err := os.ReadFile(p)
			mode := uint32(0o644)
			if info.Mode()&0o111 != 0 {
				mode = 0o755
			}
			out[name] = file{b, mode}
			return err
		})
	}
	return out, errors.Join(
		add("mos-rootfs/rootfs_files", ""),
		add("mos-api/src", "usr/local/lib/mos-api/src"),
		add("mos-api/package.json", "usr/local/lib/mos-api/package.json"),
	)
}

// cpio reads an archive in the "newc" format and returns its regular files.
func cpio(r io.Reader) (map[string]file, error) {
	out := map[string]file{}
	pad := func(n int) int { return (4 - n%4) % 4 }
	for {
		head := make([]byte, 110)
		if _, err := io.ReadFull(r, head); err != nil {
			return nil, fmt.Errorf("cpio header: %w", err)
		}
		if string(head[:6]) != "070701" {
			return nil, errors.New("not a newc cpio archive")
		}
		num := func(i int) (int, error) {
			n, err := strconv.ParseUint(string(head[6+i*8:14+i*8]), 16, 32)
			return int(n), err
		}
		mode, e1 := num(1)
		size, e2 := num(6)
		nameLen, e3 := num(11)
		if err := errors.Join(e1, e2, e3); err != nil {
			return nil, err
		}
		name := make([]byte, nameLen+pad(110+nameLen))
		if _, err := io.ReadFull(r, name); err != nil {
			return nil, err
		}
		data := make([]byte, size+pad(size))
		if _, err := io.ReadFull(r, data); err != nil {
			return nil, err
		}
		n := strings.TrimPrefix(strings.TrimRight(string(name[:nameLen]), "\x00"), "./")
		if n == "TRAILER!!!" {
			return out, nil
		}
		if mode&0o170000 == 0o100000 {
			out[n] = file{data[:size], uint32(mode & 0o777)}
		}
	}
}

type dirs []string

func (d *dirs) String() string     { return strings.Join(*d, ",") }
func (d *dirs) Set(s string) error { *d = append(*d, s); return nil }

func run() error {
	var levelDirs dirs
	setsFile := flag.String("levels", "", "sets.json")
	changesFile := flag.String("changes", "", "changes.tsv, with build.txt beside it")
	stockDir := flag.String("stock", "", "tree of the released commits")
	flag.Var(&levelDirs, "level", "tree with the patches up to this level, once per level")
	image := flag.String("image", "", "differences.tsv of the image build of the last level")
	overlay := flag.String("overlay", "", "overlay.cpio of that build, unpacked from xz")
	driver := flag.String("driver", "", "driver package of the last level")
	kernel := flag.String("kernel", "", "kernel the driver is built for")
	driverVersion := flag.String("driver-version", "", "Version field of the driver package")
	out := flag.String("out", "set", "output folder, must not exist")
	flag.Parse()

	var m engine.Manifest
	b, err := os.ReadFile(*setsFile)
	if err == nil {
		err = json.Unmarshal(b, &m)
	}
	if err != nil {
		return err
	}
	if len(levelDirs) != len(m.Levels) {
		return fmt.Errorf("%d levels in %s, %d -level trees", len(m.Levels), *setsFile, len(levelDirs))
	}
	m.Changes, err = changes(*changesFile, len(m.Levels))
	if err != nil {
		return err
	}
	stock, err := tree(*stockDir)
	if err != nil {
		return err
	}
	files := map[string]*engine.File{}
	blobs := map[string][]byte{}
	set := func(path string, level int, stockSum, newSum string, mode uint32) {
		f := files[path]
		if f == nil {
			f = &engine.File{Path: path, Stock: stockSum, Mode: mode, Level: make([]string, len(m.Levels))}
			for i := range f.Level {
				f.Level[i] = stockSum
			}
			files[path] = f
		}
		f.Level[level] = newSum
	}
	for i, d := range levelDirs {
		t, err := tree(d)
		if err != nil {
			return err
		}
		for path := range stock {
			if _, ok := t[path]; !ok {
				return fmt.Errorf("level %d removes /%s, which this tool cannot do", i+1, path)
			}
		}
		for path, f := range t {
			old, ok := stock[path]
			if ok && bytes.Equal(old.data, f.data) && old.mode == f.mode {
				continue
			}
			if f.mode == 0 {
				return fmt.Errorf("level %d changes the link /%s, which this tool cannot do", i+1, path)
			}
			oldSum := ""
			if ok {
				oldSum = sum(old.data)
			}
			blobs[sum(f.data)] = f.data
			set(path, i, oldSum, sum(f.data), f.mode)
		}
	}
	if *image == "" {
		return errors.New("-image is needed: the modes of the files come from the image build")
	}
	web, err := fromImage(*image, *overlay, files, len(m.Levels)-1)
	if err != nil {
		return err
	}
	for _, w := range web {
		blobs[sum(w.data)] = w.data
		set(w.path, len(m.Levels)-1, w.stock, sum(w.data), w.mode)
	}
	for _, f := range files {
		m.Files = append(m.Files, *f)
	}
	sort.Slice(m.Files, func(i, j int) bool { return m.Files[i].Path < m.Files[j].Path })
	if *driver != "" {
		if *driverVersion == "" {
			return errors.New("-driver needs -driver-version")
		}
		b, err := os.ReadFile(*driver)
		if err != nil {
			return err
		}
		blobs[sum(b)] = b
		m.Driver = &engine.Driver{Kernel: *kernel, File: filepath.Base(*driver), Version: *driverVersion, SHA256: sum(b), Level: len(m.Levels)}
	}
	if err := os.Mkdir(*out, 0o755); err != nil {
		return err
	}
	if err := os.Mkdir(filepath.Join(*out, "blobs"), 0o755); err != nil {
		return err
	}
	for name, data := range blobs {
		if err := os.WriteFile(filepath.Join(*out, "blobs", name), data, 0o644); err != nil {
			return err
		}
	}
	b, err = json.MarshalIndent(m, "", " ")
	if err != nil {
		return err
	}
	for i := range m.Levels {
		n := 0
		for _, f := range m.Files {
			if f.Level[i] != f.Stock {
				n++
			}
		}
		fmt.Printf("level %d: %d files\n", i+1, n)
	}
	return os.WriteFile(filepath.Join(*out, "manifest.json"), b, 0o644)
}

type webFile struct {
	path, stock string
	data        []byte
	mode        uint32
}

const releaseFile = "etc/mos-release.json"

// fromImage returns the web files and mos-release.json of the image build and sets the mode of the other changed files
// from it. It fails when its list of them is not what the trees give: two ways must not drift apart unnoticed.
func fromImage(tsv, overlay string, files map[string]*engine.File, last int) ([]webFile, error) {
	b, err := os.ReadFile(tsv)
	if err != nil {
		return nil, err
	}
	o, err := os.Open(overlay)
	if err != nil {
		return nil, err
	}
	defer o.Close()
	content, err := cpio(o)
	if err != nil {
		return nil, err
	}
	var web []webFile
	listed := map[string]bool{}
	for i, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		col := strings.Split(line, "\t")
		if i == 0 || len(col) != 4 {
			if i > 0 {
				return nil, fmt.Errorf("differences.tsv line %d has %d columns", i+1, len(col))
			}
			continue
		}
		stock, newSum, path := col[1], col[2], col[3]
		if stock == "-" {
			stock = ""
		}
		if path == "etc/preview-release" {
			continue // names the image, not part of MOS
		}
		// mos-release.json of the image carries mos.name: MOS then knows it does not run the plain
		// release (no automatic update over it, and its pages say so). It is taken as the web files are.
		if !strings.HasPrefix(path, "var/www/") && path != releaseFile {
			listed[path] = true
			f := files[path]
			if f == nil || f.Level[last] != newSum || f.Stock != stock {
				return nil, fmt.Errorf("the image build and the trees disagree about /%s: was the image built from the same patches and release?", path)
			}
			// The mode comes from the image, which keeps the release's: the repositories hold the
			// scripts without the exec bit
			built, ok := content[path]
			if !ok || sum(built.data) != newSum {
				return nil, fmt.Errorf("overlay.cpio does not hold /%s as listed", path)
			}
			f.Mode = built.mode
			continue
		}
		if strings.HasPrefix(path, "var/www/mos-plugins/") {
			continue // pages of plugins stay their own
		}
		f, ok := content[path]
		if !ok || sum(f.data) != newSum {
			return nil, fmt.Errorf("overlay.cpio does not hold /%s as listed", path)
		}
		if path == "var/www/index.html" {
			if !bytes.Contains(f.data, []byte("</body>")) {
				return nil, errors.New("index.html has no </body> to put the mark before")
			}
			f.data = bytes.Replace(f.data, []byte("</body>"), []byte(banner+"</body>"), 1)
		}
		if path == releaseFile && !bytes.Contains(f.data, []byte(`"name"`)) {
			return nil, errors.New("mos-release.json of the image has no name")
		}
		web = append(web, webFile{path, stock, f.data, f.mode})
	}
	for path := range files {
		// also a file that only a lower level changes: the image would not say its mode
		if !listed[path] {
			return nil, fmt.Errorf("/%s differs in the trees but not in the image build: was it built from the same patches?", path)
		}
	}
	if len(web) == 0 {
		return nil, errors.New("the image build lists no web file")
	}
	return web, nil
}

// banner is on every page of the patched web interface; it takes no clicks away from what is below.
const banner = `<div style="position:fixed;left:50%;transform:translateX(-50%);bottom:0;z-index:99999;padding:1px 8px;` +
	`background:#b45309;color:#fff;font:12px sans-serif;pointer-events:none;white-space:nowrap">MOS with proposed changes (Feature Preview)</div>`

// changes reads changes.tsv and puts each change into the first level whose line of build.txt, or
// an earlier line, names its group.
func changes(path string, levels int) ([]engine.Change, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	plan, err := os.ReadFile(filepath.Join(filepath.Dir(path), "build.txt"))
	if err != nil {
		return nil, err
	}
	level := map[string]int{}
	lines := strings.Split(strings.TrimSpace(string(plan)), "\n")
	if len(lines) != levels {
		return nil, fmt.Errorf("build.txt has %d levels, sets.json %d", len(lines), levels)
	}
	for i, line := range lines {
		for _, g := range strings.Fields(line) {
			level[g] = i + 1
		}
	}
	var out []engine.Change
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		col := strings.Split(line, "\t")
		if len(col) != 4 || level[col[0]] == 0 {
			return nil, fmt.Errorf("changes.tsv: bad line %q", line)
		}
		c := engine.Change{ID: col[1], Level: level[col[0]], Saves: col[2], What: col[3]}
		if c.Saves == "-" {
			c.Saves = ""
		}
		out = append(out, c)
	}
	return out, nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
}
