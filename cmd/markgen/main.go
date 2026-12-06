// markgen writes the mark's files, every colour set in every size, from
// internal/mark: run it as go generate ./internal/mark.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/blox-eng/matchblox/internal/mark"
)

func main() {
	root := flag.String("root", ".", "the repository's root")
	flag.Parse()
	if err := mark.Write(*root); err != nil {
		fmt.Fprintln(os.Stderr, "markgen:", err)
		os.Exit(1)
	}
}
