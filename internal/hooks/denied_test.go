package hooks

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func noEnv(string) string { return "" }

func TestBlockedInputStaysInTheHook(t *testing.T) {
	in := `{"hook_event_name":"PermissionDenied","session_id":"s","tool_name":"Write","tool_use_id":"t1",` +
		`"tool_input":{"file_path":"/srv/app/.ssh/id_ed25519","content":"KEY"},"reason":"r"}`
	ev, err := Parse(strings.NewReader(in), "PermissionDenied", noEnv)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"id_ed25519", "KEY", ".ssh"} {
		if strings.Contains(string(b), leak) {
			t.Errorf("the event that leaves the hook carries %q: %s", leak, b)
		}
	}
	if len(ev.InputHash) != 64 {
		t.Errorf("InputHash = %q, want 64 hex characters", ev.InputHash)
	}
}

func TestParsePermissionDenied(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "hooks", "permission-denied.json"))
	if err != nil {
		t.Fatal(err)
	}
	ev, err := Parse(bytes.NewReader(b), "PermissionDenied", noEnv)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Name != "PermissionDenied" || ev.Tool != "Write" || ev.ToolUseID != "toolu_609" || len(ev.InputHash) != 64 {
		t.Fatalf("event = %+v", ev)
	}

	hash := func(name, input string) string {
		t.Helper()
		in := `{"session_id":"s","tool_name":"Write","tool_use_id":"t","tool_input":` + input + `}`
		ev, err := Parse(strings.NewReader(in), name, noEnv)
		if err != nil {
			t.Fatal(err)
		}
		return ev.InputHash
	}
	a := hash("PermissionDenied", `{"file_path":"/w/a","content":"x"}`)
	if b := hash("PermissionDenied", `{"content":"x","file_path":"/w/a"}`); b != a {
		t.Error("the same input with its keys in another order gives another hash")
	}
	if b := hash("PermissionDenied", `{"file_path":"/w/a","content":"y"}`); b == a {
		t.Error("another content gives the same hash")
	}
	for _, name := range []string{"PreToolUse", "PostToolUse"} {
		if b := hash(name, `{"file_path":"/w/a","content":"x"}`); b != a {
			t.Errorf("%s of the same call gives another hash", name)
		}
	}
}

func TestParseBlockedBashIsScrubbed(t *testing.T) {
	in := `{"session_id":"s","tool_name":"Bash","tool_use_id":"t","tool_input":{"command":"GH_TOKEN=secret gh pr merge 5"}}`
	for _, name := range []string{"PermissionDenied"} {
		ev, err := Parse(strings.NewReader(in), name, noEnv)
		if err != nil {
			t.Fatal(err)
		}
		if ev.Command != "GH_TOKEN=… gh pr merge 5" || ev.Raw != "" {
			t.Errorf("%s: Command %q, Raw %q", name, ev.Command, ev.Raw)
		}
	}
}

// TestRetriedBashMatchesByItsCommand: an agent that retries a blocked shell
// command can reword its description; the retry must still be the call
// that asks (#609 review). Another command is another call.
func TestRetriedBashMatchesByItsCommand(t *testing.T) {
	hash := func(name, input string) string {
		t.Helper()
		in := `{"session_id":"s","tool_name":"Bash","tool_use_id":"t","tool_input":` + input + `}`
		ev, err := Parse(strings.NewReader(in), name, noEnv)
		if err != nil {
			t.Fatal(err)
		}
		return ev.InputHash
	}
	blocked := hash("PermissionDenied", `{"command":"rm -rf build","description":"Clean the build"}`)
	if retried := hash("PreToolUse", `{"command":"rm -rf build","description":"Remove the build folder","timeout":60000}`); retried != blocked {
		t.Error("the same command with another description gives another hash")
	}
	if other := hash("PreToolUse", `{"command":"rm -rf dist","description":"Clean the build"}`); other == blocked {
		t.Error("another command gives the same hash")
	}
}
