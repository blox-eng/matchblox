package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blox-eng/matchblox/internal/mergeq"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/ships"
)

// mergeTest is a service whose queue has kindle-web's #214 and then
// hearth-api's #219, both of one repository and ready, and a paired phone.
// The runner records what it is asked to run.
func mergeTest(t *testing.T) (*Service, *ran) {
	t.Helper()
	s := queueTest(t, "")
	pairPocket(t, s.Home)
	r := &ran{}
	s.Actions.Run = r.run
	reportShips(s, readyShip("s1", 214), readyShip("s2", 219))
	drawForPhone(s)
	return s, r
}

// drawForPhone sends the list to a phone that draws SHIP.
func drawForPhone(s *Service) {
	st, _ := s.phoneStateFor(phoneReads{ship: true}, nil, "")
	s.noteListed(st)
}

func mergeOfPR(pane string, number int, head string) proto.Act {
	b, _ := json.Marshal(proto.ShipMerge{Number: number, Head: head, Repo: "o/kindle-web", Base: "main"})
	return proto.Act{RecID: proto.MergePrefix + pane, Text: string(b), Confirm: "y"}
}

// TestTheBoxMergesOnlyItsCommit, hostile: a push came between the console's
// box and the typed y. The commit in the box is the one that merges, or none.
func TestTheBoxMergesOnlyItsCommit(t *testing.T) {
	s, r := mergeTest(t)
	box := proto.Act{RecID: "ship:o/kindle-web#214", Which: "secondary", Confirm: "y", Text: "abc", Console: true}
	sh := readyShip("s1", 214)
	sh.Head, sh.Merge = "def", []string{"gh", "pr", "merge", "214", "--squash", "--match-head-commit", "def", "-R", "o/kindle-web"}
	reportShips(s, sh)
	if res := s.act(t.Context(), box); res.Err != "#214 changed since you looked. Look again, then merge." || len(r.argv) != 0 {
		t.Errorf("a push since the box: %q, ran %v", res.Err, r.argv)
	}
	box.Text = "def"
	if res := s.act(t.Context(), box); res.Err != "" || len(r.argv) != 1 {
		t.Errorf("the commit in the box: %q, ran %v", res.Err, r.argv)
	}
}

// TestMergeRefuses, hostile: each of these runs nothing.
func TestMergeRefuses(t *testing.T) {
	good := func() proto.Act { return mergeOfPR("%1", 214, "abc") }
	for name, c := range map[string]struct {
		before func(*testing.T, *Service)
		act    func(*Service) proto.Act
		device string
		want   string
	}{
		"a phone that was unpaired":       {before: func(t *testing.T, s *Service) { s.Home = t.TempDir() }, want: notPaired},
		"another device's id":             {device: "ba9876543210", want: notPaired},
		"no device":                       {device: "none", want: phoneOnlyPicks},
		"a session that was never listed": {act: func(*Service) proto.Act { a := good(); a.ID = "0123456789ab"; return a }, want: notOnList},
		"no confirm":                      {act: func(*Service) proto.Act { a := good(); a.Confirm = ""; return a }, want: "needs confirm"},
		"another number":                  {act: func(*Service) proto.Act { return mergeOfPR("%1", 219, "abc") }, want: "kindle-web merges #214 next. Open it again."},
		"another head":                    {act: func(*Service) proto.Act { return mergeOfPR("%1", 214, "abd") }, want: "#214 changed since you looked. Open it again, then merge."},
		"no head":                         {act: func(*Service) proto.Act { return mergeOfPR("%1", 214, "") }, want: "#214 changed since you looked. Open it again, then merge."},
		"a number with a flag":            {act: func(*Service) proto.Act { a := good(); a.Text = `{"number":"214 --admin","head":"abc"}`; return a }, want: "matchblox cannot read this merge"},
		"no body":                         {act: func(*Service) proto.Act { a := good(); a.Text = ""; return a }, want: "matchblox cannot read this merge"},
		"the second of its repository":    {act: func(*Service) proto.Act { return mergeOfPR("%2", 219, "abc") }, want: "Merges after kindle-web"},
		"a session of build-box":          {act: func(*Service) proto.Act { a := good(); a.Host, a.ID = "build-box", "x"; return a }, want: phoneOnThisMachine},
		"a push since": {before: func(_ *testing.T, s *Service) {
			sh := readyShip("s1", 214)
			sh.Head = "def"
			reportShips(s, sh, readyShip("s2", 219))
		}, want: "#214 changed since you looked. Open it again, then merge."},
		"another base since": {before: func(_ *testing.T, s *Service) {
			sh := readyShip("s1", 214)
			sh.Base = "production"
			reportShips(s, sh, readyShip("s2", 219))
		}, want: "#214 changed since you looked. Open it again, then merge."},
		"another repository": {act: func(*Service) proto.Act {
			a := good()
			a.Text = strings.Replace(a.Text, "kindle-web", "other", 1)
			return a
		}, want: "#214 changed since you looked. Open it again, then merge."},
		"only behind": {before: func(_ *testing.T, s *Service) {
			sh := readyShip("s1", 214)
			sh.CanMerge, sh.Merge, sh.OnlyBehind, sh.Kind, sh.Word = false, nil, true, ships.Stuck, "behind"
			reportShips(s, sh)
			drawForPhone(s)
		}, want: "#214 is behind its base. Update it first."},
		"in checks": {before: func(_ *testing.T, s *Service) {
			sh := readyShip("s1", 214)
			sh.CanMerge, sh.Merge, sh.Kind, sh.Word = false, nil, ships.Running, "ci 14/30"
			reportShips(s, sh)
			drawForPhone(s)
		}, want: "#214 cannot merge yet: ci 14/30"},
		"an old reading": {before: func(_ *testing.T, s *Service) {
			sh := readyShip("s1", 214)
			sh.Merge, sh.Kind, sh.Old = nil, ships.Unknown, time.Date(2026, 12, 29, 14, 33, 0, 0, time.Local)
			reportShips(s, sh)
		}, want: "GitHub was not read since 14:33. Try again in a minute."},
		"taken out of the queue": {before: func(_ *testing.T, s *Service) { queueAct(s, "%1", "off") }, want: "kindle-web is not in SHIP"},
		"it asks something now": {before: func(_ *testing.T, s *Service) {
			web := numbered("1", deadPID)
			web.Name, web.Permits, web.Reported = "kindle-web", true, true
			publishSessions(s, nil, web)
		}, want: "kindle-web is not in SHIP"},
		"another agent in the pane": {before: func(_ *testing.T, s *Service) {
			x := numbered("1", deadPID+7)
			x.SessionID = "s9"
			publishSessions(s, nil, x)
		}, act: func(s *Service) proto.Act {
			a := good()
			old := numbered("1", deadPID)
			a.ID = sample.PhoneID(old)
			return a
		}, want: sessionEnded},
	} {
		t.Run(name, func(t *testing.T) {
			s, r := mergeTest(t)
			if c.before != nil {
				c.before(t, s)
			}
			a := good()
			if c.act != nil {
				a = c.act(s)
			}
			device := map[string]string{"": pocketDevice, "none": ""}[c.device]
			if c.device != "" && c.device != "none" {
				device = c.device
			}
			if a.ID == "" {
				x, _ := s.sessionAt(strings.TrimPrefix(a.RecID, proto.MergePrefix))
				a.ID = sample.PhoneID(x)
			}
			res, _ := s.phoneListedAct(context.Background(), device, a)
			if res.Err != c.want {
				t.Errorf("%q, want %q", res.Err, c.want)
			}
			if got := r.all(); len(got) != 0 {
				t.Errorf("it ran %q", got)
			}
		})
	}
}

// TestOnlyAPhoneSendsAMerge: no other caller reaches the act, whatever it
// says: not an agent's pane, not a CLI, not the stoker.
func TestOnlyAPhoneSendsAMerge(t *testing.T) {
	s, r := mergeTest(t)
	for name, mod := range map[string]func(*proto.Act){
		"an agent's pane": func(a *proto.Act) { a.From, a.FromPlaced, a.FromKnown = "%2", true, true },
		"a CLI":           func(a *proto.Act) { a.FromPlaced, a.FromKnown = true, true },
		"a console":       func(a *proto.Act) { a.Console = true },
		"a made-up phone": func(a *proto.Act) { a.Phone, a.FromPlaced = pocketDevice, true },
	} {
		a := mergeOfPR("%1", 214, "abc")
		mod(&a)
		if res := s.act(context.Background(), a); res.Err == "" {
			t.Errorf("%s: the act ran", name)
		}
	}
	hands, handsRan := handsTest(t)
	if res := hands.act(context.Background(), fromStokerAct(proto.MergePrefix+"%1", "{}")); res.Err == "" || len(*handsRan) != 0 {
		t.Errorf("the stoker: %q", res.Err)
	}
	if got := r.all(); len(got) != 0 {
		t.Errorf("it ran %q", got)
	}
}

func TestAPhoneMergesTheFirst(t *testing.T) {
	s, r := mergeTest(t)
	kicked := 0
	s.ShipsSoon = func() { kicked++ }
	if err := listedAct(t, s, pocketDevice, mergeOfPR("%1", 214, "abc")); err != "" {
		t.Fatal(err)
	}
	want := []string{"gh", "pr", "merge", "214", "--squash", "--match-head-commit", "abc", "-R", "o/kindle-web"}
	if got := r.all(); len(got) != 1 || !slices.Equal(got[0], want) {
		t.Errorf("it ran %q, want %q once", got, want)
	}
	if kicked != 1 {
		t.Errorf("GitHub is asked again %d times, want once", kicked)
	}
	// Until GitHub is read again the row says so, and is not the first.
	if p := spotIn(s, "%1"); !p.Merging {
		t.Errorf("after the merge: %+v", p)
	}
	if err := listedAct(t, s, pocketDevice, mergeOfPR("%1", 214, "abc")); err != "#214 merges already" {
		t.Errorf("a second tap: %q", err)
	}
	// A report from the reading before the merge changes nothing.
	early := readyShip("s1", 214)
	early.Fetched = time.Now().Add(-time.Minute)
	reportShips(s, early, readyShip("s2", 219))
	if p := spotIn(s, "%1"); !p.Merging {
		t.Error("an older reading takes the mark away")
	}
	gone := readyShip("s1", 214)
	gone.Stage, gone.Kind, gone.Word, gone.CanMerge, gone.Merge, gone.Fetched = ships.StageMerged, ships.Running, "deploying", false, nil, time.Now().Add(time.Second)
	reportShips(s, gone, readyShip("s2", 219))
	if p := spotIn(s, "%1"); p.Merging || !p.Going {
		t.Errorf("read again: %+v", p)
	}
	drawForPhone(s)
	if err := listedAct(t, s, pocketDevice, mergeOfPR("%2", 219, "abc")); err != "" {
		t.Errorf("the next one of the repository: %q", err)
	}
}

// TestTwoTapsMergeOnce: the second act comes while gh still runs.
func TestTwoTapsMergeOnce(t *testing.T) {
	s, _ := mergeTest(t)
	started, finish, runs := make(chan struct{}), make(chan struct{}), 0
	s.Actions.Run = func([]string) error { runs++; close(started); <-finish; return nil }
	first := make(chan string, 1)
	a := mergeOfPR("%1", 214, "abc")
	x, _ := s.sessionAt("%1")
	a.ID = sample.PhoneID(x)
	go func() { res, _ := s.phoneListedAct(context.Background(), pocketDevice, a); first <- res.Err }()
	<-started
	if res, _ := s.phoneListedAct(context.Background(), pocketDevice, a); res.Err != "#214 merges already" {
		t.Errorf("the second tap: %q", res.Err)
	}
	close(finish)
	if err := <-first; err != "" || runs != 1 {
		t.Errorf("the first: %q, %d runs", err, runs)
	}
}

func TestGitHubsRefusalIsShown(t *testing.T) {
	s, _ := mergeTest(t)
	s.Actions.Run = func([]string) error {
		return errors.New("exit status 1: Base branch was modified. Review and try the merge again.")
	}
	err := listedAct(t, s, pocketDevice, mergeOfPR("%1", 214, "abc"))
	if !strings.Contains(err, "Base branch was modified") || strings.Contains(err, "--squash") {
		t.Errorf("%q", err)
	}
	// A refusal leaves the row as it was: the person can try again.
	if p := spotIn(s, "%1"); p.Merging || p.State != mergeq.In || !p.Can {
		t.Errorf("after a refusal: %+v", p)
	}
	r := &ran{}
	s.Actions.Run = r.run
	if err := listedAct(t, s, pocketDevice, mergeOfPR("%1", 214, "abc")); err != "" || len(r.all()) != 1 {
		t.Errorf("again: %q, ran %q", err, r.all())
	}
}

// TestAMergeEndsWithoutItsPhone: the phone loses its connection after the
// check. The merge ends as it would, and the log says so.
func TestAMergeEndsWithoutItsPhone(t *testing.T) {
	s, _ := mergeTest(t)
	log := &syncBuffer{}
	s.reviewLog = log
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	sh := readyShip("s1", 214)
	sh.Merge = []string{"sh", "-c", `: >"$0/started"; while [ ! -e "$0/go" ]; do sleep 0.01; done; : >"$0/merged"`, dir}
	reportShips(s, sh)
	s.Actions.Run = nil // a program that runs, as gh does
	ctx, cancel := context.WithCancel(context.Background())
	a := mergeOfPR("%1", 214, "abc")
	x, _ := s.sessionAt("%1")
	a.ID = sample.PhoneID(x)
	done := make(chan string, 1)
	go func() { res, _ := s.phoneListedAct(ctx, pocketDevice, a); done <- res.Err }()
	for {
		if _, err := os.Stat(at("started")); err == nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel() // the phone is gone
	if err := os.WriteFile(at("go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != "" {
		t.Errorf("%q", err)
	}
	if _, err := os.Stat(at("merged")); err != nil {
		t.Error("the merge stopped with its phone")
	}
	if got := log.String(); !strings.Contains(got, "merge: o/kindle-web#214 at abc: merged, from a phone") {
		t.Errorf("the log: %q", got)
	}
}

// TestALostGitHubAnswerIsNotARefusal: gh was cut off, and the merge may have
// run. The phone is not told that nothing merged, and GitHub is read again.
func TestALostGitHubAnswerIsNotARefusal(t *testing.T) {
	for lost, want := range map[string]string{
		"signal: killed": "No answer from GitHub. Check #214 before you try again.",
		"exit status 1: Post https://api.github.com/graphql: read tcp: connection reset by peer": "No answer from GitHub. Check #214 before you try again.",
		"exit status 1: GraphQL: Base branch was modified. Review and try the merge again.":      "exit status 1: GraphQL: Base branch was modified. Review and try the merge again.",
	} {
		s, _ := mergeTest(t)
		s.Actions.Run = func([]string) error { return errors.New(lost) }
		if err := listedAct(t, s, pocketDevice, mergeOfPR("%1", 214, "abc")); err != want {
			t.Errorf("%s: %q", lost, err)
		}
		if len(s.shipsNow) != 1 {
			t.Errorf("%s: GitHub is not read again", lost)
		}
	}
}

// TestAQueuedMergeIsNotMerged: gh ends well when GitHub only queued it.
func TestAQueuedMergeIsNotMerged(t *testing.T) {
	s, r := mergeTest(t)
	sh := readyShip("s1", 214)
	sh.Queues = true
	reportShips(s, sh, readyShip("s2", 219))
	if err := listedAct(t, s, pocketDevice, mergeOfPR("%1", 214, "abc")); err != "In GitHub's queue: #214 merges there." || len(r.all()) != 1 {
		t.Errorf("%q, ran %v", err, r.all())
	}
}
