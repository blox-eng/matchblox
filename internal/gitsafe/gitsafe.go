// Package gitsafe holds what makes a git read safe in a checkout an agent
// writes. It is pure: no commands, no files, no network.
package gitsafe

import "os"

// Args are git's global options for a read in a checkout an agent writes:
// no program its config names runs, neither a pager, a file monitor, a
// hook, an external diff nor a signature check, and no replace ref stands
// in for the commit asked about.
var Args = []string{
	"--no-pager", "--no-replace-objects",
	"-c", "core.fsmonitor=false", "-c", "core.hooksPath=" + os.DevNull, "-c", "core.pager=cat",
	"-c", "diff.external=", "-c", "log.showSignature=false",
	"-c", "gpg.program=false", "-c", "gpg.openpgp.program=false",
	"-c", "gpg.ssh.program=false", "-c", "gpg.x509.program=false",
}

// Env is what a git read in a checkout an agent writes adds to its
// environment: no replace ref, and no grafts file, which gives a commit
// other parents than its own.
var Env = []string{"GIT_NO_REPLACE_OBJECTS=1", "GIT_GRAFT_FILE=" + os.DevNull}
