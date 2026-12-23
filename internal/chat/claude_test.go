package chat

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/blox-eng/matchblox/internal/proto"
)

func decodeAll(dec Decoder, lines ...string) []Entry {
	var out []Entry
	for i, l := range lines {
		out = append(out, dec.Decode([]byte(l), "0:"+strconv.Itoa(i))...)
	}
	return out
}

func TestClaudeBlocksOfOneMessageKeepOrder(t *testing.T) {
	got := decodeAll(NewClaude(&Counts{}),
		`{"type":"assistant","uuid":"u1","message":{"id":"m1","role":"assistant","content":[{"type":"thinking","thinking":"hmm"}]}}`,
		`{"type":"assistant","uuid":"u2","message":{"id":"m1","role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls"}}]}}`,
		`{"type":"assistant","uuid":"u3","message":{"id":"m1","role":"assistant","content":[{"type":"text","text":"done"}]}}`,
	)
	want := []struct {
		id   string
		kind Kind
	}{{"u1#0", KindThinking}, {"u2#0", KindTool}, {"u3#0", KindAssistant}}
	if len(got) != len(want) {
		t.Fatalf("got %d entries, want 3: %+v", len(got), got)
	}
	for i, w := range want {
		if got[i].ID != w.id || got[i].Kind != w.kind {
			t.Errorf("entry %d is %s %s, want %s %s", i, got[i].ID, got[i].Kind, w.id, w.kind)
		}
	}
}

func TestAToolResultLinksToItsCall(t *testing.T) {
	got := decodeAll(NewClaude(&Counts{}),
		`{"type":"assistant","uuid":"u1","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"/work/scratch/a.txt"}}]}}`,
		`{"type":"user","uuid":"u2","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"apples","is_error":true}]}}`,
	)
	if len(got) != 2 || got[0].Kind != KindTool || got[1].Kind != KindResult {
		t.Fatalf("want a tool and a result: %+v", got)
	}
	if got[0].Extra["call"] != "t1" || got[1].Extra["call"] != "t1" {
		t.Errorf("call links: tool %q, result %q", got[0].Extra["call"], got[1].Extra["call"])
	}
	if got[0].Extra["name"] != "Read" || got[0].Extra["path"] != "/work/scratch/a.txt" {
		t.Errorf("tool extras: %v", got[0].Extra)
	}
	if got[1].Extra["error"] != "true" || got[1].Text != "apples" {
		t.Errorf("result: %+v", got[1])
	}
}

func TestAnEditIsADiffAndAQuestionIsAQuestion(t *testing.T) {
	got := decodeAll(NewClaude(&Counts{}),
		`{"type":"assistant","uuid":"u1","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Edit","input":{"file_path":"/work/scratch/calc.py","old_string":"a - b","new_string":"a + b"}}]}}`,
		`{"type":"assistant","uuid":"u2","message":{"role":"assistant","content":[{"type":"tool_use","id":"t2","name":"AskUserQuestion","input":{"questions":[{"question":"Which fruit?","options":[{"label":"kiwi"},{"label":"mango"}]}]}}]}}`,
	)
	if len(got) != 2 || got[0].Kind != KindDiff || got[1].Kind != KindQuestion {
		t.Fatalf("want a diff and a question: %+v", got)
	}
	if got[0].Text != "- a - b\n+ a + b" || got[0].Extra["path"] != "/work/scratch/calc.py" {
		t.Errorf("diff: %+v", got[0])
	}
	if got[1].Text != "Which fruit?\n- kiwi\n- mango" {
		t.Errorf("question: %q", got[1].Text)
	}
}

// TestAnUnknownClaudeRecordTypeIsCountedNotShown: a record type the decoder
// does not know holds no message, so the chat shows nothing for it. It is
// counted, for matchblox agents. Before, each one was an empty row that the
// app drew as "Couldn't read this entry", hundreds in one chat.
func TestAnUnknownClaudeRecordTypeIsCountedNotShown(t *testing.T) {
	counts := &Counts{}
	if got := NewClaude(counts).Decode([]byte(`{"type":"future-thing","version":"9.9.9"}`), "0:42"); len(got) != 0 {
		t.Fatalf("want no row: %+v", got)
	}
	if n := counts.Get("claude/9.9.9"); n != 1 {
		t.Errorf("counts.Get = %d, want 1", n)
	}
}

// TestAnUnreadableClaudeMessageIsAFaintRow: a user or assistant record whose
// content does not parse is a turn the person would miss, so it shows.
func TestAnUnreadableClaudeMessageIsAFaintRow(t *testing.T) {
	counts := &Counts{}
	got := NewClaude(counts).Decode([]byte(`{"type":"assistant","uuid":"a1","version":"9.9.9","message":{"role":"assistant","content":42}}`), "0:42")
	if len(got) != 1 || got[0].Kind != KindUnknown || got[0].ID != "a1#0" {
		t.Fatalf("want one unknown row: %+v", got)
	}
	if n := counts.Get("claude/9.9.9"); n != 1 {
		t.Errorf("counts.Get = %d, want 1", n)
	}
}

func TestALongTextIsCappedOnARune(t *testing.T) {
	long := "x" + strings.Repeat("é", 20480) // the cap falls inside a rune
	got := NewClaude(&Counts{}).Decode([]byte(`{"type":"user","uuid":"u1","message":{"role":"user","content":`+strconv.Quote(long)+`}}`), "0:0")
	if len(got) != 1 {
		t.Fatalf("want one entry: %d", len(got))
	}
	if e := got[0]; len(e.Text) > TextCap || !utf8.ValidString(e.Text) || e.Extra["cut"] != "40961" {
		t.Errorf("cap: %d bytes, valid %v, cut %q", len(e.Text), utf8.ValidString(e.Text), e.Extra["cut"])
	}
}

func TestSkippedRows(t *testing.T) {
	for name, row := range map[string]string{
		"meta":              `{"type":"user","uuid":"u","isMeta":true,"message":{"role":"user","content":"x"}}`,
		"sidechain":         `{"type":"assistant","uuid":"u","isSidechain":true,"message":{"role":"assistant","content":[{"type":"text","text":"x"}]}}`,
		"transcript only":   `{"type":"user","uuid":"u","isVisibleInTranscriptOnly":true,"message":{"role":"user","content":"x"}}`,
		"compact summary":   `{"type":"user","uuid":"u","isCompactSummary":true,"message":{"role":"user","content":"x"}}`,
		"summary":           `{"type":"summary","summary":"x","leafUuid":"u"}`,
		"harness text":      `{"type":"user","uuid":"u","message":{"role":"user","content":"<system-reminder>x</system-reminder>"}}`,
		"compact boundary":  `{"type":"system","subtype":"compact_boundary","uuid":"u","version":"2.1.352","content":"Conversation compacted"}`,
		"turn duration":     `{"type":"system","subtype":"turn_duration","uuid":"u","version":"2.1.352","durationMs":1200}`,
		"stop hook summary": `{"type":"system","subtype":"stop_hook_summary","uuid":"u","version":"2.1.352","hookCount":1}`,
		"init":              `{"type":"system","subtype":"init","uuid":"u","version":"2.1.352"}`,
		// Bookkeeping that Claude Code 2.1.35x writes, seen in live transcripts.
		"agent name":         `{"type":"agent-name","version":"2.1.352","agentName":"x"}`,
		"custom title":       `{"type":"custom-title","version":"2.1.352","customTitle":"x"}`,
		"mode":               `{"type":"mode","version":"2.1.352","mode":"normal"}`,
		"permission mode":    `{"type":"permission-mode","version":"2.1.352","permissionMode":"default"}`,
		"pr link":            `{"type":"pr-link","version":"2.1.352","prNumber":1}`,
		"file history":       `{"type":"file-history-snapshot","version":"2.1.352","snapshot":{}}`,
		"file history delta": `{"type":"file-history-delta","version":"2.1.352"}`,
		"autoreact ledger":   `{"type":"artifact-autoreact-ledger","version":"2.1.352"}`,
		"data flow gap":      `{"type":"data-flow-incomplete","version":"2.1.352"}`,
		"continued in":       `{"type":"continued-in","version":"2.1.352"}`,
	} {
		counts := &Counts{}
		if got := NewClaude(counts).Decode([]byte(row), "0:0"); len(got) != 0 {
			t.Errorf("%s gives %+v", name, got)
		}
		if n := counts.Get("claude/2.1.352") + counts.Get("claude/"); n != 0 {
			t.Errorf("%s counts %d unknown", name, n)
		}
	}
}

func TestARowWithNoUUIDTakesItsPlace(t *testing.T) {
	got := NewClaude(&Counts{}).Decode([]byte(`{"type":"user","message":{"role":"user","content":"hi"}}`), "2:300")
	if len(got) != 1 || got[0].ID != "2:300#0" || got[0].Kind != KindUser {
		t.Fatalf("got %+v", got)
	}
}

func TestImagesAndRedactedThinkingShow(t *testing.T) {
	counts := &Counts{}
	got := decodeAll(NewClaude(counts),
		`{"type":"user","uuid":"u1","version":"2.1.352","message":{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AAAA"}},{"type":"text","text":"what is this?"}]}}`,
		`{"type":"assistant","uuid":"u2","version":"2.1.352","message":{"role":"assistant","content":[{"type":"redacted_thinking","data":"opaque"}]}}`,
	)
	if len(got) != 3 {
		t.Fatalf("want 3 entries: %+v", got)
	}
	if e := got[0]; e.Kind != KindUser || e.Text != "Image" || e.Extra["image"] != "1" || e.ID != "u1#0" {
		t.Errorf("image: %+v", e)
	}
	if e := got[2]; e.Kind != KindThinking || e.Text != "" {
		t.Errorf("redacted thinking: %+v", e)
	}
	if n := counts.Get("claude/2.1.352"); n != 0 {
		t.Errorf("%d unknown", n)
	}
}

func TestASlashCommandShowsAsTyped(t *testing.T) {
	row := `{"type":"user","uuid":"u1","message":{"role":"user","content":"<command-name>/review</command-name>\n<command-message>review</command-message>\n<command-args>the export</command-args>"}}`
	got := NewClaude(&Counts{}).Decode([]byte(row), "0:0")
	if len(got) != 1 || got[0].Kind != KindUser || got[0].Text != "/review the export" {
		t.Fatalf("a slash command gives %+v", got)
	}
}

func TestALineThatIsNotJSONCountsAsUnknown(t *testing.T) {
	counts := &Counts{}
	got := NewClaude(counts).Decode([]byte(`{"type":"user",`), "0:0")
	if len(got) != 1 || got[0].Kind != KindUnknown {
		t.Fatalf("got %+v", got)
	}
	if n := counts.Get("claude/unknown"); n != 1 {
		t.Errorf("claude/unknown = %d, want 1", n)
	}
}

func TestNilCountsAreSafe(t *testing.T) {
	var c *Counts
	c.Add("claude/1")
	if n := c.Get("claude/1"); n != 0 {
		t.Errorf("nil counts give %d", n)
	}
	if got := NewClaude(nil).Decode([]byte(`{"type":"future-thing"}`), "0:0"); len(got) != 0 {
		t.Errorf("future-thing: got %+v", got)
	}
	if got := NewClaude(nil).Decode([]byte(`{"type":"user","message":{"content":42}}`), "0:0"); len(got) != 1 {
		t.Errorf("unreadable: got %+v", got)
	}
}

func TestASwitchPromptIsADivider(t *testing.T) {
	row := `{"type":"user","uuid":"u1","message":{"role":"user","content":` + strconv.Quote(proto.DefaultHandoff) + `}}`
	got := NewClaude(&Counts{}).Decode([]byte(row), "0:0")
	if len(got) != 1 || got[0].Kind != KindDivider {
		t.Fatalf("a switch prompt gives %+v", got)
	}
}

func FuzzDecodeClaude(f *testing.F) {
	paths, _ := filepath.Glob("testdata/transcripts/claude/*/*.jsonl")
	for _, p := range paths {
		file, err := os.Open(p)
		if err != nil {
			f.Fatal(err)
		}
		sc := bufio.NewScanner(file)
		sc.Buffer(nil, 8<<20)
		for sc.Scan() {
			f.Add(append([]byte(nil), sc.Bytes()...))
		}
		file.Close()
	}
	dec := NewClaude(&Counts{})
	f.Fuzz(func(t *testing.T, rec []byte) {
		for _, e := range dec.Decode(rec, "0:0") {
			if len(e.Text) > TextCap {
				t.Fatalf("an entry over the cap: %d bytes", len(e.Text))
			}
		}
	})
}

// TestAQueuedHumanMessageIsAUserEntry: a message typed while Claude works
// can be logged only as a queued_command attachment, never as a user row.
func TestAQueuedHumanMessageIsAUserEntry(t *testing.T) {
	queued := `{"type":"attachment","uuid":"a1","version":"2.1.352","attachment":{"type":"queued_command","prompt":"also run the linter","source_uuid":"s1","origin":{"kind":"human"}}}`
	got := NewClaude(&Counts{}).Decode([]byte(queued), "0:0")
	if len(got) != 1 || got[0].Kind != KindUser || got[0].Text != "also run the linter" || got[0].ID != "s1#0" {
		t.Fatalf("got %+v", got)
	}
	noSource := `{"type":"attachment","uuid":"a1","attachment":{"type":"queued_command","prompt":"hi","origin":{"kind":"human"}}}`
	if got := NewClaude(&Counts{}).Decode([]byte(noSource), "0:0"); len(got) != 1 || got[0].ID != "a1#0" {
		t.Fatalf("no source_uuid: %+v", got)
	}
	for name, row := range map[string]string{
		"task notification": `{"type":"attachment","uuid":"a2","attachment":{"type":"queued_command","prompt":"<task-notification>x</task-notification>","origin":{"kind":"task-notification"}}}`,
		"no origin":         `{"type":"attachment","uuid":"a3","attachment":{"type":"queued_command","prompt":"x"}}`,
		"other attachment":  `{"type":"attachment","uuid":"a4","attachment":{"type":"skill_listing","content":"x"}}`,
	} {
		counts := &Counts{}
		if got := NewClaude(counts).Decode([]byte(row), "0:0"); len(got) != 0 {
			t.Errorf("%s gives %+v", name, got)
		}
		if n := counts.Get("claude/"); n != 0 {
			t.Errorf("%s counts %d unknown", name, n)
		}
	}
}
