package main

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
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
	for _, name := range []string{"PostToolUse", "Stop"} {
		in := strings.Replace(string(deniedInput(t)), `"PermissionDenied"`, `"`+name+`"`, 1)
		start := time.Now()
		if err := hook([]string{name}, strings.NewReader(in), &bytes.Buffer{}, sock, spool, false); err != nil {
			t.Fatal(err)
		}
		if d := time.Since(start); d > 50*time.Millisecond {
			t.Errorf("%s: the hook took %v", name, d)
		}
	}
}
