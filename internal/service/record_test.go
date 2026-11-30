package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func words(n int) string {
	return strings.TrimSpace(strings.Repeat("word ", n))
}

func TestCheckRecord(t *testing.T) {
	blank := formRecord("/w/main", "> Fix exports", "")
	noNext := strings.Replace(blank, "\n## Next step\n\n(none)\n", "", 1)
	for _, c := range []struct {
		name, text, flag, fix string
	}{
		{"the blank", blank, "", ""},
		{"no Next step", noNext, "record: no Next step", "Add the section `## Next step`."},
		{"Next action in its place", strings.Replace(blank, "## Next step", "## Next action", 1), "record: no Next step", "Add the section `## Next step`."},
		{"an extra section", blank + "\n## Notes\n\nmore\n", "record: extra section Notes", "Move it under one of the eight sections."},
		{"900 words outside Request, six of them (none)", strings.Replace(blank, "## Decisions\n\n(none)", "## Decisions\n\n"+words(900-6), 1), "record: 900/600 words", "Merge or remove facts until it is under 600 words. Request does not count."},
		{"words after Workspace count", strings.Replace(blank, "Workspace: /w/main\n", "Workspace: /w/main\n"+words(700)+"\n", 1), "record: 707/600 words", "Merge or remove facts until it is under 600 words. Request does not count."},
		{"2000 words inside Request", formRecord("/w/main", "> "+words(2000), ""), "", ""},
		{"Next step inside a fence", strings.Replace(noNext, "## Decisions\n\n(none)", "## Decisions\n\n```\n## Next step\n```", 1), "record: no Next step", "Add the section `## Next step`."},
		{"no Form 2 line", blankRecordV1, "", ""},
	} {
		flag, fix := checkRecord(c.text)
		if flag != c.flag || fix != c.fix {
			t.Errorf("%s: got %q, %q; want %q, %q", c.name, flag, fix, c.flag, c.fix)
		}
	}
}

func TestARequestWithAHeadingStaysOneSection(t *testing.T) {
	s, _ := switchTest(t)
	s.Home = t.TempDir()
	launch := "Fix\n## Notes\nthis"
	_, bundle, err := s.matchLaunch(t.Context(), "claude", "work", t.TempDir(), "", launch, true, nil, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(bundle, "handover.md"))
	if err != nil {
		t.Fatal(err)
	}
	if flag, fix := checkRecord(string(body)); flag != "" || fix != "" {
		t.Errorf("the blank record is flagged %q, %q:\n%s", flag, fix, body)
	}
	if got, ok := unwrittenRecord(string(body)); !ok || got != launch {
		t.Errorf("unwritten %q %v:\n%s", got, ok, body)
	}
}
