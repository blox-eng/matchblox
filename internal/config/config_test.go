package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tui.toml")
	os.WriteFile(path, []byte(body), 0o644)
	return path
}

func TestMissingFileIsDefaults(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "none.toml"))
	if err != nil || c.Interval.Duration != 2*time.Second || c.Orphans.CPUOver != 80 {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestOverlay(t *testing.T) {
	c, err := Load(write(t, `
interval = "5s"
[alerts]
temp_over_c = 85
load1_over = 40
load1_for = "3m"
power_limits_w = [100, 150]
[orphans]
cpu_over = 70
[[groups]]
name = "CI"
container = "^ci-"
[sessions.windows]
"model-x" = 1000000
[hooks]
alert = ["notify-send", "console"]
`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Interval.Duration != 5*time.Second || c.Alerts.TempOverC != 85 || c.Alerts.Load1For.Duration != 3*time.Minute ||
		len(c.Alerts.PowerLimitsW) != 2 || c.Orphans.CPUOver != 70 || c.Sessions.Windows["model-x"] != 1_000_000 ||
		len(c.Hooks.Alert) != 2 {
		t.Fatalf("%+v", c)
	}
	// Unset values keep their defaults.
	if c.Orphans.For.Duration != 30*time.Second || c.Sessions.CompactAt != 85 {
		t.Fatalf("defaults lost: %+v", c)
	}
	if !c.Groups[0].Match("ci-runner-2") || c.Groups[0].Match("app-ci-") {
		t.Fatal("group pattern")
	}
}

func TestLoadScanRoots(t *testing.T) {
	c, err := Load(write(t, "[git]\nscan_roots = [\"/srv/x\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Git.ScanRoots) != 1 || c.Git.ScanRoots[0] != "/srv/x" {
		t.Fatalf("scan_roots = %v", c.Git.ScanRoots)
	}
}

func TestCloneRootDefault(t *testing.T) {
	if got := Default().Git.CloneRoot; got != "~/src" {
		t.Fatalf("default clone_root %q", got)
	}
	c, err := Load(write(t, "[git]\nclone_root = \"~/code\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Git.CloneRoot != "~/code" {
		t.Fatalf("clone_root %q", c.Git.CloneRoot)
	}
}

func TestBadInput(t *testing.T) {
	if _, err := Load(write(t, "[[groups]]\nname = \"x\"\ncontainer = \"(\"\n")); err == nil {
		t.Error("bad regexp accepted")
	}
	if _, err := Load(write(t, "interval = \"soon\"\n")); err == nil {
		t.Error("bad duration accepted")
	}
}

func TestExampleLoads(t *testing.T) {
	c, err := Load("../../config.example.toml")
	if err != nil {
		t.Fatal(err)
	}
	if d := Default(); c.Interval != d.Interval || c.Sessions.CompactAt != d.Sessions.CompactAt || c.Sessions.ProgressPrompt != d.Sessions.ProgressPrompt || c.Orphans.CPUOver != d.Orphans.CPUOver {
		t.Fatalf("the example must state the defaults: %+v", c)
	}
	if d := Default(); c.Stoker != d.Stoker || d.Stoker.Agent != "claude" || d.Stoker.MaxSteps != 60 {
		t.Fatalf("the example must state the stoker defaults: %+v", c.Stoker)
	}
	if d := Default(); c.Push != d.Push || d.Push.Relay != "https://matchblox.sh" || d.Push.Off {
		t.Fatalf("the example must state the push defaults: %+v", c.Push)
	}
	if c.Chains != Default().Chains {
		t.Fatalf("the example must state the chains defaults: %+v", c.Chains)
	}
	if c.Update.Mode != UpdateOffer {
		t.Fatalf("the example must state the update default: %+v", c.Update)
	}
	if d := Default().Review; c.Review.Gate != d.Gate || !reflect.DeepEqual(c.Review.Surfaces, d.SurfacesOrDefault()) {
		t.Fatalf("the example must state the review defaults: %+v", c.Review)
	}
	if !reflect.DeepEqual(c.Recover, Default().Recover) {
		t.Fatalf("the example must state the recover defaults: %+v", c.Recover)
	}
}

// TestRecoverDefaults: with no [recover], a memory kill comes back on its
// own, at most 3 times an hour, once memory use is below 85 %.
func TestRecoverDefaults(t *testing.T) {
	c, err := Load(write(t, ""))
	if err != nil {
		t.Fatal(err)
	}
	want := Recover{
		Auto:          true,
		Causes:        []string{"oom"},
		MaxPerHour:    3,
		WaitForMemory: 85,
		Delay:         Duration{10 * time.Second},
		SamePane:      true,
		Nudge:         "",
		Skip:          []string{},
	}
	if !reflect.DeepEqual(c.Recover, want) {
		t.Fatalf("default [recover] = %+v, want %+v", c.Recover, want)
	}
	c, err = Load(write(t, "[recover]\ncauses = [\"oom\", \"crash\"]\nnudge = \"check your last step\"\nskip = [\"web\"]\n"))
	if err != nil || !reflect.DeepEqual(c.Recover.Causes, []string{"oom", "crash"}) || c.Recover.Nudge != "check your last step" || !reflect.DeepEqual(c.Recover.Skip, []string{"web"}) {
		t.Fatalf("[recover] overlay = %+v, %v", c.Recover, err)
	}
}

// TestRecoverRejects: a value out of range is an error that names the key
// and what it allows. The nudge is typed into a pane, so it is one line of
// text with no control character.
func TestRecoverRejects(t *testing.T) {
	for file, key := range map[string]string{
		"max_per_hour = 0":          "recover.max_per_hour: ",
		"wait_for_memory = 0":       "recover.wait_for_memory: ",
		"wait_for_memory = 101":     "recover.wait_for_memory: ",
		`causes = ["oops"]`:         "recover.causes: ",
		`delay = "-1s"`:             "recover.delay: ",
		`nudge = "go on\nrm -rf ~"`: "recover.nudge: ",
		`nudge = "go on \u001b[2J"`: "recover.nudge: ",
	} {
		_, err := Load(write(t, "[recover]\n"+file+"\n"))
		if err == nil || !strings.HasPrefix(err.Error(), key) {
			t.Fatalf("%s: %v, want an error that starts %q", file, err, key)
		}
	}
}

// TestChainsConfigDefaults: the notice is on and send reaches the owner's by
// default; [chains] turns either off, and a send it does not know is an
// error that names the two it knows.
func TestChainsConfigDefaults(t *testing.T) {
	if d := Default().Chains; d != (Chains{Notice: true, Send: "owner"}) {
		t.Fatalf("default [chains] = %+v", d)
	}
	c, err := Load(write(t, "[chains]\nnotice = false\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Chains != (Chains{Notice: false, Send: "owner"}) {
		t.Fatalf("[chains] notice = false gave %+v", c.Chains)
	}
	if c, err := Load(write(t, "[chains]\nsend = \"off\"\n")); err != nil || c.Chains.Send != "off" {
		t.Fatalf("send = off: %+v, %v", c.Chains, err)
	}
	if c, err := Load(write(t, "[chains]\nsend = \"chain\"\n")); err != nil || c.Chains.Send != "chain" {
		t.Fatalf("send = chain: %+v, %v", c.Chains, err)
	}
	_, err = Load(write(t, "[chains]\nsend = \"maybe\"\n"))
	if err == nil || !strings.Contains(err.Error(), `"owner"`) || !strings.Contains(err.Error(), `"chain"`) || !strings.Contains(err.Error(), `"off"`) {
		t.Fatalf("send = maybe: %v", err)
	}
}

// TestUpdateMode: a file with no [update] offers; auto and off load; a mode
// it does not know is an error that names the three it knows.
func TestUpdateMode(t *testing.T) {
	c, err := Load(write(t, ""))
	if err != nil || c.Update.ModeOr() != UpdateOffer {
		t.Fatalf("default [update] = %+v, %v", c.Update, err)
	}
	for _, mode := range []string{UpdateAuto, UpdateOff} {
		if c, err := Load(write(t, "[update]\nmode = \""+mode+"\"\n")); err != nil || c.Update.ModeOr() != mode {
			t.Fatalf("mode = %s: %+v, %v", mode, c.Update, err)
		}
	}
	_, err = Load(write(t, "[update]\nmode = \"always\"\n"))
	if err == nil || !strings.Contains(err.Error(), `"offer", "auto" or "off"`) {
		t.Fatalf("mode = always: %v", err)
	}
}

// TestPushOff: [push] off turns the sender off; relay names another relay.
func TestPushOff(t *testing.T) {
	c, err := Load(write(t, "[push]\noff = true\nrelay = \"http://127.0.0.1:9\"\n"))
	if err != nil || !c.Push.Off || c.Push.Relay != "http://127.0.0.1:9" {
		t.Fatalf("push %+v, %v", c.Push, err)
	}
}

// TestThePushRelayIsHTTPS: the relay gets device tokens and grants, so only
// https, or plain http to this machine.
func TestThePushRelayIsHTTPS(t *testing.T) {
	for relay, ok := range map[string]bool{
		"https://relay.example":   true,
		"http://127.0.0.1:9":      true,
		"http://localhost:8787":   true,
		"http://[::1]:9":          true,
		"http://relay.example":    false,
		"http://127.0.0.1.nip.io": false,
		"ftp://relay.example":     false,
		"relay.example":           false,
	} {
		_, err := Load(write(t, "[push]\nrelay = \""+relay+"\"\n"))
		if (err == nil) != ok {
			t.Errorf("relay %s: err %v, want ok %v", relay, err, ok)
		}
	}
}

// TestTheStokersPaneKeyIsGone: matchblox starts the stoker agent
// itself, so [stoker] pane is no longer read. A config that still has it
// loads, says so (status warns), and starts the default agent.
func TestTheStokersPaneKeyIsGone(t *testing.T) {
	c, err := Load(write(t, "[stoker]\npane = \"stoker\"\n"))
	if err != nil || !c.Stoker.PaneSet || c.Stoker.Agent != "claude" {
		t.Fatalf("pane set %v, agent %q, %v", c.Stoker.PaneSet, c.Stoker.Agent, err)
	}
	if c, err := Load(write(t, "[stoker]\nagent = \"codex\"\n")); err != nil || c.Stoker.PaneSet || c.Stoker.Agent != "codex" {
		t.Fatalf("pane set %v, agent %q, %v", c.Stoker.PaneSet, c.Stoker.Agent, err)
	}
}

// TestQuietHoursShapeTheForecast: the forecast counts the hours the builder
// does not usually work as quiet; the defaults are the night and the
// weekend, and a value that does not parse is an error, not a guess.
func TestQuietHoursShapeTheForecast(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "none.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Limits.QuietHours != "23:00-08:00" || strings.Join(c.Limits.QuietDays, ",") != "Sat,Sun" {
		t.Fatalf("defaults: %+v", c.Limits)
	}
	sat := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	if !c.Limits.Quiet.Quiet(sat) {
		t.Fatal("the default quiet days were not parsed")
	}
	c, err = Load(write(t, "[limits]\nquiet_hours = \"01:00-07:00\"\nquiet_days = []\n"))
	if err != nil || c.Limits.Quiet.Quiet(sat) || !c.Limits.Quiet.Quiet(sat.Add(-9*time.Hour)) {
		t.Fatalf("overlay: %+v %v", c.Limits, err)
	}
	if _, err := Load(write(t, "[limits]\nquiet_hours = \"late\"\n")); err == nil || !strings.Contains(err.Error(), "limits.quiet_hours") {
		t.Fatalf("bad quiet hours: %v", err)
	}
}

// TestCursorUsageIsOffUnlessAsked: reading Cursor's plan usage reads its
// login token: only a config that says so turns it on.
func TestCursorUsageIsOffUnlessAsked(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "none.toml"))
	if err != nil || c.Limits.CursorUsage {
		t.Fatalf("default: %v %v, want off", c.Limits.CursorUsage, err)
	}
	if c, err = Load(write(t, "[limits]\ncursor_usage = true\n")); err != nil || !c.Limits.CursorUsage {
		t.Fatalf("on: %v %v", c.Limits.CursorUsage, err)
	}
}

// TestConfigMaxChainsDefault: a family has at most four chain stokers,
// and [stoker] max_chains sets another cap.
func TestConfigMaxChainsDefault(t *testing.T) {
	if n := Default().Stoker.MaxChains; n != 4 {
		t.Fatalf("default max_chains = %d", n)
	}
	c, err := Load(write(t, "[stoker]\nmax_chains = 2\n"))
	if err != nil || c.Stoker.MaxChains != 2 {
		t.Fatalf("max_chains = 2 gave %+v, %v", c.Stoker, err)
	}
}

// TestReviewDefaults: with no [review], a push waits on sensitive changes,
// and the surfaces are the ten labels of the spec.
func TestReviewDefaults(t *testing.T) {
	c, err := Load(write(t, ""))
	if err != nil {
		t.Fatal(err)
	}
	if c.Review.Gate != "sensitive" {
		t.Fatalf("default review.gate %q", c.Review.Gate)
	}
	want := map[string][]string{
		"auth":          {"**/auth/**", "**/login/**", "**/session*", "**/session*/**"},
		"money":         {"**/billing/**", "**/payment*/**"},
		"uploads":       {"**/upload*/**"},
		"webhooks":      {"**/webhook*/**"},
		"secrets":       {"**/.env*", "**/*secret*", "**/*secret*/**", "**/*.pem", "**/*.key"},
		"ci":            {".github/workflows/**", ".gitlab-ci.yml", ".circleci/**"},
		"agent-tools":   {"**/.claude/**", "AGENTS.md", "CLAUDE.md", "**/hooks/**"},
		"personal-data": {"**/users/**", "**/people/**"},
		"migrations":    {"**/migrations/**", "**/*.sql"},
		"lockfiles":     {"go.sum", "package-lock.json", "pnpm-lock.yaml", "yarn.lock", "Cargo.lock"},
	}
	if got := c.Review.SurfacesOrDefault(); !reflect.DeepEqual(got, want) {
		t.Fatalf("default surfaces\n got %v\nwant %v", got, want)
	}
}

// TestReviewLabelReplaces: a label in [review.surfaces] replaces that
// label's globs; the other labels keep theirs.
func TestReviewLabelReplaces(t *testing.T) {
	c, err := Load(write(t, "[review.surfaces]\nci = [\"build/**\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	s := c.Review.SurfacesOrDefault()
	if !reflect.DeepEqual(s["ci"], []string{"build/**"}) {
		t.Fatalf("ci = %v", s["ci"])
	}
	if !reflect.DeepEqual(s["auth"], []string{"**/auth/**", "**/login/**", "**/session*", "**/session*/**"}) {
		t.Fatalf("auth lost its default: %v", s["auth"])
	}
	if d := Default().Review.SurfacesOrDefault(); !reflect.DeepEqual(d["ci"], []string{".github/workflows/**", ".gitlab-ci.yml", ".circleci/**"}) {
		t.Fatalf("a file changed the defaults: ci = %v", d["ci"])
	}
}

// TestReviewRepoStop: a repository's own gate wins for that repository only.
func TestReviewRepoStop(t *testing.T) {
	c, err := Load(write(t, "[review.repos.\"acme/shop\"]\ngate = \"every\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Review.StopFor("acme/shop"); got != "every" {
		t.Fatalf("StopFor(acme/shop) = %q", got)
	}
	if got := c.Review.StopFor("acme/other"); got != "sensitive" {
		t.Fatalf("StopFor(acme/other) = %q", got)
	}
}

// TestReviewRepoStopIgnoresCase: GitHub names a repository in any case,
// so the key "Acme/Shop" is the repository acme/shop.
func TestReviewRepoStopIgnoresCase(t *testing.T) {
	c, err := Load(write(t, "[review.repos.\"Acme/Shop\"]\ngate = \"every\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Review.StopFor("acme/shop"); got != "every" {
		t.Fatalf("StopFor(acme/shop) = %q, want the key Acme/Shop's every", got)
	}
}

// TestReviewBadStop: a stop it does not know is an error that names the four.
func TestReviewBadStop(t *testing.T) {
	_, err := Load(write(t, "[review]\ngate = \"strict\"\n"))
	if err == nil || err.Error() != `review.gate is "strict": use off, sensitive, careful or every` {
		t.Fatalf("gate = strict: %v", err)
	}
	_, err = Load(write(t, "[review.repos.\"acme/shop\"]\ngate = \"strict\"\n"))
	if err == nil || !strings.Contains(err.Error(), `"strict": use off, sensitive, careful or every`) {
		t.Fatalf("repo gate = strict: %v", err)
	}
}

// TestReviewLearn: learning is auto unless the file says off; any other
// word is an error.
func TestReviewLearn(t *testing.T) {
	for file, want := range map[string]string{"": LearnAuto, "[review]\nlearn = \"off\"\n": LearnOff, "[review]\nlearn = \"auto\"\n": LearnAuto} {
		c, err := Load(write(t, file))
		if err != nil || c.Review.LearnOr() != want {
			t.Fatalf("%q: learn %q, %v; want %q", file, c.Review.LearnOr(), err, want)
		}
	}
	if _, err := Load(write(t, "[review]\nlearn = \"on\"\n")); err == nil || err.Error() != `review.learn: "on" is not "auto" or "off"` {
		t.Fatalf("learn = on: %v", err)
	}
}

func TestSurfacesOrDefaultIsACopy(t *testing.T) {
	var r Review
	r.SurfacesOrDefault()["auth"][0] = "changed"
	if got := r.SurfacesOrDefault()["auth"][0]; got != "**/auth/**" {
		t.Fatalf("a caller changed the shared defaults: auth[0] = %q", got)
	}
}
