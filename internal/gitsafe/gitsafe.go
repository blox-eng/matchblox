// Package gitsafe holds what makes a git read safe in a checkout an agent
// writes. It is pure: no commands, no files, no network.
package gitsafe

import "os"

// Args are git's global options for a read in a checkout an agent writes:
// no program its config names runs, neither a pager, a file monitor, a
// hook, an external diff nor a signature check.
var Args = []string{
	"--no-pager",
	"-c", "core.fsmonitor=false", "-c", "core.hooksPath=" + os.DevNull, "-c", "core.pager=cat",
	"-c", "diff.external=", "-c", "log.showSignature=false",
	"-c", "gpg.program=false", "-c", "gpg.openpgp.program=false",
	"-c", "gpg.ssh.program=false", "-c", "gpg.x509.program=false",
}
