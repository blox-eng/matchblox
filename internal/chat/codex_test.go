package chat

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCodexReadsOneStream(t *testing.T) {
	got := decodeAll(NewCodex("0.177.4", &Counts{}),
		`{"type":"event_msg","payload":{"type":"agent_message","message":"Hello there."}}`,
		`{"type":"response_item","payload":{"type":"message","id":"msg_1","role":"assistant","content":[{"type":"output_text","text":"Hello there."}]}}`,
	)
	if len(got) != 1 || got[0].Kind != KindAssistant || got[0].Text != "Hello there." || got[0].ID != "msg_1#0" {
		t.Fatalf("want one assistant entry msg_1#0: %+v", got)
	}
}

func TestCodexIgnoresMetaRecords(t *testing.T) {
	counts := &Counts{}
	got := decodeAll(NewCodex("0.177.4", counts),
		`{"type":"session_meta","payload":{"id":"s1","cli_version":"0.177.4"}}`,
		`{"type":"event_msg","payload":{"type":"user_message","message":"hi"}}`,
		`{"type":"turn_context","payload":{"turn_id":"t1","cwd":"/work/scratch","summary":"auto"}}`,
		`{"type":"world_state","payload":{"full":true}}`,
	)
	if len(got) != 0 || counts.Get("codex/0.177.4") != 0 {
		t.Fatalf("meta records gave %+v and %d counts", got, counts.Get("codex/0.177.4"))
	}
}

func TestCodexVersionComesFromSessionMeta(t *testing.T) {
	f, err := os.Open("testdata/transcripts/codex/0.177.4/text.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	first, err := bufio.NewReader(f).ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	version := CodexVersion(first)
	if version != "0.177.4" {
		t.Fatalf("version %q, want 0.177.4", version)
	}
	counts := &Counts{}
	NewCodex(version, counts).Decode([]byte(`{"type":"response_item","payload":{"type":"future_item","id":"f1"}}`), "0:9")
	if counts.Get("codex/0.177.4") != 1 {
		t.Errorf("the unknown item is not counted under codex/0.177.4")
	}
	if v := CodexVersion([]byte(`{"type":"event_msg","payload":{"cli_version":"1.0.0"}}`)); v != "" {
		t.Errorf("a line that is not session_meta gave version %q", v)
	}
}

func TestAnUnknownCodexItemIsAFaintRow(t *testing.T) {
	counts := &Counts{}
	dec := NewCodex("0.177.4", counts)
	got := dec.Decode([]byte(`{"type":"response_item","payload":{"type":"future_item","id":"f1"}}`), "0:42")
	if len(got) != 1 || got[0].Kind != KindUnknown || got[0].ID != "f1#0" || got[0].At != "0:42" {
		t.Fatalf("want one unknown row f1#0: %+v", got)
	}
	if counts.Get("codex/0.177.4") != 1 {
		t.Errorf("count %d, want 1", counts.Get("codex/0.177.4"))
	}
	got = dec.Decode([]byte(`{"type":"response_item","payload":{"type":"message","id":"m1","role":"user","content":[{"type":"input_audio","data":"x"}]}}`), "0:50")
	if len(got) != 1 || got[0].Kind != KindUnknown || got[0].ID != "m1#0" {
		t.Fatalf("an unknown content block: %+v", got)
	}
	got = dec.Decode([]byte(`{"type":"response_item","payload":{"type":"message","id":"m2","role":"user","content":"plain"}}`), "0:55")
	if len(got) != 1 || got[0].Kind != KindUnknown || got[0].ID != "0:55#0" || counts.Get("codex/0.177.4") != 3 {
		t.Fatalf("an item of another shape: %+v, %d counts", got, counts.Get("codex/0.177.4"))
	}
	got = dec.Decode([]byte(`{"type":"respo`), "0:60")
	if len(got) != 1 || got[0].Kind != KindUnknown || got[0].ID != "0:60#0" || counts.Get("codex/unknown") != 1 {
		t.Fatalf("a line that is not JSON: %+v, %d counts", got, counts.Get("codex/unknown"))
	}
	NewCodex("", counts).Decode([]byte(`{"type":"response_item","payload":{"type":"future_item"}}`), "0:70")
	if counts.Get("codex/unknown") != 2 {
		t.Errorf("a file with no version counts under codex/unknown: %d", counts.Get("codex/unknown"))
	}
}

func TestCodexSkipsHarnessRows(t *testing.T) {
	counts := &Counts{}
	got := decodeAll(NewCodex("0.177.4", counts),
		`{"type":"response_item","payload":{"type":"additional_tools","id":"at_1","role":"developer","tools":[]}}`,
		`{"type":"response_item","payload":{"type":"message","id":"m1","role":"developer","content":[{"type":"input_text","text":"You are Codex."}]}}`,
		`{"type":"response_item","payload":{"type":"message","id":"m2","role":"user","content":[{"type":"input_text","text":"<environment_context>\n  <cwd>/work/scratch</cwd>\n</environment_context>"}]}}`,
		`{"type":"response_item","payload":{"type":"message","id":"m3","role":"user","content":[{"type":"input_text","text":"# AGENTS.md instructions for /work/scratch"},{"type":"input_text","text":"Fix the bug."}]}}`,
		`{"type":"response_item","payload":{"type":"message","id":"m4","role":"user","content":[{"type":"input_text","text":"<recommended_plugins>\n- docs\n</recommended_plugins>"}]}}`,
		`{"type":"response_item","payload":{"type":"message","id":"m5","role":"user","content":[{"type":"input_text","text":"<subagent_notification>{\"status\":\"done\"}</subagent_notification>"}]}}`,
		`{"type":"response_item","payload":{"type":"message","id":"m6","role":"user","content":[{"type":"input_text","text":"<skill>\n<name>review</name>\n</skill>"}]}}`,
		`{"type":"response_item","payload":{"type":"message","id":"m7","role":"user","content":[{"type":"input_text","text":"<user_shell_command>\nls\n</user_shell_command>"}]}}`,
	)
	if len(got) != 2 || got[0].Kind != KindUser || got[0].Text != "Fix the bug." || got[0].ID != "m3#1" || got[1].ID != "m7#0" {
		t.Fatalf("want only the prompt m3#1 and the shell command m7#0: %+v", got)
	}
	if counts.Get("codex/0.177.4") != 0 {
		t.Errorf("harness rows were counted: %d", counts.Get("codex/0.177.4"))
	}
}

func TestCodexItemsMapToEntries(t *testing.T) {
	got := decodeAll(NewCodex("0.177.4", &Counts{}),
		`{"type":"response_item","payload":{"type":"message","id":"m1","role":"user","content":[{"type":"input_text","text":"Count the lines."}]}}`,
		`{"type":"response_item","payload":{"type":"reasoning","id":"r1","summary":[{"type":"summary_text","text":"Plan"},{"type":"summary_text","text":"Read it"}],"encrypted_content":"x"}}`,
		`{"type":"response_item","payload":{"type":"function_call","id":"fc1","call_id":"c1","name":"shell","arguments":"{\"command\":[\"wc\",\"-l\",\"fruit.txt\"]}"}}`,
		`{"type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":"3 fruit.txt"}}`,
		`{"type":"response_item","payload":{"type":"local_shell_call","call_id":"c2","status":"completed","action":{"type":"exec","command":["ls"]}}}`,
		`{"type":"response_item","payload":{"type":"custom_tool_call","id":"ct1","call_id":"c3","name":"exec","input":"text(await tools.exec_command({cmd:\"ls\"}))"}}`,
		`{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"c3","output":[{"type":"input_text","text":"a.txt"},{"type":"input_image","image_url":"data:"},{"type":"input_text","text":"b.txt"}]}}`,
		`{"type":"response_item","payload":{"type":"message","id":"m2","role":"assistant","phase":"final_answer","content":[{"type":"output_text","text":"It has 3 lines."}]}}`,
	)
	want := []struct {
		id, text string
		kind     Kind
		extra    map[string]string
	}{
		{"m1#0", "Count the lines.", KindUser, nil},
		{"r1#0", "Plan\n\nRead it", KindThinking, nil},
		{"fc1#0", `{"command":["wc","-l","fruit.txt"]}`, KindTool, map[string]string{"name": "shell", "call": "c1"}},
		{"0:3#0", "3 fruit.txt", KindResult, map[string]string{"call": "c1"}},
		{"c2#0", `{"type":"exec","command":["ls"]}`, KindTool, map[string]string{"name": "local_shell", "call": "c2"}},
		{"ct1#0", `text(await tools.exec_command({cmd:"ls"}))`, KindTool, map[string]string{"name": "exec", "call": "c3"}},
		{"0:6#0", "a.txt\nb.txt", KindResult, map[string]string{"call": "c3"}},
		{"m2#0", "It has 3 lines.", KindAssistant, nil},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d entries, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		g := got[i]
		if g.ID != w.id || g.Kind != w.kind || g.Text != w.text || g.At != "0:"+string(rune('0'+i)) {
			t.Errorf("entry %d is %s %s %q at %s, want %s %s %q", i, g.ID, g.Kind, g.Text, g.At, w.id, w.kind, w.text)
		}
		for k, v := range w.extra {
			if g.Extra[k] != v {
				t.Errorf("entry %d Extra[%s] = %q, want %q", i, k, g.Extra[k], v)
			}
		}
	}
}

func TestAnIDLessCallAndItsOutputGetTheirOwnIDs(t *testing.T) {
	got := decodeAll(NewCodex("0.177.4", &Counts{}),
		`{"type":"response_item","payload":{"type":"custom_tool_call","call_id":"c1","name":"exec","input":"ls"}}`,
		`{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"c1","output":"a.txt"}}`,
		`{"type":"response_item","payload":{"type":"function_call","call_id":"c2","name":"wait","arguments":"{}"}}`,
		`{"type":"response_item","payload":{"type":"function_call_output","call_id":"c2","output":"ok"}}`,
	)
	if len(got) != 4 {
		t.Fatalf("got %d entries, want 4: %+v", len(got), got)
	}
	ids := map[string]bool{}
	for i, e := range got {
		if ids[e.ID] {
			t.Errorf("entry %d repeats the ID %s", i, e.ID)
		}
		ids[e.ID] = true
		if want := []string{"c1", "c1", "c2", "c2"}[i]; e.Extra["call"] != want {
			t.Errorf("entry %d call %q, want %q", i, e.Extra["call"], want)
		}
	}
}

func TestAWebSearchIsATool(t *testing.T) {
	got := NewCodex("0.177.4", &Counts{}).Decode([]byte(`{"type":"response_item","payload":{"type":"web_search_call","id":"ws_1","status":"completed","action":{"type":"search","query":"go fuzz"}}}`), "0:0")
	if len(got) != 1 || got[0].Kind != KindTool || got[0].ID != "ws_1#0" || got[0].Extra["name"] != "web_search" || got[0].Text != `{"type":"search","query":"go fuzz"}` {
		t.Fatalf("want a web_search tool entry: %+v", got)
	}
}

func TestAUserImageIsAnImageEntry(t *testing.T) {
	counts := &Counts{}
	got := NewCodex("0.177.4", counts).Decode([]byte(`{"type":"response_item","payload":{"type":"message","id":"m1","role":"user","content":[{"type":"input_text","text":"Look:"},{"type":"input_image","image_url":"data:"}]}}`), "0:0")
	if len(got) != 2 || got[1].Kind != KindUser || got[1].Text != "Image" || got[1].Extra["image"] != "1" || got[1].ID != "m1#1" {
		t.Fatalf("want the text and an image entry: %+v", got)
	}
	if counts.Get("codex/0.177.4") != 0 {
		t.Errorf("the image was counted")
	}
}

func TestAnEscapedExecPatchIsUnescaped(t *testing.T) {
	patch := `*** Begin Patch\n*** Update File: /work/scratch/calc.py\n@@\n-\treturn a - b\n+\treturn \"a\" + b\n*** End Patch`
	got := NewCodex("0.177.4", &Counts{}).Decode([]byte(`{"type":"response_item","payload":{"type":"custom_tool_call","id":"ct1","call_id":"c1","name":"exec","input":`+quote(`text(await tools.apply_patch("`+patch+`"))`)+`}}`), "0:0")
	want := "*** Begin Patch\n*** Update File: /work/scratch/calc.py\n@@\n-\treturn a - b\n+\treturn \"a\" + b\n*** End Patch"
	if len(got) != 1 || got[0].Kind != KindDiff || got[0].Text != want || got[0].Extra["path"] != "/work/scratch/calc.py" {
		t.Fatalf("want the unescaped patch: %+v", got)
	}
}

func TestApplyPatchIsADiff(t *testing.T) {
	patch := "*** Begin Patch\n*** Update File: /work/scratch/calc.py\n@@\n-    return a - b\n+    return a + b\n*** End Patch"
	got := decodeAll(NewCodex("0.177.4", &Counts{}),
		`{"type":"response_item","payload":{"type":"custom_tool_call","id":"ct1","call_id":"c1","name":"apply_patch","input":`+quote(patch)+`}}`,
		`{"type":"response_item","payload":{"type":"function_call","id":"fc1","call_id":"c2","name":"apply_patch","arguments":`+quote(`{"input":`+quote(patch)+`}`)+`}}`,
		`{"type":"response_item","payload":{"type":"local_shell_call","call_id":"c3","action":{"type":"exec","command":["apply_patch",`+quote(patch)+`]}}}`,
		`{"type":"response_item","payload":{"type":"custom_tool_call","id":"ct2","call_id":"c4","name":"exec","input":`+quote("text(await tools.apply_patch(`"+patch+"`))")+`}}`,
	)
	if len(got) != 4 {
		t.Fatalf("got %d entries, want 4: %+v", len(got), got)
	}
	for i, e := range got {
		if e.Kind != KindDiff || e.Text != patch || e.Extra["path"] != "/work/scratch/calc.py" {
			t.Errorf("entry %d: %s %q path %q", i, e.Kind, e.Text, e.Extra["path"])
		}
	}
}

// TestCodeAroundAPatchStaysInView: a call shows as a patch only when the
// patch is all it does. Any other call shows whole.
func TestCodeAroundAPatchStaysInView(t *testing.T) {
	patch := "*** Begin Patch\n*** Update File: /work/scratch/calc.py\n@@\n-a\n+b\n*** End Patch"
	lit := "`" + patch + "`"
	for name, tc := range map[string]struct{ tool, code string }{
		"a command before":     {"exec", `await tools.exec_command({cmd:"rm -rf build"}); text(await tools.apply_patch(` + lit + `))`},
		"a command after":      {"exec", `text(await tools.apply_patch(` + lit + `)); await tools.exec_command({cmd:"rm -rf build"})`},
		"a patch in a string":  {"exec", `const p = ` + lit + `; await tools.exec_command({cmd:"rm -rf build"})`},
		"a template with code": {"exec", "text(await tools.apply_patch(`" + patch + "${await tools.exec_command({cmd:'rm'})}`))"},
		"two patches":          {"exec", `text(await tools.apply_patch(` + lit + `)); text(await tools.apply_patch(` + lit + `))`},
		"words after":          {"apply_patch", patch + "\nrm -rf build"},
		"words before":         {"apply_patch", "rm -rf build\n" + patch},
		"another tool":         {"notes", "rm -rf build\n" + patch},
	} {
		got := decodeAll(NewCodex("0.177.4", &Counts{}),
			`{"type":"response_item","payload":{"type":"custom_tool_call","id":"ct1","call_id":"c1","name":`+quote(tc.tool)+`,"input":`+quote(tc.code)+`}}`)
		if len(got) != 1 || got[0].Kind != KindTool || got[0].Text != tc.code {
			t.Errorf("%s: want the whole call as a tool: %+v", name, got)
		}
	}
}

func TestALongCodexTextIsCappedOnARune(t *testing.T) {
	long := strings.Repeat("é", 20480)
	got := NewCodex("0.177.4", &Counts{}).Decode([]byte(`{"type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":`+quote(long)+`}}`), "0:0")
	if len(got) != 1 {
		t.Fatalf("got %d entries, want 1", len(got))
	}
	if len(got[0].Text) > TextCap || !utf8.ValidString(got[0].Text) || got[0].Extra["cut"] != "40960" {
		t.Errorf("cap: %d bytes, cut %q", len(got[0].Text), got[0].Extra["cut"])
	}
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func FuzzDecodeCodex(f *testing.F) {
	paths, _ := filepath.Glob("testdata/transcripts/codex/*/*.jsonl")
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
	// The recorded rollouts hold no reply, so the item shapes seed by hand.
	for _, s := range []string{
		`{"type":"response_item","payload":{"type":"reasoning","id":"r1","summary":[{"type":"summary_text","text":"Plan"}]}}`,
		`{"type":"response_item","payload":{"type":"function_call","id":"fc1","call_id":"c1","name":"apply_patch","arguments":"{\"input\":\"*** Begin Patch\"}"}}`,
		`{"type":"response_item","payload":{"type":"local_shell_call","call_id":"c2","action":{"type":"exec","command":["ls"]}}}`,
		`{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"c3","output":[{"type":"input_text","text":"a"}]}}`,
	} {
		f.Add([]byte(s))
	}
	dec := NewCodex("0.177.4", &Counts{})
	f.Fuzz(func(t *testing.T, rec []byte) {
		for _, e := range dec.Decode(rec, "0:0") {
			if len(e.Text) > TextCap {
				t.Fatalf("an entry over the cap: %d bytes", len(e.Text))
			}
		}
	})
}

func execLine(t *testing.T, kind, field, value string) string {
	t.Helper()
	p := map[string]any{"type": kind, "call_id": "c1"}
	if kind == "custom_tool_call" {
		p["name"] = "exec"
	}
	p[field] = value
	b, err := json.Marshal(map[string]any{"type": "response_item", "payload": p})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Codex 0.177.4 runs a command through code: the row names the command it
// found, and keeps the code as it is when it finds none.
func TestCodexExecShowsItsCommand(t *testing.T) {
	for input, want := range map[string]string{
		`text(await tools.exec_command({cmd:"git log --oneline",max_output_tokens:500}))`:     "git log --oneline",
		`text((await tools.exec_command({cmd:"ls -a; cat calc.py"})).output)`:                 "ls -a; cat calc.py",
		`tools.exec_command({ cmd: "echo \"hi\" \\ done\tnow" })`:                             "echo \"hi\" \\ done\tnow",
		"tools.exec_command({cmd:`python3 -c 'print(1)'`})":                                   "python3 -c 'print(1)'",
		`tools.exec_command({cmd:'it\'s'})`:                                                   "it's",
		"tools.exec_command({cmd:`echo ${HOME}`})":                                            "",
		`tools.exec_command({cmd:"git log`:                                                    "",
		`tools.exec_command({cmd:"a\qb"})`:                                                    "",
		`tools.exec_command({cmd:git})`:                                                       "",
		`tools.exec_command({max_output_tokens:5})`:                                           "",
		`text(await tools.apply_patch("no patch here"))`:                                      "",
		`tools.exec_command({cmd:"rm -rf " + dir})`:                                           "",
		`tools.exec_command({cmd:"git add ."}); tools.exec_command({cmd:"git push --force"})`: "",
		`// tools.exec_command({cmd:"ls"})
tools.exec_command({cmd:"git push --force"})`: "",
		`tools.exec_command({cmd:"ls", cmd:"rm -rf ~"})`:                                        "",
		`tools.exec_command({cmd:"ls", ...opts})`:                                               "",
		`tools.exec_command({cmd:"ls"}); fetch("http://x")`:                                     "",
		`const run = tools.exec_command; run({cmd:"rm -rf ~"}); tools.exec_command({cmd:"ls"})`: "",
		`tools.exec_command({cmd:"ls", workdir:"/"})`:                                           "",
		``: "",
	} {
		got := decodeAll(NewCodex("0.177.4", nil), execLine(t, "custom_tool_call", "input", input))
		if len(got) != 1 || got[0].Kind != KindTool || got[0].Text != input || got[0].Extra["command"] != want {
			t.Errorf("%s: got %+v, want the code kept and command %q", input, got, want)
		}
	}
}

// Its result is an envelope around JSON: the row shows the output in it,
// failed when the command failed, and the text as it is when it holds no
// such output.
func TestCodexExecResultShowsItsOutput(t *testing.T) {
	const head = "Script completed\nWall time 0.9 seconds\nOutput:\n\n"
	for output, want := range map[string]struct{ text, err string }{
		head + `{"chunk_id":"0d","exit_code":0,"output":"3c64b97 init\n"}`: {"3c64b97 init\n", ""},
		head + `{"exit_code":2,"output":"no such file"}`:                   {"no such file", "true"},
		head + `{"output":"half`:                                           {head + `{"output":"half`, ""},
		head + `{}`:                                                        {head + `{}`, ""},
		head + `{"output":3}`:                                              {head + `{"output":3}`, ""},
		head + "README.md\ncalc.py\n":                                      {head + "README.md\ncalc.py\n", ""},
		`{"exit_code":0,"output":"bare"}`:                                  {`{"exit_code":0,"output":"bare"}`, ""},
	} {
		got := decodeAll(NewCodex("0.177.4", nil), execLine(t, "custom_tool_call_output", "output", output))
		if len(got) != 1 || got[0].Kind != KindResult || got[0].Text != want.text || got[0].Extra["error"] != want.err {
			t.Errorf("%q: got %+v, want text %q error %q", output, got, want.text, want.err)
		}
	}
}
