package review

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/blox-eng/matchblox/internal/gitscan"
)

// AskRemote asks the remote called name at url, once, for its HEAD and
// branches: what the remote has, never what the clone's refs say.
func AskRemote(ctx context.Context, run gitscan.Runner, dir, name, url string) (RemoteView, error) {
	v := RemoteView{Name: name, URL: url, Heads: map[string]string{}}
	if v.Name == "" {
		v.Name = "the remote"
	}
	if url == "" {
		return v, errors.New("no remote url")
	}
	out, err := run(ctx, dir, "ls-remote", "--symref", "--", url, "HEAD", "refs/heads/*")
	if err != nil {
		return v, err
	}
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		left, ref, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		if target, isSym := strings.CutPrefix(left, "ref: "); isSym {
			if ref == "HEAD" {
				v.DefaultBranch, _ = strings.CutPrefix(target, "refs/heads/")
			}
			continue
		}
		if !isHex(left) {
			return v, fmt.Errorf("ls-remote answered %q", line)
		}
		if branch, ok := strings.CutPrefix(ref, "refs/heads/"); ok {
			v.Heads[branch] = left
		}
	}
	return v, nil
}

// RemoteUnseen is why a push waits when what v has cannot be read.
func RemoteUnseen(v RemoteView) string {
	return "push waits: the review cannot see what " + v.Name + " has: fetch it"
}

// isHex: s names an object in hex.
func isHex(s string) bool {
	return s != "" && len(s) <= 64 && strings.Trim(s, "0123456789abcdef") == ""
}

// IsSHA: s is a full commit name, sha-1 or sha-256.
func IsSHA(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}
