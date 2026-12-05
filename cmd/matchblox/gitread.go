package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/blox-eng/matchblox/internal/gitread"
)

// gitreadWait bounds one read: the desk on another machine waits for it.
const gitreadWait = 20 * time.Second

// gitreadMain is `matchblox gitread -C <dir> -- <git args>`: the desk on
// another machine reads a checkout of this one with it, in-process, so no
// program of the checkout's config runs. It prints the answer; an error is
// a sentence that never quotes what was read.
func gitreadMain(args []string, stdout, stderr io.Writer) int {
	if len(args) < 4 || args[0] != "-C" || args[2] != "--" {
		_, _ = fmt.Fprintln(stderr, "usage: matchblox gitread -C <dir> -- <git command>")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitreadWait)
	defer cancel()
	out, err := gitread.Run(ctx, args[1], args[3:]...)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "matchblox gitread: git %s did not succeed\n", args[3])
		return 1
	}
	if _, err := stdout.Write(out); err != nil {
		return 1
	}
	return 0
}
