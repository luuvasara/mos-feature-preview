// Package engine puts a set of files onto a stock MOS system and takes it away again.
//
// Rules: nothing is written unless every file of the set is stock or one of the set's own; all files
// of a level or none; each file is replaced in one step (temporary file, rename); originals are kept
// in RAM with their checksums; a file somebody else changed is never touched. MOS runs from RAM, so
// a restart without the plugin is stock again.
package engine

import "mos-feature-preview/needs"

// Manifest is set/manifest.json, written by the build step. The blobs beside it are named by SHA-256.
type Manifest struct {
	Release string   `json:"release"` // ex. "0.6.4-stable": the only release the set is made for
	Levels  []Level  `json:"levels"`  // stacked: each contains the one before
	Files   []File   `json:"files"`
	Driver  *Driver  `json:"driver,omitempty"`
	Changes []Change `json:"changes"`
}

// Change is one patch of the set.
type Change struct {
	ID    string `json:"id"`
	Level int    `json:"level"`
	Saves string `json:"saves,omitempty"` // what it stores that plain MOS cannot read or ignores
	What  string `json:"what"`
}

// Level is one choice on the page. Level 0 is stock and not listed.
type Level struct {
	Name     string      `json:"name"`
	Adds     []string    `json:"adds"`
	Back     []string    `json:"going_back"` // what going back to stock means, in sentences
	Features []needs.Ref `json:"features"`
}

// File is one path the set changes.
type File struct {
	Path  string   `json:"path"`  // below the root, ex. "usr/local/bin/mos-start"
	Stock string   `json:"stock"` // SHA-256 in the release; "" when the release does not have the file
	Mode  uint32   `json:"mode"`
	Level []string `json:"level"` // SHA-256 at level 1, 2, ...; same as Stock when a level leaves the file alone
}

// Driver is a kernel module package. MOS installs it from the stick early at the next start, before
// any array is started; a running module is never touched.
type Driver struct {
	Kernel  string `json:"kernel"`
	File    string `json:"file"`
	Version string `json:"version"` // as dpkg reports it once installed
	SHA256  string `json:"sha256"`
	Level   int    `json:"level"` // first level that has it
}

func (f File) at(level int) string {
	if level <= 0 || level > len(f.Level) {
		return f.Stock
	}
	return f.Level[level-1]
}
