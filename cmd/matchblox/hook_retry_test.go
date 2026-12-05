package main

import (
	"bytes"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/hooks"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/retry"
)

func deniedInput(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("../../testdata/hooks/permission-denied.json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestHookPermissionDeniedPrintsRetry(t *testing.T) {
	t.Setenv("TMUX_PANE", "%5")
	for name, tc := range map[string]struct {
		answer func(c net.Conn, env proto.Envelope)
		want   string
	}{
		"retry": {func(c net.Conn, env proto.Envelope) {
			if env.Kind == proto.KindRetry {
				_ = proto.Encode(c, proto.KindRetry, "", proto.RetryReply{Retry: true})
			}
		}, `{"hookSpecificOutput":{"hookEventName":"PermissionDenied","retry":true}}` + "\n"},
		"no retry": {func(c net.Conn, env proto.Envelope) {
			_ = proto.Encode(c, proto.KindRetry, "", proto.RetryReply{})
		}, ""},
		"an older service": {func(c net.Conn, env proto.Envelope) {
			_ = proto.Encode(c, proto.KindError, "", proto.Error{Text: "the first message must be hello"})
		}, ""},
	} {
		sock := newsService(t, tc.answer)
		spool := filepath.Join(t.TempDir(), "spool.jsonl")
		var out bytes.Buffer
		if err := hook([]string{"PermissionDenied"}, bytes.NewReader(deniedInput(t)), &out, sock, spool, false); err != nil {
			t.Fatal(err)
		}
		if out.String() != tc.want {
			t.Errorf("%s: printed %q, want %q", name, out.String(), tc.want)
		}
	}
}

func TestHookPermissionDeniedWithNoServiceIsNotSpooled(t *testing.T) {
	t.Setenv("TMUX_PANE", "%5")
	sock := isolate(t) // no service listens
	spool := filepath.Join(t.TempDir(), "spool.jsonl")
	var out bytes.Buffer
	start := time.Now()
	if err := hook([]string{"PermissionDenied"}, bytes.NewReader(deniedInput(t)), &out, sock, spool, false); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 {
		t.Errorf("printed %q", out.String())
	}
	if d := time.Since(start); d > retryTimeout {
		t.Errorf("took %v, more than retryTimeout", d)
	}
	if b, err := os.ReadFile(spool); err == nil && len(b) > 0 {
		t.Errorf("a block was spooled: %s", b)
	}

	failed := strings.Replace(string(deniedInput(t)), `"PermissionDenied"`, `"PostToolUseFailure"`, 1)
	if err := hook([]string{"PostToolUseFailure"}, strings.NewReader(failed), &out, sock, spool, false); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(spool); !bytes.Contains(b, []byte(`"name":"PostToolUseFailure"`)) {
		t.Errorf("a PostToolUseFailure was not spooled: %s", b)
	}
}

func TestOtherHooksStayUnder50ms(t *testing.T) {
	t.Setenv("TMUX_PANE", "%5")
	sock := newsService(t, func(net.Conn, proto.Envelope) {})
	spool := filepath.Join(t.TempDir(), "spool.jsonl")
	for _, name := range []string{"PreToolUse", "PostToolUse", "Stop"} {
		in := strings.Replace(string(deniedInput(t)), `"PermissionDenied"`, `"`+name+`"`, 1)
		in = strings.Replace(in, `"Write"`, `"Edit"`, 1)
		start := time.Now()
		if err := hook([]string{name}, strings.NewReader(in), &bytes.Buffer{}, sock, spool, false); err != nil {
			t.Fatal(err)
		}
		if d := time.Since(start); d > 50*time.Millisecond {
			t.Errorf("%s: the hook took %v", name, d)
		}
	}
}

const wantAsk = `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"ask","permissionDecisionReason":"matchblox: auto mode blocked this step; you decide"}}` + "\n"

// preToolUse is the PreToolUse input of a call of tool with input, and
// the hash the hook gives it.
func preToolUse(t *testing.T, tool string, input map[string]string) ([]byte, string) {
	t.Helper()
	in, err := json.Marshal(map[string]any{"session_id": "s1", "hook_event_name": "PreToolUse", "tool_name": tool,
		"tool_use_id": "toolu_2", "tool_input": input})
	if err != nil {
		t.Fatal(err)
	}
	ev, err := hooks.Parse(bytes.NewReader(in), "PreToolUse", func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	return in, ev.InputHash
}

func runHook(t *testing.T, dir, pane string, in []byte) string {
	t.Helper()
	t.Setenv("TMUX_PANE", pane)
	var out bytes.Buffer
	if err := hook([]string{"PreToolUse"}, bytes.NewReader(in), &out, isolate(t), filepath.Join(dir, "spool.jsonl"), false); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestHookAsksTheRetriedCallOnce(t *testing.T) {
	t.Setenv("TMUX", "/tmp/tmux-test/default,4242,0")
	dir := t.TempDir()
	in, hash := preToolUse(t, "Write", map[string]string{"file_path": "/work/elsewhere/notes.txt", "content": "hello"})
	other, _ := preToolUse(t, "Write", map[string]string{"file_path": "/work/elsewhere/notes.txt", "content": "other"})
	if err := retry.Open(dir, "/tmp/tmux-test/default", "%5", "s1", hash, time.Now()); err != nil {
		t.Fatal(err)
	}
	if out := runHook(t, dir, "%5", other); out != "" {
		t.Fatalf("another call printed %q", out)
	}
	if out := runHook(t, dir, "%6", in); out != "" {
		t.Fatalf("the same call in another pane printed %q", out)
	}
	if out := runHook(t, dir, "%5", in); out != wantAsk {
		t.Fatalf("the retried call printed %q, want %q", out, wantAsk)
	}
	if out := runHook(t, dir, "%5", in); out != "" {
		t.Fatalf("the call asked twice: %q", out)
	}
}

func TestGuardDenyBeatsTheAsk(t *testing.T) {
	dir := guardDir(t)
	_, hash := preToolUse(t, "Bash", map[string]string{"command": "gh pr merge 1"})
	if err := retry.Open(dir, "/tmp/tmux-test/default", "%1", "s1", hash, time.Now()); err != nil {
		t.Fatal(err)
	}
	out, _ := bashHook(t, dir, "gh pr merge 1")
	if !denied(t, out) || strings.Contains(out, `"ask"`) {
		t.Fatalf("printed %q, want the guard's deny and no ask", out)
	}
}
