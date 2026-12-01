package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/blox-eng/matchblox/internal/sample"
)

// A failed push shows once on the Machine tab, under the alerts; without
// one the tab has no push line.
func TestTheMachineTabShowsAPushFailureOnce(t *testing.T) {
	st := fixtureState()
	st.Alerts = []sample.Alert{{Key: "load", Level: "warn", Title: "load high"}}
	st.Push = "push: relay 503"
	m, _ := loadedWith(t, 100, st)
	m.setTab(tabMachine)
	out := screen(m)
	if n := strings.Count(out, "push: relay 503"); n != 1 {
		t.Fatalf("the push line shows %d times:\n%s", n, out)
	}
	lines := m.machine(100)
	at := func(want string) int {
		for i, l := range lines {
			if strings.Contains(ansi.Strip(l), want) {
				return i
			}
		}
		return -1
	}
	if a, p, load := at("load high"), at("push: relay 503"), at("pressure cpu"); a < 0 || p != a+1 || load < p {
		t.Fatalf("alert %d, push %d, cpu %d: want the push line under the alerts", a, p, load)
	}
	if l := lines[at("push: relay 503")]; !strings.Contains(l, m.st.warn.Render("push: relay 503")) {
		t.Fatalf("the push line is not in warn: %q", l)
	}

	st.Push = ""
	m, _ = loadedWith(t, 100, st)
	m.setTab(tabMachine)
	if out := screen(m); strings.Contains(out, "push:") {
		t.Fatalf("a push line without a failure:\n%s", out)
	}
}

// A state file that is off shows on the Machine tab, under the push line.
func TestAnOffStoreShowsOnMachine(t *testing.T) {
	const line = "chains: chains.json does not parse. Move it away, and matchblox starts it empty."
	st := fixtureState()
	st.Push = "push: relay 503"
	st.Off = []string{line}
	m, _ := loadedWith(t, 200, st)
	m.setTab(tabMachine)
	if n := strings.Count(screen(m), line); n != 1 {
		t.Fatalf("the off line shows %d times:\n%s", n, screen(m))
	}
	lines := m.machine(200)
	if p := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(ansi.Strip(l), "push: relay 503") }); p < 0 ||
		p+1 >= len(lines) || strings.TrimSpace(ansi.Strip(lines[p+1])) != line {
		t.Fatalf("want the off line under the push line:\n%s", strings.Join(lines, "\n"))
	}
}

// `matchblox status --text` names a state file that is off in the console's words.
func TestStatusTextNamesAnOffStore(t *testing.T) {
	const line = "chains: chains.json does not parse. Move it away, and matchblox starts it empty."
	st := fixtureState()
	st.Off = []string{line}
	if out := Summary(st.Doc); !strings.Contains(out, "\n"+line+"\n") {
		t.Fatalf("no %q in\n%s", line, out)
	}
}
