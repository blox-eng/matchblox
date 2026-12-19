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

func TestAnUnknownClaudeRecordIsAFaintRow(t *testing.T) {
	counts := &Counts{}
	got := NewClaude(counts).Decode([]byte(`{"type":"future-thing","version":"9.9.9"}`), "0:42")
	if len(got) != 1 || got[0].Kind != KindUnknown || got[0].ID != "0:42#0" {
		t.Fatalf("want one unknown row: %+v", got)
	}
	if n := counts.Get("claude/9.9.9"); n != 1 {
		t.Errorf("counts.Get = %d, want 1", n)
	}
}

func TestALongTextIsCappedOnARune(t *testing.T) {
	long := strings.Repeat("é", 20480)
	got := NewClaude(&Counts{}).Decode([]byte(`{"type":"user","uuid":"u1","message":{"role":"user","content":`+strconv.Quote(long)+`}}`), "0:0")
	if len(got) != 1 {
		t.Fatalf("want one entry: %d", len(got))
	}
	if e := got[0]; len(e.Text) > TextCap || !utf8.ValidString(e.Text) || e.Extra["cut"] != "40960" {
		t.Errorf("cap: %d bytes, valid %v, cut %q", len(e.Text), utf8.ValidString(e.Text), e.Extra["cut"])
	}
}

func TestSkippedRows(t *testing.T) {
	for name, row := range map[string]string{
		"meta":            `{"type":"user","uuid":"u","isMeta":true,"message":{"role":"user","content":"x"}}`,
		"sidechain":       `{"type":"assistant","uuid":"u","isSidechain":true,"message":{"role":"assistant","content":[{"type":"text","text":"x"}]}}`,
		"transcript only": `{"type":"user","uuid":"u","isVisibleInTranscriptOnly":true,"message":{"role":"user","content":"x"}}`,
		"compact summary": `{"type":"user","uuid":"u","isCompactSummary":true,"message":{"role":"user","content":"x"}}`,
		"summary":         `{"type":"summary","summary":"x","leafUuid":"u"}`,
		"harness text":    `{"type":"user","uuid":"u","message":{"role":"user","content":"<system-reminder>x</system-reminder>"}}`,
	} {
		counts := &Counts{}
		if got := NewClaude(counts).Decode([]byte(row), "0:0"); len(got) != 0 {
			t.Errorf("%s gives %+v", name, got)
		}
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
