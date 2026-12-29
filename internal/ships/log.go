package ships

import (
	"context"
	"fmt"
	"os/exec"
	"time"
)

// LogTail is the most of a job's log that is read: its end.
const LogTail = 2 << 20

// JobLog is the end of the log of a GitHub Actions job of repo. The log has
// no size limit of its own, so no more than LogTail is ever held.
func JobLog(ctx context.Context, repo string, job int64) ([]byte, error) {
	if _, err := exec.LookPath("gh"); err != nil {
		return nil, errNoGH
	}
	c := exec.CommandContext(ctx, "gh", "api", fmt.Sprintf("repos/%s/actions/jobs/%d/logs", repo, job)) //nolint:gosec // the repository and the job are GitHub's own
	var end tail
	c.Stdout, c.WaitDelay = &end, time.Second
	if err := c.Run(); err != nil {
		return nil, err
	}
	return end.bytes(), nil
}

// tail keeps the last LogTail bytes written to it.
type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > 2*LogTail { // moved now and then, not with each write
		t.b = append(t.b[:0], t.bytes()...)
	}
	return len(p), nil
}

func (t *tail) bytes() []byte { return t.b[max(len(t.b)-LogTail, 0):] }
