package chat

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The fixtures are real agent transcripts in a public repo. A secret, a home
// path, an address or a deny-listed name in them is published for good.
var (
	secrets = regexp.MustCompile(`sk-ant-[A-Za-z0-9_-]{20,}|sk-(?:proj-|svcacct-|admin-)?[A-Za-z0-9_-]{32,}|eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.|gh[pousr]_[A-Za-z0-9]{30,}|github_pat_|AKIA[0-9A-Z]{16}|-----BEGIN`)
	homes   = regexp.MustCompile(`/home/|/Users/`)
	emails  = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	allowed = regexp.MustCompile(`^(noreply@anthropic\.com|[^@]+@example\.com)$`)
)

// privateText names each line under dir that would leak, and fails when dir holds no transcript.
func privateText(dir string, deny []string) ([]string, error) {
	var hits []string
	files := 0
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".jsonl") && !strings.HasSuffix(path, ".json") {
			return err
		}
		if strings.HasSuffix(path, ".jsonl") {
			files++
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(nil, 8<<20)
		for n := 1; sc.Scan(); n++ {
			line := sc.Text()
			at := fmt.Sprintf("%s:%d", path, n)
			if m := secrets.FindString(line); m != "" {
				hits = append(hits, at+": a secret")
			}
			if homes.MatchString(line) {
				hits = append(hits, at+": a home path")
			}
			for _, e := range emails.FindAllString(line, -1) {
				if !allowed.MatchString(e) {
					hits = append(hits, at+": an e-mail address")
				}
			}
			low := strings.ToLower(line)
			for _, w := range deny {
				if strings.Contains(low, w) {
					hits = append(hits, at+": a deny-listed name")
				}
			}
		}
		return sc.Err()
	})
	if err == nil && files == 0 {
		err = fmt.Errorf("no fixtures under %s", dir)
	}
	return hits, err
}

func denyList(t *testing.T) []string {
	path := os.Getenv("MATCHBLOX_DENYLIST")
	if path == "" {
		t.Log("deny-list not checked: MATCHBLOX_DENYLIST is unset")
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var words []string
	for _, w := range strings.Split(string(b), "\n") {
		if w = strings.ToLower(strings.TrimSpace(w)); w != "" && !strings.HasPrefix(w, "#") {
			words = append(words, w)
		}
	}
	return words
}

func TestFixturesHoldNoPrivateText(t *testing.T) {
	hits, err := privateText(filepath.Join("testdata", "transcripts"), denyList(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hits {
		t.Error(h)
	}
}

func fixtureDir(t *testing.T, text string) string {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.jsonl"), []byte(text+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestTheGuardCatchesAHomePath(t *testing.T) {
	hits, err := privateText(fixtureDir(t, `{"cwd":"/home/alice/x"}`), nil)
	if err != nil || len(hits) != 1 {
		t.Fatalf("hits %v, err %v; want one home path", hits, err)
	}
}

func TestTheGuardPassesTaskText(t *testing.T) {
	hits, err := privateText(fixtureDir(t, `{"text":"task-list disk-usage noreply@anthropic.com"}`), nil)
	if err != nil || len(hits) != 0 {
		t.Fatalf("hits %v, err %v; want none", hits, err)
	}
}

func TestTheGuardCatchesNewerKeyShapes(t *testing.T) {
	x := strings.Repeat("Ab1_", 10)
	for name, key := range map[string]string{
		"project key": "sk-proj-" + x,
		"jwt":         "eyJ" + x + ".eyJ" + x + "." + x,
	} {
		hits, err := privateText(fixtureDir(t, `{"text":"`+key+`"}`), nil)
		if err != nil || len(hits) != 1 {
			t.Errorf("%s: hits %v, err %v; want one secret", name, hits, err)
		}
	}
}
