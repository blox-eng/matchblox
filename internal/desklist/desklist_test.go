package desklist

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

var dir = filepath.Join("..", "..", "testdata", "desklist")

func twoHosts(t *testing.T) Input {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "two-hosts.json"))
	if err != nil {
		t.Fatal(err)
	}
	var in Input
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	return in
}

// TestBuildMatchesTheConsoleOrder: the golden is the order the console drew
// before the rules moved here (internal/app TestConsoleOrderIsTheDeskListGolden).
func TestBuildMatchesTheConsoleOrder(t *testing.T) {
	rows, _ := Build(twoHosts(t))
	type row struct {
		Host  string `json:"host"`
		Name  string `json:"name"`
		Group string `json:"group"`
	}
	var got []byte
	for _, r := range rows {
		line, _ := json.Marshal(row{r.Host, r.Session.Name, GroupNames[r.Group]})
		got = append(append(got, line...), '\n')
	}
	want, err := os.ReadFile(filepath.Join(dir, "two-hosts.golden"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("Build lists\n%s\nwant\n%s", got, want)
	}
	for _, r := range rows {
		if r.Host == "build-box" && r.Session.Name == "stoker" && (!r.Head || !r.Headless || r.Chain != "c2") {
			t.Errorf("build-box's headless head: %+v", r)
		}
	}
}

func TestAsksIsMenuPermitOrAsk(t *testing.T) {
	rows, _ := Build(twoHosts(t))
	asks := map[[2]string]bool{}
	for _, r := range rows {
		asks[[2]string{r.Host, r.Session.Name}] = r.Asks
	}
	for k, want := range map[[2]string]bool{
		{"", "docs"}:              false, // waits by its queue row only
		{"", "api-fix"}:           true,  // a drawn menu
		{"build-box", "review"}:   true,  // a permit while it works
		{"build-box", "question"}: true,  // an adapter's question, no menu
		{"build-box", "api-fix"}:  false,
	} {
		if got, ok := asks[k]; !ok || got != want {
			t.Errorf("%v asks %v (listed %v), want %v", k, got, ok, want)
		}
	}
}
