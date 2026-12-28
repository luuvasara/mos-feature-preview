// The smallest plugin that needs something MOS may not have: it says why it does nothing.
package main

import (
	"fmt"
	"os"

	"mos-feature-preview/needs"
)

var array = needs.Need{What: "array import", Features: []needs.Ref{{Feature: "array-import", Revision: 1}}}

func run(root string) string {
	if met, why := needs.Check(root, array); !met {
		return why // nothing is changed, and the exit code stays 0: MOS starts as before
	}
	return "ready"
}

func main() {
	root := "/"
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	fmt.Println(run(root))
}
