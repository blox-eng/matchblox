package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/segments"
)

// chatSeat saves a seat named flint whose one segment is the recorded
// Claude text case, and gives the state folder and the fixture's golden
// entries.
func chatSeat(t *testing.T) (string, []proto.ChatEntry) {
	t.Helper()
	fixtures, err := filepath.Glob("../../internal/chat/testdata/transcripts/claude/*/text.jsonl")
	if err != nil || len(fixtures) == 0 {
		t.Fatalf("no Claude text fixture: %v", err)
	}
	path, err := filepath.Abs(fixtures[0])
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(strings.TrimSuffix(path, ".jsonl") + ".golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden []proto.ChatEntry
	if err := json.Unmarshal(b, &golden); err != nil || len(golden) == 0 {
		t.Fatalf("golden: %d entries, %v", len(golden), err)
	}
	dir := t.TempDir()
	g, err := segments.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	g.Observe(segments.Obs{Pane: "%3", Agent: "claude", Name: "flint", Transcript: path, PID: 42}, time.Now())
	if err := g.Save(); err != nil {
		t.Fatal(err)
	}
	return dir, golden
}

// TestChatPrintsEntries: `matchblox chat <name>` reads the seat from the
// state folder, with no service, and prints one line an entry, as the
// apps get them; --json prints the entries.
func TestChatPrintsEntries(t *testing.T) {
	dir, golden := chatSeat(t)
	var buf bytes.Buffer
	if err := cliChat([]string{"flint"}, dir, &buf, false); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	if len(lines) != len(golden) {
		t.Fatalf("%d lines, want %d:\n%s", len(lines), len(golden), buf.String())
	}
	for i, e := range golden {
		if f := strings.Fields(lines[i]); len(f) == 0 || f[0] != e.Kind || !strings.HasSuffix(lines[i], "  "+e.Text) {
			t.Errorf("line %d is %q, want %s  %s", i, lines[i], e.Kind, e.Text)
		}
	}
	buf.Reset()
	if err := cliChat([]string{"flint"}, dir, &buf, true); err != nil {
		t.Fatal(err)
	}
	var got []proto.ChatEntry
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("--json: %v\n%s", err, buf.String())
	}
	if len(got) != len(golden) {
		t.Fatalf("--json: %d entries, want %d", len(got), len(golden))
	}
	for i, e := range golden {
		if got[i].ID != e.ID || got[i].Kind != e.Kind || got[i].Text != e.Text || got[i].At == "" {
			t.Errorf("--json entry %d: %+v, want %+v", i, got[i], e)
		}
	}
}

// TestChatPrintsAManyLineTextOnOneLine: a line is an entry, so a text's
// line breaks print as \n, and a control character the agent wrote never
// reaches the terminal.
func TestChatPrintsAManyLineTextOnOneLine(t *testing.T) {
	var buf bytes.Buffer
	if err := writeChat(&buf, "flint", []proto.ChatEntry{{Kind: "result", Text: "a\nb\x1b]0;x\a"}}, false); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != "result     a\\nb\uFFFD]0;x\uFFFD\n" {
		t.Fatalf("got %q", got)
	}
}

// TestChatOfNoTranscriptSaysSo: a seat whose agent wrote nothing yet is a
// line that says so, not an empty answer.
func TestChatOfNoTranscriptSaysSo(t *testing.T) {
	var buf bytes.Buffer
	if err := writeChat(&buf, "flint", nil, false); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != "flint has no chat yet: its agent wrote no transcript\n" {
		t.Fatalf("got %q", got)
	}
	buf.Reset()
	if err := writeChat(&buf, "flint", nil, true); err != nil || strings.TrimSpace(buf.String()) != "[]" {
		t.Fatalf("--json: %q %v", buf.String(), err)
	}
}

// TestChatOnAnUnknownSessionSaysHowToFindOne: the words of
// `matchblox agents explain` for a name no session has.
func TestChatOnAnUnknownSessionSaysHowToFindOne(t *testing.T) {
	dir, _ := chatSeat(t)
	err := cliChat([]string{"x"}, dir, &bytes.Buffer{}, false)
	if err == nil || err.Error() != "no session x: matchblox sessions lists them" {
		t.Fatalf("got %v", err)
	}
	if err := cliChat(nil, dir, &bytes.Buffer{}, false); err == nil || !strings.Contains(err.Error(), "matchblox chat <name>") {
		t.Fatalf("no name: %v", err)
	}
}

func TestChatIsACommand(t *testing.T) {
	if cmd, _, _, err := parseCommand([]string{"chat", "flint", "--json"}); err != nil || cmd != "chat" {
		t.Fatalf("parseCommand(chat) = %q, %v", cmd, err)
	}
}

// TestChatNamesTheSenderOfAMessage: a message is no line of the person's.
func TestChatNamesTheSenderOfAMessage(t *testing.T) {
	line := "[from api %36] does your change touch this table?"
	dir := t.TempDir()
	path := filepath.Join(dir, "transcript.jsonl")
	rows := `{"type":"user","uuid":"u1","timestamp":"2026-12-23T10:00:00.300Z","message":{"role":"user","content":"` + line + `"}}` + "\n" +
		`{"type":"user","uuid":"u2","timestamp":"2026-12-23T11:00:00.000Z","message":{"role":"user","content":"` + line + `"}}` + "\n"
	hash := sha256.Sum256([]byte(line))
	sent := `{"at":"2026-12-23T10:00:00Z","from":"api","from_pane":"%36","to":"flint","to_pane":"%3","result":"sent","line_sha256":"` + hex.EncodeToString(hash[:]) + `","to_pid":42}` + "\n"
	for name, text := range map[string]string{path: rows, filepath.Join(dir, "peers.jsonl"): sent} {
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	g, err := segments.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	g.Observe(segments.Obs{Pane: "%3", Agent: "claude", Name: "flint", Transcript: path, PID: 42}, time.Now())
	if err := g.Save(); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := cliChat([]string{"flint"}, dir, &buf, false); err != nil {
		t.Fatal(err)
	}
	want := "message    from api %36: does your change touch this table?\nuser       " + line + "\n"
	if buf.String() != want {
		t.Fatalf("got %q, want %q", buf.String(), want)
	}
}
