package review

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// forwarderMark is the line that names a hook file as ours.
const forwarderMark = "# matchblox review forwarder"

// hookNames are the hooks of githooks(5) but push-to-checkout: git skips
// its own working-tree update when that hook exists, so a forwarder there
// would change a push into a checkout that has no such hook.
var hookNames = []string{
	"applypatch-msg", "pre-applypatch", "post-applypatch",
	"pre-commit", "pre-merge-commit", "prepare-commit-msg", "commit-msg", "post-commit",
	"pre-rebase", "post-checkout", "post-merge", "pre-push",
	"pre-receive", "update", "proc-receive", "post-receive", "post-update",
	"reference-transaction", "pre-auto-gc", "post-rewrite", "sendemail-validate",
	"fsmonitor-watchman", "p4-changelist", "p4-prepare-changelist", "p4-post-changelist", "p4-pre-submit",
	"post-index-change",
}

// WriteHooks makes dir the hooks folder a match's git runs: one forwarder
// per hook name, each running `exe prepush <name>` with git's args. A file
// that already says the same is left alone.
func WriteHooks(dir, exe string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	quoted := "'" + strings.ReplaceAll(exe, "'", `'\''`) + "'"
	var errs []error
	for _, name := range hookNames {
		body := []byte("#!/bin/sh\n" + forwarderMark + "\nexec " + quoted + " prepush " + name + " \"$@\"\n")
		p := filepath.Join(dir, name)
		if old, err := os.ReadFile(p); err == nil && bytes.Equal(old, body) {
			continue
		}
		errs = append(errs, writeExecutable(dir, p, body))
	}
	return errors.Join(errs...)
}

// IsForwarder says if the hook file at p is one WriteHooks wrote.
func IsForwarder(p string) bool {
	b, err := os.ReadFile(p) //nolint:gosec // a hook file git would run
	return err == nil && bytes.Contains(b, []byte("\n"+forwarderMark+"\n"))
}

// writeExecutable replaces p whole, so a git that runs it meanwhile runs
// the old file or the new one.
func writeExecutable(dir, p string, body []byte) error {
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(body)
	err = errors.Join(err, tmp.Chmod(0o700), tmp.Close())
	if err == nil {
		err = os.Rename(tmp.Name(), p)
	}
	if err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return nil
}

// HooksParams is params, git's GIT_CONFIG_PARAMETERS, with core.hooksPath
// set to dir last, so it wins. The pairs of GIT_CONFIG_COUNT would break
// git in an agent whose env drops every name with KEY in it.
func HooksParams(params, dir string) string {
	ours := sqQuote("core.hooksPath") + "=" + sqQuote(dir)
	if params = strings.TrimSpace(params); params == "" {
		return ours
	}
	return params + " " + ours
}

// WithoutForwarderParams is params less each core.hooksPath that names a
// folder of forwarders: the config git would read without the hold.
func WithoutForwarderParams(params string) string {
	var kept []string
	for _, raw := range splitParams(params) {
		key, value, _ := strings.Cut(sqDequote(raw), "=")
		if strings.EqualFold(key, "core.hooksPath") && IsForwarder(filepath.Join(value, "pre-push")) {
			continue
		}
		kept = append(kept, raw)
	}
	return strings.Join(kept, " ")
}

// sqQuote quotes s as git's sq_quote does.
func sqQuote(s string) string {
	r := strings.NewReplacer("'", `'\''`, "!", `'\!'`)
	return "'" + r.Replace(s) + "'"
}

// splitParams cuts GIT_CONFIG_PARAMETERS into its entries, as written:
// 'key=value' or 'key'='value', each made of quoted runs.
func splitParams(s string) []string {
	var out []string
	for i := 0; i < len(s); {
		if s[i] == ' ' || s[i] == '\t' || s[i] == '\n' {
			i++
			continue
		}
		start := i
		for i < len(s) && s[i] != ' ' && s[i] != '\t' && s[i] != '\n' {
			if s[i] == '\\' {
				i += 2
				continue
			}
			if s[i] == '\'' {
				end := strings.IndexByte(s[i+1:], '\'')
				if end < 0 {
					i = len(s)
					break
				}
				i += end + 2
				continue
			}
			i++
		}
		out = append(out, s[start:min(i, len(s))])
	}
	return out
}

// sqDequote reads one entry of splitParams: its quoted runs joined, a \
// outside quotes taking the next byte as is, and '=' between runs kept.
func sqDequote(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\'':
			end := strings.IndexByte(s[i+1:], '\'')
			if end < 0 {
				b.WriteString(s[i+1:])
				return b.String()
			}
			b.WriteString(s[i+1 : i+1+end])
			i += end + 1
		case c == '\\' && i+1 < len(s):
			b.WriteByte(s[i+1])
			i++
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}
