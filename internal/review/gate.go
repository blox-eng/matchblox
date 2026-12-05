package review

import (
	"context"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/blox-eng/matchblox/internal/gitscan"
)

// maxQuietLines is the most changed lines a push carries at careful
// without waiting.
const maxQuietLines = 300

// recentReviews is how many history entries name the owner's paths.
const recentReviews = 5

// Facts are what the gate knows beyond the change itself.
type Facts struct {
	Rewrites  bool     // the push replaces commits origin has
	ToDefault bool     // the push goes to the default branch
	Commented []string // paths the owner commented on lately
	NoHistory bool     // the history that names those paths cannot be read
	Drops     int      // of a rewrite: the commits origin had that the push lacks
}

// Verdict says if a push waits for the owner, and why.
type Verdict struct {
	Waits bool
	Why   []Reason
	Drops int // the commits a rewrite takes off the remote
}

// Reason is one trigger: a lower-case label and the path that tripped it,
// "" when no path did.
type Reason struct {
	Label, Path string
}

// Decide is the gate's verdict at stop ("off", "sensitive", "careful" or
// "every") for a change r. surfaces are path globs by label.
//
// A change with no file and no commit has nothing to read: off the
// default branch it waits only for a history rewrite, which takes commits
// off the remote.
func Decide(stop string, r Review, f Facts, surfaces map[string][]string) Verdict {
	level := map[string]int{"sensitive": 1, "careful": 2, "every": 3}[stop]
	if len(r.Files) == 0 && len(r.Commits) == 0 && !f.ToDefault {
		if level >= 1 && f.Rewrites {
			return Verdict{Waits: true, Why: []Reason{{"history", ""}}, Drops: f.Drops}
		}
		return Verdict{}
	}
	var why []Reason
	add := func(label, p string) {
		if !slices.ContainsFunc(why, func(r Reason) bool { return r.Label == label }) {
			why = append(why, Reason{label, p})
		}
	}
	if level >= 1 {
		labels := make([]string, 0, len(surfaces))
		for label := range surfaces {
			labels = append(labels, label)
		}
		slices.Sort(labels)
		for _, file := range r.Files {
			for _, p := range pathsOf(file) {
				for _, label := range labels {
					if slices.ContainsFunc(surfaces[label], func(g string) bool { return globMatch(g, p) }) {
						add(label, p)
					}
				}
			}
			if leavesSuite(file) {
				add("tests", file.Old)
			}
		}
		if f.Rewrites {
			add("history", "")
		}
	}
	if level >= 2 {
		lines := 0
		for _, file := range r.Files {
			lines += file.Added + file.Removed
			for _, p := range pathsOf(file) {
				if slices.Contains(f.Commented, p) {
					add("yours", p)
				}
			}
		}
		if lines > maxQuietLines {
			add("size", "")
		}
		if f.ToDefault {
			add("default-branch", "")
		}
		if f.NoHistory {
			add("the review cannot read its history", "")
		}
	}
	if level >= 3 && len(why) == 0 {
		add("every", "")
	}
	v := Verdict{Waits: len(why) > 0, Why: why}
	if f.Rewrites && v.Waits {
		v.Drops = f.Drops
	}
	return v
}

// FactsFor reads the facts of a push of r.Head to r.Branch on origin: if it
// rewrites what origin has (a count git cannot give is a rewrite), if it goes to the default branch, and the paths
// commented on in the last entries of the repository's history.
func FactsFor(ctx context.Context, run gitscan.Runner, dir string, r Review, history []Entry) Facts {
	var f Facts
	head := r.Head
	if head == "" {
		head = "HEAD"
	}
	if remote := RemoteHead(ctx, run, dir, r.Branch); remote != "" {
		out, err := run(ctx, dir, "rev-list", "--count", "--end-of-options", head+".."+remote)
		n, nerr := strconv.Atoi(strings.TrimSpace(string(out)))
		f.Rewrites = err != nil || nerr != nil || n > 0
	}
	f.ToDefault = r.Branch != "" && r.Branch == DefaultBranch(ctx, run, dir)
	for _, e := range history[max(0, len(history)-recentReviews):] {
		for _, p := range e.Files {
			if !slices.Contains(f.Commented, p) {
				f.Commented = append(f.Commented, p)
			}
		}
	}
	return f
}

func pathsOf(f File) []string {
	var out []string
	for _, p := range []string{f.New, f.Old} {
		if p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// leavesSuite: the change takes a test out of the suite, by a delete or by a
// rename to a name that is no test.
func leavesSuite(f File) bool {
	switch f.Status {
	case "deleted":
		return isTest(f.Old)
	case "renamed":
		return isTest(f.Old) && !isTest(f.New)
	}
	return false
}

// isTest: the base name is *_test.*, *.test.* or *.spec.*, or a path
// segment is test or tests.
func isTest(p string) bool {
	base := path.Base(p)
	for _, g := range []string{"*_test.*", "*.test.*", "*.spec.*"} {
		if ok, _ := path.Match(g, base); ok {
			return true
		}
	}
	return slices.ContainsFunc(strings.Split(p, "/"), func(s string) bool { return s == "test" || s == "tests" })
}

// globMatch matches a slash path to a glob. A pattern with no "/" matches
// the base name at any depth; "**" matches zero or more segments.
func globMatch(pattern, p string) bool {
	if !strings.Contains(pattern, "/") {
		ok, _ := path.Match(pattern, path.Base(p))
		return ok
	}
	return matchSegs(strings.Split(pattern, "/"), strings.Split(p, "/"))
}

func matchSegs(pat, segs []string) bool {
	if len(pat) == 0 {
		return len(segs) == 0
	}
	if pat[0] == "**" {
		for i := 0; i <= len(segs); i++ {
			if matchSegs(pat[1:], segs[i:]) {
				return true
			}
		}
		return false
	}
	if len(segs) == 0 {
		return false
	}
	ok, _ := path.Match(pat[0], segs[0])
	return ok && matchSegs(pat[1:], segs[1:])
}
