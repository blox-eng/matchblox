package service

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/blox-eng/matchblox/internal/config"
	"github.com/blox-eng/matchblox/internal/doors"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/stoker"
	"github.com/blox-eng/matchblox/internal/update"
)

type fakeUpdates struct {
	mu      sync.Mutex
	latest  string
	err     error
	calls   int
	managed string
	// Install: the tags it was asked for, what it answers, and, when
	// gate is set, it says it began on began and waits for gate.
	installs   []string
	proven     []bool // per install: did the caller need a checked provenance
	proof      update.Proof
	installErr error
	began      chan struct{}
	gate       chan struct{}
}

func (f *fakeUpdates) Latest() (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.latest, f.err
}

func (f *fakeUpdates) Install(tag string) (update.Proof, error) { return f.install(tag, false) }

func (f *fakeUpdates) InstallProven(tag string) (update.Proof, error) { return f.install(tag, true) }

func (f *fakeUpdates) install(tag string, proven bool) (update.Proof, error) {
	f.mu.Lock()
	f.installs = append(f.installs, tag)
	f.proven = append(f.proven, proven)
	began, gate := f.began, f.gate
	f.mu.Unlock()
	if gate != nil {
		began <- struct{}{}
		<-gate
	}
	return f.proof, f.installErr
}

func (f *fakeUpdates) Managed() string { return f.managed }

func (f *fakeUpdates) installed() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.installs)
}

func (f *fakeUpdates) set(latest string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.latest, f.err = latest, err
}

func (f *fakeUpdates) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type fakeClock struct {
	mu sync.Mutex
	at time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *fakeClock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

var updateT0 = time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC)

func updateTest(t *testing.T, current, mode, path string) (*Service, *fakeUpdates, *fakeClock) {
	t.Helper()
	s := newTest(t, time.Hour)
	src := &fakeUpdates{latest: "v0.43.0", proof: update.Proof{Checksum: true, Provenance: true}}
	clk := &fakeClock{at: updateT0}
	s.Binary, s.UpdateMode, s.UpdatePath = current, mode, path
	s.Update, s.Now = src, clk.now
	return s, src, clk
}

// startUpdates runs the update loop on ticks the test sends; tick returns
// once the loop took it, so the tick before it is fully handled.
func startUpdates(t *testing.T, s *Service) (tick func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	ticks := make(chan time.Time)
	s.updateTicks = ticks
	s.loadUpdate()
	done := make(chan struct{})
	go func() { s.updateLoop(ctx); close(done) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(waitLimit):
			t.Errorf("the update loop did not stop in %v", waitLimit)
		}
	})
	return func() {
		for range 2 {
			select {
			case ticks <- time.Time{}:
			case <-done:
				return
			}
		}
	}
}

func updateView(s *Service) *state.UpdateView { return s.State().Update }

func TestUpdateOffMakesNoRequest(t *testing.T) {
	s, src, clk := updateTest(t, "v0.42.0", config.UpdateOff, filepath.Join(t.TempDir(), "update.json"))
	tick := startUpdates(t, s)
	for range 3 {
		tick()
		clk.add(25 * time.Hour)
	}
	tick()
	if n := src.count(); n != 0 {
		t.Fatalf("Latest calls %d, want 0", n)
	}
	if v := updateView(s); v == nil || *v != (state.UpdateView{Mode: "off", Current: "v0.42.0"}) {
		t.Fatalf("view %+v", v)
	}
}

func TestUpdateCheckAtStartAndDaily(t *testing.T) {
	s, src, clk := updateTest(t, "v0.42.0", config.UpdateOffer, filepath.Join(t.TempDir(), "update.json"))
	tick := startUpdates(t, s)
	tick()
	if n := src.count(); n != 1 {
		t.Fatalf("calls at start %d, want 1", n)
	}
	clk.add(23 * time.Hour)
	tick()
	if n := src.count(); n != 1 {
		t.Fatalf("calls after 23h %d, want 1", n)
	}
	clk.add(time.Hour)
	tick()
	if n := src.count(); n != 2 {
		t.Fatalf("calls after 24h %d, want 2", n)
	}
	if v := updateView(s); v.Mode != "offer" || !v.CheckedAt.Equal(updateT0.Add(24*time.Hour)) {
		t.Fatalf("view %+v", v)
	}
}

func TestUpdateViewNamesANewerRelease(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update.json")
	s, src, clk := updateTest(t, "v0.42.0", config.UpdateOffer, path)
	s.loadUpdate()
	s.checkUpdate(clk.now())
	v := updateView(s)
	if v.Latest != "v0.43.0" || !v.FirstSeen.Equal(updateT0) || v.Current != "v0.42.0" {
		t.Fatalf("first view %+v", v)
	}
	if tag, ok := s.newer(); !ok || tag != "v0.43.0" {
		t.Fatalf("newer %q %v", tag, ok)
	}
	clk.add(24 * time.Hour)
	s.checkUpdate(clk.now())
	if v := updateView(s); !v.FirstSeen.Equal(updateT0) {
		t.Fatalf("first seen moved on a second check: %v", v.FirstSeen)
	}

	again, _, _ := updateTest(t, "v0.42.0", config.UpdateOffer, path)
	again.loadUpdate()
	if v := updateView(again); v.Latest != "v0.43.0" || !v.FirstSeen.Equal(updateT0) {
		t.Fatalf("view after a restart, before a check %+v", v)
	}
	again.checkUpdate(updateT0.Add(48 * time.Hour))
	if v := updateView(again); !v.FirstSeen.Equal(updateT0) {
		t.Fatalf("first seen moved after a restart: %v", v.FirstSeen)
	}

	src.set("v0.44.0", nil)
	s.checkUpdate(updateT0.Add(72 * time.Hour))
	if v := updateView(s); v.Latest != "v0.44.0" || !v.FirstSeen.Equal(updateT0) {
		t.Fatalf("a newer latest moved the first sight of falling behind: %+v", v)
	}
	if f := state.ReadUpdate(path); f.Latest != "v0.44.0" || !f.FirstSeen.Equal(updateT0) {
		t.Fatalf("update.json %+v", f)
	}
}

func TestUpdateCheckFailureIsSaid(t *testing.T) {
	s, src, clk := updateTest(t, "v0.42.0", config.UpdateOffer, filepath.Join(t.TempDir(), "update.json"))
	tick := startUpdates(t, s)
	tick()
	src.set("", errors.New("could not reach GitHub to find the latest release: no route to host"))
	clk.add(24 * time.Hour)
	tick()
	v := updateView(s)
	if v.Err != "could not reach GitHub to find the latest release: no route to host" {
		t.Fatalf("err %q", v.Err)
	}
	if v.Latest != "v0.43.0" || !v.CheckedAt.Equal(updateT0.Add(24*time.Hour)) {
		t.Fatalf("view after a failure %+v", v)
	}
	clk.add(23 * time.Hour)
	tick()
	if n := src.count(); n != 2 {
		t.Fatalf("calls before a period after the failure %d, want 2", n)
	}
	src.set("v0.43.0", nil)
	clk.add(time.Hour)
	tick()
	if n := src.count(); n != 3 {
		t.Fatalf("calls a period after the failure %d, want 3", n)
	}
	if v := updateView(s); v.Err != "" {
		t.Fatalf("err kept after a good check: %q", v.Err)
	}
}

func TestNoOfferForSameOlderOrPrerelease(t *testing.T) {
	for _, latest := range []string{"v0.42.0", "v0.41.0", "v0.43.0-rc.1"} {
		s, src, clk := updateTest(t, "v0.42.0", config.UpdateOffer, filepath.Join(t.TempDir(), "update.json"))
		src.set(latest, nil)
		s.loadUpdate()
		s.checkUpdate(clk.now())
		if tag, ok := s.newer(); ok {
			t.Errorf("latest %s: newer %q", latest, tag)
		}
	}
}

func TestDevBuildMakesNoRequest(t *testing.T) {
	for _, current := range []string{"dev", "v0.42.1-0.20261112093000-f15b80c1abcd"} {
		t.Run(current, func(t *testing.T) {
			s, src, clk := updateTest(t, current, config.UpdateAuto, filepath.Join(t.TempDir(), "update.json"))
			tick := startUpdates(t, s)
			tick()
			clk.add(25 * time.Hour)
			tick()
			if n := src.count(); n != 0 {
				t.Fatalf("Latest calls %d, want 0", n)
			}
			if v := updateView(s); v != nil {
				t.Fatalf("a build that is not a release sent a view %+v", v)
			}
		})
	}
}

func TestEmptyOrBadLatestIsAFailedLook(t *testing.T) {
	for _, bad := range []string{"", "nightly"} {
		path := filepath.Join(t.TempDir(), "update.json")
		s, src, clk := updateTest(t, "v0.42.0", config.UpdateOffer, path)
		s.loadUpdate()
		s.checkUpdate(clk.now())
		src.set(bad, nil)
		s.checkUpdate(clk.now().Add(24 * time.Hour))
		v := updateView(s)
		if v.Err == "" || v.Latest != "v0.43.0" || !v.FirstSeen.Equal(updateT0) {
			t.Errorf("latest %q: view %+v", bad, v)
		}
		if f := state.ReadUpdate(path); f.Latest != "v0.43.0" || !f.FirstSeen.Equal(updateT0) {
			t.Errorf("latest %q: update.json %+v", bad, f)
		}
	}
}

// offerTest is a service on v0.42.0 that found v0.43.0.
func offerTest(t *testing.T, mode string) (*Service, *fakeUpdates, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "update.json")
	s, src, clk := updateTest(t, "v0.42.0", mode, path)
	s.loadUpdate()
	if mode != config.UpdateOff {
		s.checkUpdate(clk.now())
	}
	return s, src, path
}

// isOut is the why of the offer of v0.43.0 on v0.42.0.
const isOut = "matchblox v0.43.0 is out. This machine runs v0.42.0."

func updateDoorOf(s *Service) (doors.Door, bool) {
	for _, d := range s.doors() {
		if d.ID == doors.Update {
			return d, true
		}
	}
	return doors.Door{}, false
}

func updateAct(s *Service, which, confirm, text string) proto.Result {
	return s.act(context.Background(), proto.Act{RecID: "door:" + doors.Update, Which: which, Confirm: confirm, Text: text, Console: true})
}

func TestUpdateDoorShowsForANewerRelease(t *testing.T) {
	s, _, _ := offerTest(t, config.UpdateOffer)
	exe := filepath.Join(t.TempDir(), "matchblox")
	s.Exe = exe
	d, ok := updateDoorOf(s)
	if !ok {
		t.Fatalf("no update door in %+v", s.doors())
	}
	if d.Title != "Update to v0.43.0" || d.Why != isOut || d.Sum != "v0.43.0" || d.Problem != "" {
		t.Fatalf("door %+v", d)
	}
	for _, want := range []string{"matchblox v0.42.0 → v0.43.0 (", "checksum", "provenance", "\n  replaces\n    " + exe} {
		if !strings.Contains(d.Preview, want) {
			t.Errorf("preview lacks %q:\n%s", want, d.Preview)
		}
	}
	if st := s.State(); !slices.ContainsFunc(st.Doors, func(d doors.Door) bool { return d.ID == doors.Update }) {
		t.Fatalf("the update view changed but the state has no update door: %+v", st.Doors)
	}
}

func TestUpdateDoorAbsentWhenUpToDate(t *testing.T) {
	s, src, clk := updateTest(t, "v0.42.0", config.UpdateOffer, filepath.Join(t.TempDir(), "update.json"))
	src.set("v0.42.0", nil)
	s.loadUpdate()
	s.checkUpdate(clk.now())
	if d, ok := updateDoorOf(s); ok {
		t.Fatalf("door on the latest release: %+v", d)
	}
}

func TestUpdateDoorAbsentWhenOff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update.json")
	if err := state.WriteUpdate(path, state.UpdateFile{Latest: "v0.43.0", FirstSeen: updateT0}); err != nil {
		t.Fatal(err)
	}
	s, _, _ := updateTest(t, "v0.42.0", config.UpdateOff, path)
	s.loadUpdate()
	if d, ok := updateDoorOf(s); ok {
		t.Fatalf("door under mode off: %+v", d)
	}
}

func TestUpdateDoorClosedForThisReleaseOnly(t *testing.T) {
	s, src, path := offerTest(t, config.UpdateOffer)
	if r := updateAct(s, "secondary", "y", "v0.43.0"); r.Err != "" {
		t.Fatalf("close: %+v", r)
	}
	if d, ok := updateDoorOf(s); ok {
		t.Fatalf("door after a close: %+v", d)
	}
	if f := state.ReadUpdate(path); f.Closed != "v0.43.0" {
		t.Fatalf("update.json %+v", f)
	}
	again, _, _ := updateTest(t, "v0.42.0", config.UpdateOffer, path)
	again.loadUpdate()
	if d, ok := updateDoorOf(again); ok {
		t.Fatalf("door after a close and a restart: %+v", d)
	}
	src.set("v0.44.0", nil)
	s.checkUpdate(updateT0.Add(24 * time.Hour))
	if d, ok := updateDoorOf(s); !ok || d.Sum != "v0.44.0" {
		t.Fatalf("no door for the next release: %+v %v", d, ok)
	}
	// Within the act's dedupe window: a close of another release is a new close.
	if r := updateAct(s, "secondary", "y", "v0.44.0"); r.Err != "" || len(r.Skipped) > 0 {
		t.Fatalf("close of the next release: %+v", r)
	}
	if f := state.ReadUpdate(path); f.Closed != "v0.44.0" {
		t.Fatalf("update.json after the second close %+v", f)
	}
}

func TestUpdateCloseRefusesAStaleTag(t *testing.T) {
	s, src, path := offerTest(t, config.UpdateOffer)
	src.set("v0.44.0", nil)
	s.checkUpdate(updateT0.Add(24 * time.Hour))
	if r := updateAct(s, "secondary", "y", "v0.43.0"); r.Err != "a newer release came out: look again" {
		t.Fatalf("result %+v", r)
	}
	if d, ok := updateDoorOf(s); !ok || d.Sum != "v0.44.0" {
		t.Fatalf("a stale close closed the newer release: %+v %v", d, ok)
	}
	if f := state.ReadUpdate(path); f.Closed != "" {
		t.Fatalf("update.json %+v", f)
	}
}

func TestUpdateActNeedsATypedY(t *testing.T) {
	s, src, _ := offerTest(t, config.UpdateOffer)
	for _, which := range []string{"primary", "secondary"} {
		if r := updateAct(s, which, "", "v0.43.0"); r.Err == "" {
			t.Fatalf("%s without a typed y: %+v", which, r)
		}
	}
	if n := len(src.installed()); n != 0 {
		t.Fatalf("installs without a typed y: %d", n)
	}
	if _, ok := updateDoorOf(s); !ok {
		t.Fatal("a close without a typed y closed the door")
	}
}

func TestUpdateActInstallsTheTagTheDoorShowed(t *testing.T) {
	s, src, path := offerTest(t, config.UpdateOffer)
	src.proof = update.Proof{Checksum: true, Provenance: true}
	d, _ := updateDoorOf(s)
	r := updateAct(s, "primary", "y", d.Sum)
	if r.Err != "" || len(r.Ran) != 1 || !slices.Equal(r.Ran[0], []string{"install", "v0.43.0"}) {
		t.Fatalf("result %+v", r)
	}
	if got := src.installed(); !slices.Equal(got, []string{"v0.43.0"}) {
		t.Fatalf("installed %v", got)
	}
	want := state.UpdateRecord{From: "v0.42.0", To: "v0.43.0", At: updateT0, Checksum: true, Provenance: true}
	if v := updateView(s); v.Last == nil || *v.Last != want {
		t.Fatalf("view last %+v", v.Last)
	}
	if f := state.ReadUpdate(path); f.Last == nil || *f.Last != want {
		t.Fatalf("update.json last %+v", f.Last)
	}
	if d, ok := updateDoorOf(s); ok {
		t.Fatalf("the door lingers after a good install: %+v", d)
	}
}

func TestASkippedUpdateActRunsAgainAtOnce(t *testing.T) {
	s, src, _ := offerTest(t, config.UpdateOffer)
	gate := make(chan struct{})
	src.began, src.gate = make(chan struct{}), gate
	first := make(chan proto.Result)
	go func() { first <- s.installUpdate("v0.43.0") }()
	<-src.began
	if r := updateAct(s, "primary", "y", "v0.43.0"); !slices.Equal(r.Skipped, []string{"already updating"}) {
		t.Fatalf("act while an install runs: %+v", r)
	}
	src.mu.Lock()
	src.gate, src.installErr = nil, errors.New("could not download matchblox-linux-amd64 v0.43.0: GitHub answered 502. Nothing was changed")
	src.mu.Unlock()
	close(gate)
	<-first
	r := updateAct(s, "primary", "y", "v0.43.0")
	if len(r.Skipped) > 0 || len(src.installed()) != 2 {
		t.Fatalf("the retry did not run: %+v, installs %v", r, src.installed())
	}
}

func TestUpdateActRefusesAStaleTag(t *testing.T) {
	s, src, _ := offerTest(t, config.UpdateOffer)
	src.set("v0.44.0", nil)
	s.checkUpdate(updateT0.Add(24 * time.Hour))
	r := updateAct(s, "primary", "y", "v0.43.0")
	if r.Err != "a newer release came out: look again" {
		t.Fatalf("result %+v", r)
	}
	if n := len(src.installed()); n != 0 {
		t.Fatalf("installs of a stale tag: %d", n)
	}
}

func TestUpdateInstallFailureKeepsTheOffer(t *testing.T) {
	s, src, path := offerTest(t, config.UpdateOffer)
	var stopped error
	s.mu.Lock()
	s.stop = func(err error) { stopped = err }
	s.mu.Unlock()
	src.installErr = errors.New("checksum mismatch for matchblox-linux-amd64. Nothing was changed")
	r := updateAct(s, "primary", "y", "v0.43.0")
	if !strings.Contains(r.Err, "checksum mismatch") {
		t.Fatalf("result %+v", r)
	}
	if _, ok := updateDoorOf(s); !ok {
		t.Fatal("the door went after a failed install")
	}
	if v := updateView(s); v.Last == nil || !strings.Contains(v.Last.Err, "checksum mismatch") || v.Last.To != "v0.43.0" {
		t.Fatalf("view last %+v", v.Last)
	}
	if f := state.ReadUpdate(path); f.Last == nil || f.Last.Err == "" {
		t.Fatalf("update.json last %+v", f.Last)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if stopped != nil {
		t.Fatalf("a failed install stopped the service: %v", stopped)
	}
}

func TestTwoUpdateActsRunOneInstall(t *testing.T) {
	s, src, _ := offerTest(t, config.UpdateOffer)
	src.began, src.gate = make(chan struct{}), make(chan struct{})
	first := make(chan proto.Result)
	go func() { first <- s.installUpdate("v0.43.0") }()
	<-src.began
	if r := s.installUpdate("v0.43.0"); !slices.Equal(r.Skipped, []string{"already updating"}) {
		t.Fatalf("second while the first runs: %+v", r)
	}
	close(src.gate)
	if r := <-first; r.Err != "" {
		t.Fatalf("first %+v", r)
	}
	if n := len(src.installed()); n != 1 {
		t.Fatalf("Install calls %d, want 1", n)
	}
}

func TestManagedInstallOffersTheManagersCommand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update.json")
	s, src, clk := updateTest(t, "v0.42.0", config.UpdateOffer, path)
	src.managed = "brew upgrade matchblox"
	s.loadUpdate()
	s.checkUpdate(clk.now())
	d, ok := updateDoorOf(s)
	if !ok {
		t.Fatal("no door for a managed install")
	}
	if d.Preview != "brew upgrade matchblox" || d.Problem != "Homebrew installed matchblox. Update it with Homebrew." {
		t.Fatalf("door %+v", d)
	}
	if r := updateAct(s, "primary", "y", d.Sum); r.Err == "" {
		t.Fatalf("a managed install took a primary: %+v", r)
	}
	if r := s.installUpdate("v0.43.0"); r.Err == "" {
		t.Fatalf("installUpdate replaced a managed install: %+v", r)
	}
	if n := len(src.installed()); n != 0 {
		t.Fatalf("Install calls %d, want 0", n)
	}
}

func hostUpdateAct(s *Service, confirm string) proto.Result {
	return s.act(context.Background(), proto.Act{RecID: proto.HostUpdateAct, Confirm: confirm, Console: true})
}

// A key press on a host's row is the person's consent: the act looks for
// the release then, under mode off too, and keeps nothing that makes the
// service look again.
func TestHostUpdateActLooksEvenWhenOff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update.json")
	s, src, _ := updateTest(t, "v0.42.0", config.UpdateOff, path)
	s.loadUpdate()
	r := hostUpdateAct(s, "y")
	if r.Err != "" || len(r.Ran) != 1 || !slices.Equal(r.Ran[0], []string{"install", "v0.43.0"}) {
		t.Fatalf("result %+v", r)
	}
	if n := src.count(); n != 1 {
		t.Fatalf("Latest calls %d, want 1", n)
	}
	if got := src.installed(); !slices.Equal(got, []string{"v0.43.0"}) {
		t.Fatalf("installed %v", got)
	}
	if f := state.ReadUpdate(path); f.Latest != "" {
		t.Fatalf("mode off kept the release it found: %+v", f)
	}
	if v := updateView(s); v == nil || v.Mode != config.UpdateOff || v.Current != "v0.42.0" || v.Latest != "" {
		t.Fatalf("view %+v", v)
	}
}

func TestHostUpdateActLooksAndKeepsWhatItFound(t *testing.T) {
	s, src, _ := updateTest(t, "v0.42.0", config.UpdateOffer, filepath.Join(t.TempDir(), "update.json"))
	s.loadUpdate()
	src.set("v0.44.0", nil)
	if r := hostUpdateAct(s, "y"); r.Err != "" || !slices.Equal(src.installed(), []string{"v0.44.0"}) {
		t.Fatalf("result %+v, installed %v", r, src.installed())
	}
	if v := updateView(s); v.Mode != config.UpdateOffer || v.Current != "v0.42.0" || v.Latest != "v0.44.0" {
		t.Fatalf("view %+v", v)
	}
}

func TestHostUpdateActSaysWhenUpToDate(t *testing.T) {
	s, src, _ := updateTest(t, "v0.43.0", config.UpdateOffer, filepath.Join(t.TempDir(), "update.json"))
	s.loadUpdate()
	for range 2 { // nothing ran: the second press looks again
		if r := hostUpdateAct(s, "y"); r.Err != "" || !slices.Equal(r.Skipped, []string{"v0.43.0 is the latest release"}) {
			t.Fatalf("result %+v", r)
		}
	}
	if n, got := src.count(), src.installed(); n != 2 || len(got) != 0 {
		t.Fatalf("Latest calls %d, installs %v", n, got)
	}
	src.set("", errors.New("GitHub answered 502"))
	if r := hostUpdateAct(s, "y"); !strings.Contains(r.Err, "502") {
		t.Fatalf("a failed look: %+v", r)
	}
}

func TestHostUpdateActNeedsATypedY(t *testing.T) {
	s, src, _ := updateTest(t, "v0.42.0", config.UpdateOff, filepath.Join(t.TempDir(), "update.json"))
	s.loadUpdate()
	if r := hostUpdateAct(s, ""); r.Err != "needs a typed y" {
		t.Fatalf("without a typed y: %+v", r)
	}
	cli := s.act(context.Background(), proto.Act{RecID: proto.HostUpdateAct, Confirm: "y"})
	if cli.Err != "only you do this, at the console" {
		t.Fatalf("from no console: %+v", cli)
	}
	if n, got := src.count(), src.installed(); n != 0 || len(got) != 0 {
		t.Fatalf("Latest calls %d, installs %v", n, got)
	}
}

// autoTest is a service on v0.42.0 under mode, which first saw v0.43.0
// seen before now.
func autoTest(t *testing.T, mode string, seen time.Duration) (*Service, *fakeUpdates, *fakeClock, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "update.json")
	if err := state.WriteUpdate(path, state.UpdateFile{Latest: "v0.43.0", FirstSeen: updateT0.Add(-seen)}); err != nil {
		t.Fatal(err)
	}
	s, src, clk := updateTest(t, "v0.42.0", mode, path)
	return s, src, clk, path
}

func TestAutoWaitsADayFromFirstSeen(t *testing.T) {
	s, src, clk, _ := autoTest(t, config.UpdateAuto, 0)
	tick := startUpdates(t, s)
	tick()
	clk.add(23 * time.Hour)
	tick()
	if got := src.installed(); len(got) != 0 {
		t.Fatalf("installs after 23h %v", got)
	}
	clk.add(time.Hour)
	tick()
	if got := src.installed(); !slices.Equal(got, []string{"v0.43.0"}) {
		t.Fatalf("installs after 24h %v", got)
	}
}

// A release each day must not hold auto back: the day counts from when
// this machine first fell behind, and the newest release is the one it
// installs.
func TestAutoInstallsTheNewestWhenReleasesComeDaily(t *testing.T) {
	s, src, clk, _ := autoTest(t, config.UpdateAuto, 0)
	tick := startUpdates(t, s)
	tick()
	clk.add(12 * time.Hour)
	src.set("v0.44.0", nil)
	tick()
	clk.add(12 * time.Hour)
	tick()
	if got := src.installed(); !slices.Equal(got, []string{"v0.44.0"}) {
		t.Fatalf("installs a day after falling behind %v, want [v0.44.0]", got)
	}
}

// A release newer than the one seen keeps the day of the first sight.
func TestANewerReleaseKeepsTheFirstSight(t *testing.T) {
	s, src, clk, path := autoTest(t, config.UpdateAuto, 0)
	s.loadUpdate()
	s.checkUpdate(clk.now())
	clk.add(24 * time.Hour)
	src.set("v0.44.0", nil)
	s.checkUpdate(clk.now())
	if f := state.ReadUpdate(path); f.Latest != "v0.44.0" || !f.FirstSeen.Equal(updateT0) {
		t.Fatalf("update.json %+v, want latest v0.44.0 first seen %v", f, updateT0)
	}

	// Caught up, the next release starts a new day.
	s.Binary = "v0.44.0"
	clk.add(time.Hour)
	src.set("v0.45.0", nil)
	s.checkUpdate(clk.now())
	if f := state.ReadUpdate(path); f.Latest != "v0.45.0" || !f.FirstSeen.Equal(clk.now()) {
		t.Fatalf("update.json after catching up %+v, want first seen %v", f, clk.now())
	}
}

// autoWaits checks that a due install waits while busy holds, makes no
// request on the wakes it waits, and runs at the first wake after.
func autoWaits(t *testing.T, busy func(s *Service, on bool)) {
	t.Helper()
	s, src, clk, _ := autoTest(t, config.UpdateAuto, 25*time.Hour)
	busy(s, true)
	tick := startUpdates(t, s)
	tick()
	for range 3 {
		clk.add(10 * time.Minute)
		tick()
	}
	if n, got := src.count(), src.installed(); n != 1 || len(got) != 0 {
		t.Fatalf("while busy: Latest calls %d, installs %v", n, got)
	}
	busy(s, false)
	clk.add(time.Minute)
	tick()
	if n, got := src.count(), src.installed(); n != 1 || !slices.Equal(got, []string{"v0.43.0"}) {
		t.Fatalf("once idle: Latest calls %d, installs %v", n, got)
	}
}

func TestAutoWaitsForAStokerRun(t *testing.T) {
	t.Run("host", func(t *testing.T) {
		autoWaits(t, func(s *Service, on bool) {
			s.mu.Lock()
			s.cur.Stoker = &stoker.View{Mode: stoker.Mode{On: on}}
			s.mu.Unlock()
		})
	})
	t.Run("chain", func(t *testing.T) {
		autoWaits(t, func(s *Service, on bool) {
			s.mu.Lock()
			s.cur.Stokers = []state.ChainStoker{{ID: "c1", View: stoker.View{}}, {ID: "c2", View: stoker.View{Mode: stoker.Mode{On: on}}}}
			s.mu.Unlock()
		})
	})
}

func TestAutoWaitsForAClone(t *testing.T) {
	autoWaits(t, func(s *Service, on bool) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if on {
			s.clones = map[string]*cloneJob{"/work/api-auth": {c: proto.Clone{Target: "/work/api-auth", Pct: 40}}}
			return
		}
		s.clones["/work/api-auth"].end = s.now() // ended, still listed
	})
}

func TestOfferModeNeverInstallsByItself(t *testing.T) {
	s, src, clk, _ := autoTest(t, config.UpdateOffer, 25*time.Hour)
	tick := startUpdates(t, s)
	for range 3 {
		tick()
		clk.add(24 * time.Hour)
	}
	if got := src.installed(); len(got) != 0 {
		t.Fatalf("installs %v", got)
	}
}

func TestAutoLeavesAManagedInstall(t *testing.T) {
	s, src, clk, path := autoTest(t, config.UpdateAuto, 25*time.Hour)
	src.managed = "brew upgrade matchblox"
	tick := startUpdates(t, s)
	tick()
	clk.add(24 * time.Hour)
	tick()
	if got := src.installed(); len(got) != 0 {
		t.Fatalf("installs %v", got)
	}
	if f := state.ReadUpdate(path); f.Last != nil {
		t.Fatalf("a record of an install that did not run: %+v", f.Last)
	}
}

func TestAutoInstallsAReleaseWhoseOfferIsClosed(t *testing.T) {
	s, src, clk, _ := autoTest(t, config.UpdateAuto, 23*time.Hour)
	tick := startUpdates(t, s)
	tick()
	if r := updateAct(s, "secondary", "y", "v0.43.0"); r.Err != "" {
		t.Fatalf("close %+v", r)
	}
	clk.add(time.Hour)
	tick()
	if got := src.installed(); !slices.Equal(got, []string{"v0.43.0"}) {
		t.Fatalf("installs %v", got)
	}
}

func TestAutoRecordsItsProofAndSurvivesTheRestart(t *testing.T) {
	s, src, _, path := autoTest(t, config.UpdateAuto, 25*time.Hour)
	src.proof = update.Proof{Checksum: true}
	tick := startUpdates(t, s)
	tick()
	if got := src.installed(); len(got) != 1 {
		t.Fatalf("installs %v", got)
	}
	again, _, _ := updateTest(t, "v0.43.0", config.UpdateAuto, path)
	again.loadUpdate()
	want := state.UpdateRecord{From: "v0.42.0", To: "v0.43.0", At: updateT0, Checksum: true}
	if v := updateView(again); v.Last == nil || *v.Last != want {
		t.Fatalf("the new service sends %+v, want %+v", v.Last, want)
	}
}

// Auto has no person there, so it installs only a build whose provenance it
// checked (#394). A person's install keeps the checks of `matchblox update`.
func TestOnlyAutoNeedsACheckedProvenance(t *testing.T) {
	s, src, _, _ := autoTest(t, config.UpdateAuto, 25*time.Hour)
	tick := startUpdates(t, s)
	tick()
	p, src2, _ := offerTest(t, config.UpdateOffer)
	if r := p.installUpdate("v0.43.0"); r.Err != "" {
		t.Fatalf("a person's install: %+v", r)
	}
	src.mu.Lock()
	auto := slices.Clone(src.proven)
	src.mu.Unlock()
	src2.mu.Lock()
	person := slices.Clone(src2.proven)
	src2.mu.Unlock()
	if !slices.Equal(auto, []bool{true}) || !slices.Equal(person, []bool{false}) {
		t.Fatalf("auto asked %v, a person asked %v", auto, person)
	}
}

func TestAutoFailureIsSaidAndTriedTheNextDay(t *testing.T) {
	s, src, clk, _ := autoTest(t, config.UpdateAuto, 25*time.Hour)
	src.installErr = errors.New("the checksum of matchblox_0.43.0_linux_amd64.tar.gz does not match")
	tick := startUpdates(t, s)
	tick()
	if v := updateView(s); v.Last == nil || v.Last.To != "v0.43.0" || !strings.Contains(v.Last.Err, "checksum") {
		t.Fatalf("the failure is not said: %+v", v.Last)
	}
	if _, ok := updateDoorOf(s); !ok {
		t.Fatal("a failed install closed the offer")
	}
	for _, d := range []time.Duration{time.Minute, 10 * time.Minute, 23 * time.Hour} {
		clk.add(d)
		tick()
	}
	if got := src.installed(); len(got) != 1 {
		t.Fatalf("installs before the next daily look %v", got)
	}
	clk.add(time.Hour)
	tick()
	if n, got := src.count(), src.installed(); n != 2 || len(got) != 2 {
		t.Fatalf("at the next daily look: Latest calls %d, installs %v", n, got)
	}
}

// writeUpdates starts update.json with f.
func writeUpdates(t *testing.T, path string, f state.UpdateFile) {
	t.Helper()
	if err := state.WriteUpdate(path, f); err != nil {
		t.Fatal(err)
	}
}

const stillRuns = "v0.43.0 is installed, but this service still runs v0.42.0. Quit matchblox and open it again."

func TestAutoNeverInstallsAReleaseAgain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update.json")
	writeUpdates(t, path, state.UpdateFile{Latest: "v0.43.0", FirstSeen: updateT0.Add(-48 * time.Hour),
		Last: &state.UpdateRecord{From: "v0.42.0", To: "v0.43.0", At: updateT0.Add(-time.Hour), Checksum: true}})
	s, src, clk := updateTest(t, "v0.42.0", config.UpdateAuto, path)
	tick := startUpdates(t, s)
	for _, d := range []time.Duration{time.Minute, 10 * time.Minute, 24 * time.Hour, 24 * time.Hour} {
		tick()
		clk.add(d)
	}
	tick()
	if n, got := src.count(), src.installed(); n != 3 || len(got) != 0 {
		t.Fatalf("Latest calls %d, installs %v", n, got)
	}
	if v := updateView(s); v.Restart != stillRuns {
		t.Fatalf("restart %q", v.Restart)
	}
	// The record has no provenance: auto installed with no gh to check it.
	want := "v0.43.0 is installed, but this service still runs v0.42.0. Quit matchblox and open it again · provenance not checked"
	if d, ok := updateDoorOf(s); !ok || d.Title != "Restart for v0.43.0" || d.Problem != want {
		t.Fatalf("door %+v %v, want the problem %q", d, ok, want)
	}
}

func TestAutoInstallsOnceBeforeTheNextLook(t *testing.T) {
	s, src, clk, _ := autoTest(t, config.UpdateAuto, 25*time.Hour)
	tick := startUpdates(t, s)
	tick()
	for _, d := range []time.Duration{time.Minute, 10 * time.Minute, 23 * time.Hour, time.Hour} {
		clk.add(d)
		tick()
	}
	if n, got := src.count(), src.installed(); n != 2 || !slices.Equal(got, []string{"v0.43.0"}) {
		t.Fatalf("Latest calls %d, installs %v", n, got)
	}
	if v := updateView(s); v.Restart != "" {
		t.Fatalf("the service that installed says to restart: %q", v.Restart)
	}
}

func TestFirstSeenIsNeverLaterThanNow(t *testing.T) {
	for name, seen := range map[string]time.Time{"ahead": updateT0.Add(48 * time.Hour), "zero": {}} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "update.json")
			writeUpdates(t, path, state.UpdateFile{Latest: "v0.43.0", FirstSeen: seen})
			s, src, clk := updateTest(t, "v0.42.0", config.UpdateAuto, path)
			tick := startUpdates(t, s)
			tick()
			if f := state.ReadUpdate(path); !f.FirstSeen.Equal(updateT0) {
				t.Fatalf("first seen kept %v", f.FirstSeen)
			}
			clk.add(23 * time.Hour)
			tick()
			if got := src.installed(); len(got) != 0 {
				t.Fatalf("installs after 23h %v", got)
			}
			clk.add(time.Hour)
			tick()
			if got := src.installed(); len(got) != 1 {
				t.Fatalf("installs after 24h %v", got)
			}
		})
	}
}

func TestAutoSaysWhyItWaits(t *testing.T) {
	s, src, clk, _ := autoTest(t, config.UpdateAuto, 23*time.Hour)
	s.mu.Lock()
	s.cur.Stoker = &stoker.View{Mode: stoker.Mode{On: true}}
	s.mu.Unlock()
	tick := startUpdates(t, s)
	tick()
	if v := updateView(s); v.Waiting != "" {
		t.Fatalf("waits before it is due: %q", v.Waiting)
	}
	clk.add(time.Hour)
	tick()
	if v := updateView(s); v.Waiting != "auto waits for the stoker run to end" {
		t.Fatalf("waiting %q", v.Waiting)
	}
	if d, _ := updateDoorOf(s); d.Why != isOut+" Auto waits for the stoker run to end." {
		t.Fatalf("why %q", d.Why)
	}
	s.mu.Lock()
	gen := s.gen
	s.mu.Unlock()
	for range 3 {
		clk.add(time.Minute)
		tick()
	}
	s.mu.Lock()
	again := s.gen
	s.cur.Stoker = nil
	s.clones = map[string]*cloneJob{"/work/api-auth": {c: proto.Clone{Target: "/work/api-auth"}}}
	s.mu.Unlock()
	if again != gen {
		t.Fatalf("each wait sent the view again: gen %d then %d", gen, again)
	}
	clk.add(time.Minute)
	tick()
	if v := updateView(s); v.Waiting != "auto waits for a clone to end" {
		t.Fatalf("waiting %q", v.Waiting)
	}
	s.mu.Lock()
	s.clones["/work/api-auth"].end = s.now()
	s.mu.Unlock()
	clk.add(time.Minute)
	tick()
	if v := updateView(s); v.Waiting != "" || len(src.installed()) != 1 {
		t.Fatalf("waiting %q, installs %v", v.Waiting, src.installed())
	}
}

func checkDoorOf(s *Service) (doors.Door, bool) {
	for _, d := range s.doors() {
		if d.ID == doors.UpdateCheck {
			return d, true
		}
	}
	return doors.Door{}, false
}

const offline = "could not reach GitHub to find the latest release: no route to host"

func TestUpdateCheckDoorAfterThreeDaysOfFailures(t *testing.T) {
	s, src, clk := updateTest(t, "v0.42.0", config.UpdateOffer, filepath.Join(t.TempDir(), "update.json"))
	src.set("", errors.New(offline))
	tick := startUpdates(t, s)
	tick()
	for range 2 {
		clk.add(24 * time.Hour)
		tick()
	}
	if d, ok := checkDoorOf(s); ok {
		t.Fatalf("a door after 2 days: %+v", d)
	}
	clk.add(24 * time.Hour)
	tick()
	d, ok := checkDoorOf(s)
	want := "Every look since " + updateT0.Local().Format("Jan 2 at 15:04") + " failed: " + offline + ". Run: matchblox update."
	if !ok || d.Title != "Release check fails" || d.Why != want || d.Sum != "" || d.Term != nil {
		t.Fatalf("door after 3 days %+v %v", d, ok)
	}
	if st := s.State(); !slices.ContainsFunc(st.Doors, func(d doors.Door) bool { return d.ID == doors.UpdateCheck }) {
		t.Fatalf("the state has no check door: %+v", st.Doors)
	}
	src.set("v0.43.0", nil)
	clk.add(24 * time.Hour)
	tick()
	if _, ok := checkDoorOf(s); ok {
		t.Fatal("a good look kept the door")
	}
}

// A laptop off for a week whose first look fails has one failed look,
// not a week of them.
func TestUpdateCheckDoorCountsFromTheFirstFailure(t *testing.T) {
	s, src, clk := updateTest(t, "v0.42.0", config.UpdateOffer, filepath.Join(t.TempDir(), "update.json"))
	tick := startUpdates(t, s)
	tick()
	// The source fails before the clock moves: a pass of the loop that is
	// still running must not see a good look a week on.
	src.set("", errors.New(offline))
	clk.add(7 * 24 * time.Hour)
	first := clk.now()
	tick()
	for range 2 {
		if _, ok := checkDoorOf(s); ok {
			t.Fatalf("a door %v after the first failure", clk.now().Sub(first))
		}
		clk.add(24 * time.Hour)
		tick()
	}
	if _, ok := checkDoorOf(s); ok {
		t.Fatal("a door 2 days after the first failure")
	}
	clk.add(24 * time.Hour)
	tick()
	want := "Every look since " + first.Local().Format("Jan 2 at 15:04") + " failed: " + offline + ". Run: matchblox update."
	if d, ok := checkDoorOf(s); !ok || d.Why != want {
		t.Fatalf("door 3 days after the first failure %+v %v", d, ok)
	}
}

func TestARestartKeepsTheRunOfFailures(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update.json")
	s, src, clk := updateTest(t, "v0.42.0", config.UpdateOffer, path)
	src.set("", errors.New(offline))
	s.loadUpdate()
	s.checkUpdate(clk.now())
	again, _, _ := updateTest(t, "v0.42.0", config.UpdateOffer, path)
	again.Update, again.Now = src, func() time.Time { return updateT0.Add(72 * time.Hour) }
	again.loadUpdate()
	again.checkUpdate(again.now())
	if _, ok := checkDoorOf(again); !ok {
		t.Fatal("a restart started the run of failures again")
	}
}

func TestClosedUpdateCheckDoorStaysClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update.json")
	s, src, clk := updateTest(t, "v0.42.0", config.UpdateOffer, path)
	src.set("", errors.New(offline))
	tick := startUpdates(t, s)
	tick()
	days := func(n int) {
		for range n {
			clk.add(24 * time.Hour)
			tick()
		}
	}
	days(3)
	r := s.act(context.Background(), proto.Act{RecID: "door:" + doors.UpdateCheck, Which: "secondary", Confirm: "y", Console: true})
	if r.Err != "" {
		t.Fatalf("close %+v", r)
	}
	if _, ok := checkDoorOf(s); ok {
		t.Fatal("the closed door shows")
	}
	days(2)
	again, _, _ := updateTest(t, "v0.42.0", config.UpdateOffer, path)
	again.loadUpdate()
	again.Update = src
	again.checkUpdate(clk.now())
	if _, ok := checkDoorOf(s); ok {
		t.Fatal("the closed door shows after more failed looks")
	}
	if _, ok := checkDoorOf(again); ok {
		t.Fatal("the closed door shows after a restart")
	}
	src.set("v0.43.0", nil)
	days(1)
	src.set("", errors.New(offline))
	days(3)
	if _, ok := checkDoorOf(s); ok {
		t.Fatal("a door 2 days after the first failure of the new run")
	}
	days(1)
	if _, ok := checkDoorOf(s); !ok {
		t.Fatal("no door after a new run of 3 days of failures")
	}
}

func TestUpdateCheckDoorNeverWhenOff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update.json")
	writeUpdates(t, path, state.UpdateFile{Latest: "v0.43.0", FirstSeen: updateT0.Add(-30 * 24 * time.Hour), Failed: updateT0.Add(-10 * 24 * time.Hour)})
	s, src, clk := updateTest(t, "v0.42.0", config.UpdateOff, path)
	src.set("", errors.New(offline))
	tick := startUpdates(t, s)
	tick()
	clk.add(4 * 24 * time.Hour)
	tick()
	hostUpdateAct(s, "y")
	if d, ok := checkDoorOf(s); ok {
		t.Fatalf("a door under mode off: %+v", d)
	}
}

func TestAZeroFirstSeenIsNotDue(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update.json")
	writeUpdates(t, path, state.UpdateFile{Latest: "v0.43.0"})
	s, src, clk := updateTest(t, "v0.42.0", config.UpdateAuto, path)
	src.set("", errors.New(offline))
	tick := startUpdates(t, s)
	for range 3 {
		tick()
		clk.add(24 * time.Hour)
	}
	if got := src.installed(); len(got) != 0 {
		t.Fatalf("installs with no first sight %v", got)
	}
}

// Work that starts between auto's look at it and the install's flag makes
// auto wait, with the flag let go.
func TestAutoBacksOutWhenWorkStartsAtItsInstall(t *testing.T) {
	s, src, clk, _ := autoTest(t, config.UpdateAuto, 25*time.Hour)
	s.loadUpdate()
	s.checkUpdate(clk.now())
	if due, _ := s.autoDue(clk.now()); !due {
		t.Fatal("not due")
	}
	s.mu.Lock()
	s.clones = map[string]*cloneJob{"/work/api-auth": {c: proto.Clone{Target: "/work/api-auth"}}}
	s.mu.Unlock()
	if s.autoInstall("v0.43.0") {
		t.Fatal("auto installed under a clone")
	}
	if got := src.installed(); len(got) != 0 {
		t.Fatalf("installs %v", got)
	}
	if v := updateView(s); v.Waiting != "auto waits for a clone to end" || s.installing.Load() {
		t.Fatalf("waiting %q, installing %v", v.Waiting, s.installing.Load())
	}
}

// After a good install the service is about to start again: another
// install says so and runs nothing.
func TestAnInstallAfterAGoodOneSaysItIsDone(t *testing.T) {
	s, src, _ := offerTest(t, config.UpdateOffer)
	if r := s.installUpdate("v0.43.0"); r.Err != "" {
		t.Fatalf("install %+v", r)
	}
	want := []string{"v0.43.0 is installed: matchblox starts again in a moment"}
	if r := s.installUpdate("v0.43.0"); !slices.Equal(r.Skipped, want) {
		t.Fatalf("a second install %+v", r)
	}
	if r := hostUpdateAct(s, "y"); !slices.Equal(r.Skipped, want) {
		t.Fatalf("the host act after it %+v", r)
	}
	if got := src.installed(); len(got) != 1 {
		t.Fatalf("installs %v", got)
	}
}

func TestTheInstalledRowCloses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update.json")
	writeUpdates(t, path, state.UpdateFile{Latest: "v0.43.0", FirstSeen: updateT0.Add(-48 * time.Hour),
		Last: &state.UpdateRecord{From: "v0.42.0", To: "v0.43.0", At: updateT0.Add(-time.Hour), Checksum: true, Provenance: true}})
	s, src, clk := updateTest(t, "v0.42.0", config.UpdateOffer, path)
	s.loadUpdate()
	s.checkUpdate(clk.now())
	d, ok := updateDoorOf(s)
	if !ok || d.Sum != "v0.43.0" || d.Problem != stillRuns {
		t.Fatalf("door %+v %v", d, ok)
	}
	if r := updateAct(s, "secondary", "y", d.Sum); r.Err != "" {
		t.Fatalf("close %+v", r)
	}
	if d, ok := updateDoorOf(s); ok {
		t.Fatalf("the closed row shows %+v", d)
	}
	src.set("v0.44.0", nil)
	s.checkUpdate(clk.now().Add(24 * time.Hour))
	if d, ok := updateDoorOf(s); !ok || d.Sum != "v0.44.0" || d.Problem != "" {
		t.Fatalf("a newer release %+v %v", d, ok)
	}
}

// A failed install stays on the offer until the next attempt: the outcome
// and the fix first, then its reason on one line with each checksum cut to
// its start. The row keeps its action.
func TestAFailedInstallStaysOnTheOffer(t *testing.T) {
	s, src, _ := offerTest(t, config.UpdateOffer)
	pub, got := strings.Repeat("3f9a", 16), strings.Repeat("c2e1", 16)
	src.installErr = errors.New("checksum mismatch for matchblox_linux_amd64\n  published " + pub + "\n  download  " + got + "\nNothing was changed")
	if r := updateAct(s, "primary", "y", "v0.43.0"); !strings.Contains(r.Err, pub) || !strings.Contains(r.Err, got) {
		t.Fatalf("result %+v, want both checksums whole", r)
	}
	d, ok := updateDoorOf(s)
	want := isOut + " The install failed, nothing was changed. Enter tries again, or run: matchblox update. " +
		"checksum mismatch for matchblox_linux_amd64 · published 3f9a3f9a3f9a… · download c2e1c2e1c2e1…"
	if !ok || d.Why != want || d.Problem != "" || d.Sum != "v0.43.0" {
		t.Fatalf("door %+v\nwant why %q", d, want)
	}
	if r := updateAct(s, "primary", "y", "v0.43.0"); r.Err == "" || len(src.installed()) != 2 {
		t.Fatalf("the row's action does not run again: %+v, installs %v", r, src.installed())
	}
	src.installErr = nil
	if r := updateAct(s, "primary", "y", "v0.43.0"); r.Err != "" {
		t.Fatalf("a good attempt %+v", r)
	}
	if d, ok := updateDoorOf(s); ok && strings.Contains(d.Why, "failed") {
		t.Fatalf("a good attempt still says the failure: %+v", d)
	}
}

// A person's install, from the offer or from u on the host's row, waits
// for a clone, which the restart would cut off; a stoker run does not hold
// it. A refused install leaves the act free to press again.
func TestAPersonsInstallWaitsForAClone(t *testing.T) {
	for _, act := range []struct {
		name string
		do   func(s *Service) proto.Result
	}{
		{"offer", func(s *Service) proto.Result { return updateAct(s, "primary", "y", "v0.43.0") }},
		{"host row", func(s *Service) proto.Result { return hostUpdateAct(s, "y") }},
	} {
		t.Run(act.name, func(t *testing.T) {
			s, src, _ := offerTest(t, config.UpdateOffer)
			s.mu.Lock()
			s.clones = map[string]*cloneJob{"/work/api-auth": {c: proto.Clone{Target: "/work/api-auth", Repo: "o/api-auth"}}}
			s.cur.Stoker = &stoker.View{Mode: stoker.Mode{On: true}}
			s.mu.Unlock()
			if r := act.do(s); r.Err != "a clone of o/api-auth runs. Update when it ends." {
				t.Fatalf("under a clone %+v", r)
			}
			if got := src.installed(); len(got) != 0 || s.installing.Load() {
				t.Fatalf("installs %v, installing %v", got, s.installing.Load())
			}
			s.mu.Lock()
			s.clones["/work/api-auth"].end = s.now()
			s.mu.Unlock()
			if r := act.do(s); r.Err != "" || len(r.Ran) == 0 {
				t.Fatalf("after the clone, under a stoker run %+v", r)
			}
			if got := src.installed(); !slices.Equal(got, []string{"v0.43.0"}) {
				t.Fatalf("installs %v", got)
			}
		})
	}
}

// Under mode auto, the offer says when auto installs the release, in the
// service's own time; under offer it says nothing of auto.
func TestTheOfferSaysWhenAutoInstalls(t *testing.T) {
	s, _, clk, _ := autoTest(t, config.UpdateAuto, time.Hour)
	s.loadUpdate()
	s.checkUpdate(clk.now())
	at := updateT0.Add(23 * time.Hour).Local().Format("Jan 2 at 15:04")
	if d, _ := updateDoorOf(s); d.Why != isOut+" Auto installs it after "+at+"." {
		t.Fatalf("why %q", d.Why)
	}
	clk.add(23 * time.Hour)
	if d, _ := updateDoorOf(s); d.Why != isOut {
		t.Fatalf("due: why %q", d.Why)
	}
	s, _, clk, _ = autoTest(t, config.UpdateOffer, time.Hour)
	s.loadUpdate()
	s.checkUpdate(clk.now())
	if d, _ := updateDoorOf(s); d.Why != isOut {
		t.Fatalf("offer: why %q", d.Why)
	}
}

// The preview's checks read whole on a phone (44 columns).
func TestTheOfferPreviewFitsAPhone(t *testing.T) {
	s, _, _ := offerTest(t, config.UpdateOffer)
	d, _ := updateDoorOf(s)
	for _, want := range []string{"\n  checksum    checked first\n", "\n  provenance  checked if gh is installed\n              and logged in"} {
		if !strings.Contains(d.Preview, want) {
			t.Errorf("preview lacks %q:\n%s", want, d.Preview)
		}
	}
	for l := range strings.SplitSeq(d.Preview, "\n") {
		if n := utf8.RuneCountInString(l); n > 43 {
			t.Errorf("the preview line %q is %d columns, over the 43 of a phone", l, n)
		}
	}
}

// When the restart for a good install is overdue, another install does not
// say that matchblox starts again in a moment: it says the fix.
func TestAnInstallAfterAnOverdueRestartSaysToOpenAgain(t *testing.T) {
	s, src, _ := offerTest(t, config.UpdateOffer)
	clk := &fakeClock{at: s.now()}
	s.Now = clk.now
	if r := s.installUpdate("v0.43.0"); r.Err != "" {
		t.Fatalf("install %+v", r)
	}
	clk.add(restartAfter)
	for name, r := range map[string]proto.Result{"the door's install": s.installUpdate("v0.43.0"), "update:host": hostUpdateAct(s, "y")} {
		if r.Err != stillRuns || len(r.Skipped) > 0 || len(r.Ran) > 0 {
			t.Errorf("%s after an overdue restart: %+v, want the error %q", name, r, stillRuns)
		}
	}
	if got := src.installed(); len(got) != 1 {
		t.Fatalf("installs %v, want one", got)
	}
}

// A restart that does not come is said whatever else is true: a newer
// release, a closed offer, mode off.
func TestAnOverdueRestartIsSaidWhenANewerReleaseComes(t *testing.T) {
	stuck := func(t *testing.T, mode string, install func(s *Service) proto.Result) (*Service, *fakeUpdates, *fakeClock) {
		t.Helper()
		s, src, _ := offerTest(t, mode)
		clk := &fakeClock{at: s.now()}
		s.Now = clk.now
		if r := install(s); r.Err != "" || len(r.Ran) == 0 {
			t.Fatalf("install %+v", r)
		}
		clk.add(restartAfter)
		return s, src, clk
	}
	said := func(t *testing.T, s *Service) {
		t.Helper()
		d, ok := updateDoorOf(s)
		if !ok || d.Sum != "v0.43.0" || d.Problem != stillRuns || d.Why != "This machine runs v0.42.0." {
			t.Fatalf("door %+v %v, want the row of v0.43.0 with %q", d, ok, stillRuns)
		}
	}
	byDoor := func(s *Service) proto.Result { return s.installUpdate("v0.43.0") }
	t.Run("a newer release", func(t *testing.T) {
		s, src, clk := stuck(t, config.UpdateOffer, byDoor)
		src.set("v0.44.0", nil)
		s.checkUpdate(clk.now())
		said(t, s)
	})
	t.Run("a closed offer", func(t *testing.T) {
		s, _, _ := offerTest(t, config.UpdateOffer)
		if r := updateAct(s, "secondary", "y", "v0.43.0"); r.Err != "" {
			t.Fatalf("close %+v", r)
		}
		clk := &fakeClock{at: s.now()}
		s.Now = clk.now
		if r := hostUpdateAct(s, "y"); r.Err != "" || len(r.Ran) == 0 {
			t.Fatalf("install %+v", r)
		}
		clk.add(restartAfter)
		said(t, s)
		// The row is the only word of a service that waits to stop: it does not close.
		if r := s.closeUpdate("v0.43.0"); r.Err != stillRuns {
			t.Fatalf("a close of the row %+v, want the error %q", r, stillRuns)
		}
		said(t, s)
	})
	t.Run("mode off", func(t *testing.T) {
		s, _, _ := stuck(t, config.UpdateOff, func(s *Service) proto.Result { return hostUpdateAct(s, "y") })
		said(t, s)
	})
}

// A title that is cut hides the release: no update row's title is wider
// than the console's title column, for a release as long as v0.100.100.
func TestUpdateDoorTitlesFitTheTitleColumn(t *testing.T) {
	const tag = "v0.100.100"
	path := filepath.Join(t.TempDir(), "update.json")
	s, src, clk := updateTest(t, "v0.42.0", config.UpdateOffer, path)
	src.set(tag, nil)
	s.loadUpdate()
	s.checkUpdate(clk.now())
	offer, ok := updateDoorOf(s)
	if !ok || offer.Title != "Update to "+tag {
		t.Fatalf("offer %+v %v", offer, ok)
	}
	if r := s.installUpdate(tag); r.Err != "" {
		t.Fatalf("install %+v", r)
	}
	clk.add(restartAfter)
	restart, ok := updateDoorOf(s)
	if !ok || restart.Title != "Restart for "+tag {
		t.Fatalf("restart %+v %v", restart, ok)
	}
	failing, _, fclk := updateTest(t, "v0.42.0", config.UpdateOffer, filepath.Join(t.TempDir(), "update.json"))
	failing.Update.(*fakeUpdates).set("", errors.New(offline))
	failing.loadUpdate()
	failing.checkUpdate(fclk.now())
	fclk.add(checkFailFor)
	failing.checkUpdate(fclk.now())
	check, ok := checkDoorOf(failing)
	if !ok || check.Title != "Release check fails" {
		t.Fatalf("check %+v %v", check, ok)
	}
	for _, d := range []doors.Door{offer, restart, check} {
		if n := utf8.RuneCountInString(d.Title); n > doors.TitleCols {
			t.Errorf("the title %q is %d columns, over the %d of the title column", d.Title, n, doors.TitleCols)
		}
	}
}

// A release installed with no check of its provenance says so on its row.
func TestTheRestartRowSaysProvenanceWasNotChecked(t *testing.T) {
	for _, proven := range []bool{true, false} {
		s, src, _ := offerTest(t, config.UpdateOffer)
		src.proof = update.Proof{Checksum: true, Provenance: proven}
		clk := &fakeClock{at: s.now()}
		s.Now = clk.now
		if r := s.installUpdate("v0.43.0"); r.Err != "" {
			t.Fatalf("install %+v", r)
		}
		clk.add(restartAfter)
		d, _ := updateDoorOf(s)
		if got := strings.HasSuffix(d.Problem, "open it again · provenance not checked"); got == proven {
			t.Errorf("provenance checked %v: the row says %q", proven, d.Problem)
		}
	}
}

// u on the row of a host whose build is no release does not look and does
// not install: there is no release to compare it with.
func TestHostUpdateActOnABuildThatIsNoRelease(t *testing.T) {
	for _, build := range []string{"dev", "v0.42.1-0.20261112093000-f15b80c1abcd"} {
		for _, mode := range []string{config.UpdateOffer, config.UpdateOff} {
			s, src, _ := updateTest(t, build, mode, filepath.Join(t.TempDir(), "update.json"))
			s.loadUpdate()
			if r := hostUpdateAct(s, "y"); r.Err != notARelease || len(r.Ran) > 0 {
				t.Errorf("%s under %s: %+v, want the error %q", build, mode, r, notARelease)
			}
			if n, got := src.count(), src.installed(); n != 0 || len(got) != 0 {
				t.Errorf("%s under %s: Latest calls %d, installs %v", build, mode, n, got)
			}
		}
	}
}

// A pre-release is never installed by u: not under off, which looks only
// then, and not under offer.
func TestHostUpdateActNeverInstallsAPreRelease(t *testing.T) {
	for _, mode := range []string{config.UpdateOff, config.UpdateOffer} {
		s, src, _ := updateTest(t, "v0.42.0", mode, filepath.Join(t.TempDir(), "update.json"))
		src.set("v0.43.0-rc.1", nil)
		s.loadUpdate()
		r := hostUpdateAct(s, "y")
		if r.Err != "" || len(r.Ran) > 0 || !slices.Equal(r.Skipped, []string{"v0.43.0-rc.1 is the latest release"}) {
			t.Errorf("under %s: %+v", mode, r)
		}
		if got := src.installed(); len(got) != 0 {
			t.Errorf("under %s: installed %v", mode, got)
		}
	}
}

func checkDoorAct(s *Service, which string) proto.Result {
	return s.act(context.Background(), proto.Act{RecID: "door:" + doors.UpdateCheck, Which: which, Confirm: "y", Console: true})
}

// The row of failed looks has no action: Enter on it is refused, and the
// row stays.
func TestTheCheckRowHasNoAction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update.json")
	s, src, clk := updateTest(t, "v0.42.0", config.UpdateOffer, path)
	src.set("", errors.New(offline))
	s.loadUpdate()
	s.checkUpdate(clk.now())
	clk.add(checkFailFor)
	s.checkUpdate(clk.now())
	for _, which := range []string{"primary", "also"} {
		if r := checkDoorAct(s, which); r.Err != "this row has no action. Run: matchblox update" || len(r.Ran) > 0 {
			t.Fatalf("%s: %+v", which, r)
		}
	}
	if _, ok := checkDoorOf(s); !ok {
		t.Fatal("an act with no action closed the row")
	}
	if f := state.ReadUpdate(path); !f.CheckClosed.IsZero() || len(src.installed()) != 0 {
		t.Fatalf("update.json %+v, installs %v", f, src.installed())
	}
}

// A close of the row closes only a row that shows: after a look that
// works, and under three days of failed looks, it closes nothing.
func TestACloseOfNoCheckRowClosesNothing(t *testing.T) {
	const worksAgain = "the release check works again"
	path := filepath.Join(t.TempDir(), "update.json")
	s, src, clk := updateTest(t, "v0.42.0", config.UpdateOffer, path)
	src.set("", errors.New(offline))
	s.loadUpdate()
	s.checkUpdate(clk.now())
	clk.add(checkFailFor - time.Hour)
	s.checkUpdate(clk.now())
	if r := s.closeUpdateCheck(); r.Err != worksAgain || len(r.Ran) > 0 {
		t.Fatalf("a close under three days of failures: %+v", r)
	}
	if f := state.ReadUpdate(path); !f.CheckClosed.IsZero() {
		t.Fatalf("a close with no row was kept: %+v", f)
	}
	clk.add(time.Hour)
	s.checkUpdate(clk.now())
	if _, ok := checkDoorOf(s); !ok {
		t.Fatal("no row after three days: the refused close closed it")
	}
	src.set("v0.43.0", nil)
	s.checkUpdate(clk.now())
	if r := checkDoorAct(s, "secondary"); r.Err != worksAgain || len(r.Ran) > 0 {
		t.Fatalf("a close after a look that works: %+v", r)
	}
	if f := state.ReadUpdate(path); !f.CheckClosed.IsZero() {
		t.Fatalf("a close with no row was kept: %+v", f)
	}
}

// A closed offer hides the row only: its install act, and u on the host's
// row, still install the release, and the offer stays closed.
func TestAClosedOfferStillInstalls(t *testing.T) {
	for name, install := range map[string]func(s *Service) proto.Result{
		"the door's install": func(s *Service) proto.Result { return updateAct(s, "primary", "y", "v0.43.0") },
		"update:host":        func(s *Service) proto.Result { return hostUpdateAct(s, "y") },
	} {
		s, src, path := offerTest(t, config.UpdateOffer)
		if r := updateAct(s, "secondary", "y", "v0.43.0"); r.Err != "" {
			t.Fatalf("close %+v", r)
		}
		if r := install(s); r.Err != "" || len(r.Ran) != 1 || !slices.Equal(r.Ran[0], []string{"install", "v0.43.0"}) {
			t.Errorf("%s over a closed offer: %+v", name, r)
		}
		if got := src.installed(); !slices.Equal(got, []string{"v0.43.0"}) {
			t.Errorf("%s over a closed offer: installed %v", name, got)
		}
		if f := state.ReadUpdate(path); f.Closed != "v0.43.0" || f.Last == nil || f.Last.To != "v0.43.0" || f.Last.Err != "" {
			t.Errorf("%s: update.json %+v, last %+v", name, f, f.Last)
		}
	}
}

// The row of a failed install closes as any offer does, and the record of
// the failure stays.
func TestTheRowOfAFailedInstallCloses(t *testing.T) {
	s, src, path := offerTest(t, config.UpdateOffer)
	src.installErr = errors.New("checksum mismatch for matchblox-linux-amd64. Nothing was changed")
	if r := updateAct(s, "primary", "y", "v0.43.0"); r.Err == "" {
		t.Fatalf("install %+v", r)
	}
	if d, ok := updateDoorOf(s); !ok || !strings.Contains(d.Why, "The install failed") {
		t.Fatalf("door %+v %v", d, ok)
	}
	if r := updateAct(s, "secondary", "y", "v0.43.0"); r.Err != "" || len(r.Ran) == 0 {
		t.Fatalf("close %+v", r)
	}
	if d, ok := updateDoorOf(s); ok {
		t.Fatalf("the closed row shows %+v", d)
	}
	f := state.ReadUpdate(path)
	if f.Closed != "v0.43.0" || f.Last == nil || !strings.Contains(f.Last.Err, "checksum mismatch") {
		t.Fatalf("update.json %+v, last %+v", f, f.Last)
	}
	if v := updateView(s); v.Last == nil || !strings.Contains(v.Last.Err, "checksum mismatch") {
		t.Fatalf("view last %+v", v.Last)
	}
}

// One install at a time: u on the host's row, and auto, beside a person's
// install that runs, install nothing.
func TestNothingInstallsBesideAnInstallThatRuns(t *testing.T) {
	s, src, _ := offerTest(t, config.UpdateOffer)
	src.began, src.gate = make(chan struct{}), make(chan struct{})
	first := make(chan proto.Result)
	go func() { first <- updateAct(s, "primary", "y", "v0.43.0") }()
	<-src.began
	if r := hostUpdateAct(s, "y"); r.Err != "" || len(r.Ran) > 0 || !slices.Equal(r.Skipped, []string{"already updating"}) {
		t.Errorf("update:host beside an install: %+v", r)
	}
	if s.autoInstall("v0.43.0") {
		t.Error("auto installed beside a person's install")
	}
	if !s.installing.Load() {
		t.Error("the refused installs let go of the flag of the one that runs")
	}
	close(src.gate)
	if r := <-first; r.Err != "" || len(r.Ran) != 1 {
		t.Fatalf("the person's install %+v", r)
	}
	if got := src.installed(); !slices.Equal(got, []string{"v0.43.0"}) {
		t.Fatalf("Install calls %v, want one", got)
	}
}
