package ships

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// TestFilesAreReadOncePerHead: the changed files are asked for once for each
// head, never with each poll, and never those of another head.
func TestFilesAreReadOncePerHead(t *testing.T) {
	w := newWorld(t)
	tr := w.tracker()
	head := "a1"
	var asked []bool
	tr.GH = func(_ context.Context, args ...string) ([]byte, error) {
		files := ""
		withFiles := strings.Contains(args[len(args)-1], "files(first:100){nodes{path}}")
		asked = append(asked, withFiles)
		if withFiles {
			files = `,"files":{"nodes":[{"path":"api/` + head + `.go"},{"path":"web/app.ts"}]}`
		}
		return fmt.Appendf(nil, `{"data":{"repository":{"squashMergeAllowed":true,"trunk":{"name":"main"},"pr7":{"number":7,"state":"OPEN",
			"url":"https://github.com/hearth/hearth/pull/7","mergeable":"MERGEABLE","mergeStateStatus":"CLEAN","baseRefName":"main","headRefName":"b","headRefOid":%q%s}}}}`, head, files), nil
	}
	s := w.session("a", "%1", toolUse("v", "/w", "", "gh pr view 7"))
	poll := func() []string {
		t.Helper()
		w.clock = w.clock.Add(PollEvery)
		sh := find(w.scan(tr, s), 7)
		if sh == nil {
			t.Fatal("no #7")
		}
		return sh.Files
	}
	for i, want := range [][]string{nil, {"api/a1.go", "web/app.ts"}, {"api/a1.go", "web/app.ts"}} {
		if got := poll(); !slices.Equal(got, want) {
			t.Errorf("poll %d: %q, want %q", i, got, want)
		}
	}
	head = "b2"
	for i, want := range [][]string{nil, {"api/b2.go", "web/app.ts"}, {"api/b2.go", "web/app.ts"}} {
		if got := poll(); !slices.Equal(got, want) {
			t.Errorf("poll %d of the new head: %q, want %q", i, got, want)
		}
	}
	if want := []bool{false, true, false, false, true, false}; !slices.Equal(asked, want) {
		t.Errorf("asked for files %v, want %v", asked, want)
	}
}

// TestFailedCheckHasItsJob: the first failed check, in GitHub's order, says
// where its log is; the others are named.
func TestFailedCheckHasItsJob(t *testing.T) {
	read := func(nodes string) Ship {
		t.Helper()
		b := `{"data":{"repository":{"trunk":{"name":"main"},"pr7":{"number":7,"state":"OPEN","mergeable":"MERGEABLE","mergeStateStatus":"UNSTABLE","baseRefName":"main","headRefOid":"abc",
			"commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"checkRunCount":3,"checkRunCountsByState":[{"state":"FAILURE","count":2},{"state":"SUCCESS","count":1}],"nodes":[` + nodes + `]}}}}]}}}}}`
		a, err := parseAnswer([]byte(b), []int{7}, false, now)
		if err != nil {
			t.Fatal(err)
		}
		return reported(*a.PRs[7], 7, nil)
	}
	job := func(name string, id int) string {
		return fmt.Sprintf(`{"__typename":"CheckRun","name":%q,"conclusion":"FAILURE","detailsUrl":"https://github.com/o/app/actions/runs/5/job/%d"}`, name, id)
	}
	sh := read(`{"__typename":"CheckRun","name":"vet","conclusion":"SUCCESS"},` + job("test", 71) + "," + job("lint", 72))
	if sh.Failed != "test" || sh.FailedJob != 71 || sh.FailedLink != "https://github.com/o/app/actions/runs/5/job/71" || !slices.Equal(sh.FailedMore, []string{"lint"}) {
		t.Errorf("%q job %d link %q more %q", sh.Failed, sh.FailedJob, sh.FailedLink, sh.FailedMore)
	}
	for name, c := range map[string]struct{ node, link string }{
		"a commit status":          {`{"__typename":"StatusContext","context":"deploy","state":"FAILURE","targetUrl":"https://ci.example/7"}`, "https://ci.example/7"},
		"a check of another app":   {`{"__typename":"CheckRun","name":"scan","conclusion":"FAILURE","detailsUrl":"https://scan.example/actions/runs/5/job/71"}`, "https://scan.example/actions/runs/5/job/71"},
		"another repository's job": {`{"__typename":"CheckRun","name":"scan","conclusion":"FAILURE","detailsUrl":"https://github.com/o/other/actions/runs/5/job/71"}`, "https://github.com/o/other/actions/runs/5/job/71"},
		"a link that is no https":  {`{"__typename":"CheckRun","name":"scan","conclusion":"FAILURE","detailsUrl":"javascript:alert(1)"}`, ""},
		"no link":                  {`{"__typename":"CheckRun","name":"scan","conclusion":"FAILURE"}`, ""},
	} {
		if sh := read(c.node); sh.FailedJob != 0 || sh.FailedLink != c.link {
			t.Errorf("%s: job %d, link %q", name, sh.FailedJob, sh.FailedLink)
		}
	}
}
