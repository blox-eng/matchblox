package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/blox-eng/matchblox/internal/accounts"
	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/said"
	"github.com/blox-eng/matchblox/internal/sample"
	"github.com/blox-eng/matchblox/internal/service"
	"github.com/blox-eng/matchblox/internal/ships"
	"github.com/blox-eng/matchblox/internal/state"
	"github.com/blox-eng/matchblox/internal/stoker"
	"github.com/blox-eng/matchblox/internal/transport"
)

var errNotRunning = errors.New("matchblox is not running: matchblox serve")

// errNotSent: the service dropped the line before the act went, so it did
// not run. errNoResult: the act went and no result came, so it may have
// run.
var (
	errNotSent  = errors.New("the service did not answer")
	errNoResult = errors.New("the service took the act and did not answer")
)

// readDoc is the running service's state, or a state file fresher than
// maxAge. Neither: matchblox is not running.
func readDoc(path string, maxAge time.Duration) (state.Doc, error) {
	if doc, ok := fromService(path, maxAge); ok {
		return doc, nil
	}
	if d, err := state.Read(state.Path()); err == nil && time.Since(d.At) <= maxAge {
		return d, nil
	}
	return state.Doc{}, errNotRunning
}

// cliRead runs one read command against the service's state.
func cliRead(cmd string, w io.Writer, path string, asJSON bool) error {
	doc, err := readDoc(path, staleAfter)
	if err != nil {
		return err
	}
	switch cmd {
	case "sessions":
		return writeSessions(w, doc, asJSON)
	case "ships":
		return writeShips(w, doc, asJSON)
	case "agents":
		return writeAgents(w, doc, filepath.Dir(state.Path()), asJSON)
	case "accounts":
		return writeAccounts(w, doc, asJSON)
	}
	return writeUsage(w, doc, asJSON)
}

// resolve finds the session a person names by pane id (%3), target
// (app:1.1) or name. A name two sessions share is refused, never guessed.
func resolve(doc state.Doc, who string) (sample.Session, error) {
	var hit []sample.Session
	for _, s := range doc.Sessions {
		if s.Pane == who || s.Target == who {
			return s, nil
		}
		if s.Name == who {
			hit = append(hit, s)
		}
	}
	switch len(hit) {
	case 0:
		return sample.Session{}, fmt.Errorf("%w %s", errNoSession, who)
	case 1:
		return hit[0], nil
	}
	panes := make([]string, len(hit))
	for i, s := range hit {
		panes[i] = s.Pane
	}
	return sample.Session{}, fmt.Errorf("%s is %d sessions: %s; name the pane", who, len(hit), strings.Join(panes, ", "))
}

var errNoSession = errors.New("no session named")

// waitingMate is the chain-mate named who that waits for recover. Its pane
// went with its tmux server, so its Pane is "sid:" and its conversation id.
// A name two waiting mates share is refused, never guessed.
func waitingMate(doc state.Doc, who string) (sample.Session, error) {
	var ids []string
	if doc.Chains != nil {
		for _, m := range doc.Chains.Mates {
			if m.Wait != nil && m.Wait.Name == who {
				ids = append(ids, m.Wait.Conversation)
			}
		}
	}
	switch len(ids) {
	case 0:
		return sample.Session{}, fmt.Errorf("%w %s", errNoSession, who)
	case 1:
		return sample.Session{Name: who, Pane: "sid:" + ids[0]}, nil
	}
	return sample.Session{}, fmt.Errorf("%s is %d matches that wait for recover: %s", who, len(ids), strings.Join(ids, ", "))
}

type shipJSON struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Stage  string `json:"stage"`
	Kind   string `json:"kind"`
	Note   string `json:"note"`
}

type sessionJSON struct {
	Name       string      `json:"name"`
	Pane       string      `json:"pane"`
	Target     string      `json:"target"`
	Repo       string      `json:"repo"`
	Status     string      `json:"status"`
	Word       string      `json:"word"`
	Reason     string      `json:"reason"`
	Held       bool        `json:"held"`
	Stoker     bool        `json:"stoker"`
	StokerID   string      `json:"stoker_id,omitempty"`
	Chain      string      `json:"chain,omitempty"`
	ContextPct float64     `json:"context_pct"`
	PlanPct    *int        `json:"plan_pct"`
	Account    string      `json:"account"`
	AccountDir string      `json:"account_dir"`
	SigningIn  bool        `json:"signing_in"`
	Ship       *shipJSON   `json:"ship"`
	Children   []childJSON `json:"children,omitempty"`
	// Recovered is how often matchblox brought it back after the OS
	// killed it.
	Recovered int `json:"recovered,omitempty"`
	// byHand: matchblox gave up driving the new account's sign-in.
	byHand bool
}

type childJSON struct {
	Name     string      `json:"name"`
	Agent    string      `json:"agent"`
	Via      string      `json:"via"`
	PID      int         `json:"pid"`
	Children []childJSON `json:"children,omitempty"`
}

var stageNames = [...]string{ships.StageOpen: "open", ships.StageCI: "ci", ships.StageGreen: "green", ships.StageMerged: "merged", ships.StageLive: "live"}

func stageName(n int) string {
	if n < 0 || n >= len(stageNames) {
		return "unknown"
	}
	return stageNames[n]
}

// shipOf is the ship a session drives that the console's row leads with
// (ships.Of).
func shipOf(doc state.Doc, s sample.Session) *ships.Ship {
	if doc.Ships == nil {
		return nil
	}
	if ss := ships.Of(doc.Ships.Ships, s.Pane, s.SessionID); len(ss) > 0 {
		return &ss[0]
	}
	return nil
}

func heldBy(doc state.Doc, s sample.Session) bool {
	for _, h := range doc.Holds {
		if h.SessionID != "" && h.SessionID == s.SessionID {
			return true
		}
	}
	return false
}

// signsInByHand tells whether s is a new account whose sign-in matchblox
// gave up driving: the note is by pane, or by the tmux session's name when
// its pane was not found.
func signsInByHand(doc state.Doc, s sample.Session) bool {
	if !s.SigningIn {
		return false
	}
	tmuxName, _, _ := strings.Cut(s.Target, ":")
	return s.Pane != "" && doc.SignIns[s.Pane] == service.SignInByHand ||
		tmuxName != "" && doc.SignIns[tmuxName] == service.SignInByHand
}

// childrenOf nests the children whose proven parent is the given process,
// at most 64 levels down: a state file edited by hand may hold a loop.
func childrenOf(all []sample.Session, parent sample.ProcRef, depth int) []childJSON {
	if depth >= 64 {
		return nil
	}
	var out []childJSON
	for _, c := range all {
		if c.Parent != nil && *c.Parent == parent {
			out = append(out, childJSON{Name: c.Name, Agent: c.Agent, Via: c.Via, PID: c.PID, Children: childrenOf(all, sample.ProcRef{PID: c.PID, Start: c.Start}, depth+1)})
		}
	}
	return out
}

// writeChildren draws kids as the console does: indent carries a bar down
// past each ancestor that has siblings below.
func writeChildren(w io.Writer, kids []childJSON, indent string) error {
	for i, k := range kids {
		branch, below := "├─", "│ "
		if i == len(kids)-1 {
			branch, below = "└─", "  "
		}
		if _, err := fmt.Fprintf(w, "     %s%s %s (via %s)\n", indent, branch, k.Name, k.Via); err != nil {
			return err
		}
		if err := writeChildren(w, k.Children, indent+below); err != nil {
			return err
		}
	}
	return nil
}

// chainStokerOf is the id and chain of the chain stoker whose agent s is.
// Empty: s is not one (the host stoker has none).
func chainStokerOf(doc state.Doc, s sample.Session) (id, chain string) {
	sid, ok := stoker.IDOfSession(s.TmuxSession())
	if !ok || sid == stoker.HostID {
		return "", ""
	}
	for _, c := range doc.Stokers {
		if c.ID == sid {
			return sid, c.Chain
		}
	}
	return sid, ""
}

func sessionRows(doc state.Doc) []sessionJSON {
	rows := []sessionJSON{}
	for _, s := range doc.Sessions {
		r := sessionJSON{Name: s.Name, Pane: s.Pane, Target: s.Target, Repo: repoName(doc, s.Cwd), Status: s.Status, Word: stoker.Word(s),
			Reason: doc.Reasons[s.Pane].Word, Held: heldBy(doc, s), Stoker: doc.StokerServer != "" && s.Server() == doc.StokerServer, ContextPct: s.ContextPct, Account: s.Account,
			AccountDir: s.AccountDir, SigningIn: s.SigningIn, byHand: signsInByHand(doc, s)}
		if r.Stoker {
			r.StokerID, r.Chain = chainStokerOf(doc, s)
		}
		if s.Progress != nil {
			r.PlanPct = &s.Progress.Pct
		}
		if sh := shipOf(doc, s); sh != nil {
			r.Ship = &shipJSON{sh.Repo, sh.Number, stageName(sh.Stage), sh.Kind, sh.Note}
		}
		r.Children = childrenOf(doc.Children, sample.ProcRef{PID: s.PID, Start: s.Start}, 0)
		if s.SessionID != "" {
			r.Recovered = doc.Recovered[s.SessionID].Count
		}
		rows = append(rows, r)
	}
	return rows
}

// repoName is the name of the repo cwd is in, "" for none.
func repoName(doc state.Doc, cwd string) string {
	if repo, _, ok := gitscan.RepoOf(doc.Git, cwd); ok {
		return gitscan.Name(doc.Git, repo)
	}
	return ""
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func writeSessions(w io.Writer, doc state.Doc, asJSON bool) error {
	rows := sessionRows(doc)
	if asJSON {
		return writeJSON(w, rows)
	}
	for _, r := range rows {
		target := r.Target
		if r.Pane == "" {
			target = "outside tmux"
		}
		line := fmt.Sprintf("%-4s %-16s %-8s %-6s %3.0f%%", r.Pane, r.Name, target, r.Word, r.ContextPct)
		if r.Repo != "" {
			line += "  in " + r.Repo
		}
		if r.Held {
			line += "  held"
		}
		if r.byHand {
			line += "  sign in by hand"
		}
		if r.Reason != "" {
			line += "  " + r.Reason
		}
		if r.Ship != nil {
			line += fmt.Sprintf("  %s#%d %s", r.Ship.Repo, r.Ship.Number, r.Ship.Stage)
		}
		if r.Recovered > 0 {
			line += fmt.Sprintf(" r%d", r.Recovered)
		}
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
		if err := writeChildren(w, r.Children, ""); err != nil {
			return err
		}
	}
	return nil
}

func writeShips(w io.Writer, doc state.Doc, asJSON bool) error {
	if asJSON {
		return writeJSON(w, doc.Ships)
	}
	if doc.Ships == nil {
		return nil
	}
	for _, sh := range doc.Ships.Ships {
		if _, err := fmt.Fprintf(w, "%-28s %-6s %-13s %s\n", fmt.Sprintf("%s#%d", sh.Repo, sh.Number), stageName(sh.Stage), sh.Kind, sh.Note); err != nil {
			return err
		}
	}
	return nil
}

func writeUsage(w io.Writer, doc state.Doc, asJSON bool) error {
	accts := doc.Limits
	if accts == nil {
		accts = []limits.Account{}
	}
	if asJSON {
		return writeJSON(w, accts)
	}
	for _, a := range accts {
		// An account folder is named as the console names it: by its folder.
		who := a.Account
		if a.Dir != "" {
			who = accounts.Name(a.Dir)
		}
		line := fmt.Sprintf("%-10s %-24s", a.Provider, who)
		for _, u := range a.Uses(doc.At) {
			line += fmt.Sprintf("  %s %.0f%%", u.Name, u.Pct)
		}
		if a.State != "" && len(a.Windows) == 0 {
			line += "  " + a.State
		}
		if _, err := fmt.Fprintln(w, strings.TrimRight(line, " ")); err != nil {
			return err
		}
	}
	return nil
}

// cliPeek runs `matchblox peek <session>`: what the session said last and
// what it asks. It acts on nothing.
func cliPeek(words []string, lines int, w io.Writer, path string, asJSON bool) error {
	if len(words) != 1 {
		return errors.New("peek needs one session: matchblox peek <who>")
	}
	doc, err := readDoc(path, staleAfter)
	if err != nil {
		return err
	}
	return writePeek(w, doc, words[0], lines, asJSON)
}

// writePeek prints the peek of the session who names, with the last lines
// of what it said (0: all).
func writePeek(w io.Writer, doc state.Doc, who string, lines int, asJSON bool) error {
	s, err := resolve(doc, who)
	if err != nil {
		return err
	}
	p := stoker.PeekOf(s, doc.Queue)
	if all := strings.Split(p.Said, "\n"); lines > 0 && len(all) > lines {
		p.Said = strings.Join(all[len(all)-lines:], "\n")
	}
	if asJSON {
		return writeJSON(w, p)
	}
	var b strings.Builder
	switch {
	case p.Approval:
		fmt.Fprintf(&b, "%s %s asks for an approval: %s\n", p.Name, p.Pane, p.Asks)
	case p.Asks != "":
		fmt.Fprintf(&b, "%s %s asks: %s\n", p.Name, p.Pane, p.Asks)
	default:
		fmt.Fprintf(&b, "%s %s · %s\n", p.Name, p.Pane, stoker.Word(s))
	}
	for i, q := range p.Questions {
		if i > 0 {
			fmt.Fprintf(&b, "then: %s\n", firstOf(q.Question))
		}
		for j, o := range q.Options {
			fmt.Fprintf(&b, "  %d. %s\n", j+1, o)
		}
	}
	if p.Said == "" {
		b.WriteString("said: nothing yet\n")
	} else {
		b.WriteString("said:\n")
		for l := range strings.SplitSeq(p.Said, "\n") {
			b.WriteString(strings.TrimRight("  "+l, " ") + "\n")
		}
	}
	_, err = io.WriteString(w, b.String())
	return err
}

func firstOf(text string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return first
}

var readCommands = []string{"sessions", "ships", "usage", "peek"}

// handCommands act on a session: `send <who> "<text>"`, `send <who> --pick
// <n>`, `compact <who>`, `hold <who> --why "<text>"`, `release <who>`, and
// a session's life (#74): `new`, `rename <who> <name>`, `kill <who>`.
var handCommands = []string{"send", "compact", "hold", "release", "new", "rename", "kill"}

// stokerCommands are the stoker agent's own: `stoker plan` reads its plan
// on stdin, `stoker step <n> --state <s> "<text>"` logs a step to the card,
// and `stoker when` sets a trigger matchblox fires itself.
var stokerCommands = []string{"stoker plan", "stoker step", "stoker when"}

// readPlan reads a plan, one step a line (`<n>. <session>: <text>`).
// Blank lines are skipped, and so are the `asks:` and `grant:` lines an
// older brief asked for: the goes are the builder's chips.
func readPlan(r io.Reader) (stoker.PlanText, error) {
	var p stoker.PlanText
	sc := bufio.NewScanner(r)
	for i := 1; sc.Scan(); i++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "asks:") || strings.HasPrefix(line, "grant:") {
			continue
		}
		num, rest, ok1 := strings.Cut(line, ". ")
		who, text, ok2 := strings.Cut(rest, ": ")
		n, err := strconv.Atoi(num)
		who, text = strings.TrimSpace(who), strings.TrimSpace(text)
		if !ok1 || !ok2 || err != nil || who == "" || text == "" {
			return p, fmt.Errorf("line %d: %q is not `<n>. <session>: <text>`", i, line)
		}
		p.Steps = append(p.Steps, stoker.PlanStep{N: n, Session: who, Text: text})
	}
	if err := sc.Err(); err != nil {
		return p, err
	}
	if len(p.Steps) == 0 {
		return p, errors.New("the plan has no step: one a line, `<n>. <session>: <text>`")
	}
	return p, nil
}

// stokerCmdAct is the act `matchblox stoker plan|step …` asks the service
// for. The service checks it comes from the stoker's pane.
func stokerCmdAct(words []string, state, needs, rule string, stdin io.Reader, from string) (proto.Act, error) {
	a := proto.Act{Confirm: "y", From: from}
	if len(words) == 0 {
		return a, errors.New("stoker needs plan, step, when or quit: matchblox stoker plan, matchblox stoker step <n>, matchblox stoker when, matchblox stoker quit")
	}
	var body any
	switch words[0] {
	case "quit":
		return stokerQuitAct(words, "", from)
	case "plan":
		p, err := readPlan(stdin)
		if err != nil {
			return a, err
		}
		a.RecID, body = "stoker:plan", p
	case "step":
		if len(words) < 3 {
			return a, errors.New(`step needs its number and text: matchblox stoker step <n> --state <s> "<text>"`)
		}
		n, err := strconv.Atoi(words[1])
		if err != nil {
			return a, fmt.Errorf("%q is not a step number", words[1])
		}
		if state == "" {
			return a, errors.New("step needs --state doing|done|failed|waits")
		}
		a.RecID, body = "stoker:step", stoker.Entry{Step: n, State: state, Needs: needs, Rule: rule, Text: strings.Join(words[2:], " ")}
	default:
		return a, fmt.Errorf("stoker has plan, step, when and quit, not %s", words[0])
	}
	b, err := json.Marshal(body)
	if err != nil {
		return a, err
	}
	a.Text = string(b)
	return a, nil
}

// stokerQuitAct is the act `matchblox stoker quit [--chain <who>]` asks
// the service for: the host stoker's quit, or with --chain the quit of
// the stoker of who's chain (any member's name, a pane or the chain's id;
// a stoker id works too). The service finds the stoker.
func stokerQuitAct(words []string, chain, from string) (proto.Act, error) {
	a := proto.Act{RecID: "stoker:quit", Confirm: "y", From: from, Text: chain}
	if len(words) > 1 {
		return a, errors.New("quit takes no words: matchblox stoker quit [--chain <who>]")
	}
	return a, nil
}

// cliStoker runs `matchblox stoker plan|step|quit` and says what the
// service did with it. chain is quit's --chain.
func cliStoker(words []string, state, needs, rule, chain string, stdin io.Reader, w io.Writer, path string) error {
	from := os.Getenv("TMUX_PANE")
	a, err := stokerCmdAct(words, state, needs, rule, stdin, from)
	if err == nil && words[0] == "quit" {
		a, err = stokerQuitAct(words, chain, from)
	}
	if err != nil {
		return err
	}
	res, err := doAct(path, a)
	if err != nil {
		return err
	}
	if err := reportResult(w, res); err != nil {
		return err
	}
	done := stokerDone(words, state, rule)
	if res.Note != "" {
		done = res.Note
	}
	_, err = fmt.Fprintln(w, done)
	return err
}

// stokerNewAct is the act `matchblox stoker new --chain <who> [--go …]
// ["<order>"]` asks the service for: a stoker for one chain. Its gos are
// the words of --go (merges, releases, deploys, kills); with none, it has
// no go.
func stokerNewAct(words []string, chain, goes, from string) (proto.Act, error) {
	a := proto.Act{RecID: "stoker:new", Confirm: "y", From: from}
	if chain == "" {
		return a, errors.New(`stoker new needs its chain: matchblox stoker new --chain <who> ["<order>"]`)
	}
	grants, err := goesArg(goes)
	if err != nil {
		return a, err
	}
	if grants == nil {
		grants = []string{}
	}
	b, err := json.Marshal(struct {
		Chain  string   `json:"chain"`
		Words  string   `json:"words"`
		Grants []string `json:"grants"`
	}{chain, strings.Join(words[1:], " "), grants})
	if err != nil {
		return a, err
	}
	a.Text = string(b)
	return a, nil
}

// stokerOrderAct is the act `matchblox stoker order <chain> [--go …]
// "<text>"` asks the service for: an order to a chain's stoker, which
// starts one when the chain has none. With no --go it sends no goes: the
// host stoker's order then gives its own, the person's none.
func stokerOrderAct(words []string, goes, from string) (proto.Act, error) {
	a := proto.Act{RecID: "stoker:order-chain", Confirm: "y", From: from}
	if len(words) < 3 {
		return a, errors.New(`stoker order needs its chain and its order: matchblox stoker order <chain> [--go …] "<text>"`)
	}
	grants, err := goesArg(goes)
	if err != nil {
		return a, err
	}
	b, err := json.Marshal(struct {
		Chain  string   `json:"chain"`
		Words  string   `json:"words"`
		Grants []string `json:"grants,omitempty"`
	}{words[1], strings.Join(words[2:], " "), grants})
	if err != nil {
		return a, err
	}
	a.Text = string(b)
	return a, nil
}

// goesArg are the goes of --go (merges, releases, deploys, kills), each
// once; nil for none.
func goesArg(goes string) ([]string, error) {
	var grants []string
	for w := range strings.SplitSeq(goes, ",") {
		if w = strings.TrimSpace(w); w == "" {
			continue
		}
		g := strings.TrimSuffix(w, "s")
		if !slices.Contains(stoker.Goes, g) {
			return nil, fmt.Errorf("%q is no go: merges, releases, deploys or kills", w)
		}
		if !slices.Contains(grants, g) {
			grants = append(grants, g)
		}
	}
	return grants, nil
}

// cliStokerNew runs `matchblox stoker new` or `matchblox stoker order`
// and says what the service did.
func cliStokerNew(words []string, chain, goes string, w io.Writer, path string) error {
	var a proto.Act
	var err error
	if words[0] == "order" {
		a, err = stokerOrderAct(words, goes, os.Getenv("TMUX_PANE"))
	} else {
		a, err = stokerNewAct(words, chain, goes, os.Getenv("TMUX_PANE"))
	}
	if err != nil {
		return err
	}
	res, err := doAct(path, a)
	if err != nil {
		return err
	}
	if err := reportResult(w, res); err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, res.Note)
	return err
}

// whenOpts are the flags of `matchblox stoker when`.
type whenOpts struct {
	ship             int
	stage, rest, why string
	drop             string
	list             bool
}

// whenCmdAct is the act `matchblox stoker when` asks the service for: a
// trigger (--ship <n> --stage <s> or --rest <who>, then the hand: send
// <who> "<text>", compact <who>, release <who>, hold <who> --why "<text>"),
// or --drop <id>. The service checks it comes from the stoker's pane.
func whenCmdAct(words []string, o whenOpts, from string) (proto.Act, error) {
	a := proto.Act{RecID: "stoker:when", Confirm: "y", From: from}
	var body any
	switch {
	case o.drop != "" && (len(words) > 1 || o.ship != 0 || o.rest != ""):
		return a, errors.New("--drop <id> stands alone")
	case o.drop != "":
		body = struct {
			Drop string `json:"drop"`
		}{o.drop}
	case len(words) < 3:
		return a, errors.New(`when needs its hand: send <who> "<text>", compact <who>, release <who> or hold <who> --why "<text>"`)
	default:
		t := stoker.Trigger{Ship: o.ship, Stage: o.stage, Rest: o.rest, Do: words[1], Who: words[2], Text: strings.Join(words[3:], " ")}
		switch t.Do {
		case "hold":
			if len(words) > 3 {
				return a, errors.New(`hold takes its why in --why "<text>"`)
			}
			t.Text = o.why
		case "compact", "release":
			if len(words) > 3 {
				return a, fmt.Errorf("%s takes the session only", t.Do)
			}
		}
		if err := t.Check(); err != nil {
			return a, err
		}
		body = t
	}
	b, err := json.Marshal(body)
	if err != nil {
		return a, err
	}
	a.Text = string(b)
	return a, nil
}

// writeTriggers prints the run's triggers that have not fired, one a line.
func writeTriggers(w io.Writer, doc state.Doc) error {
	var ts []stoker.Trigger
	if doc.Stoker != nil {
		ts = doc.Stoker.Triggers
	}
	if len(ts) == 0 {
		_, err := fmt.Fprintln(w, "no trigger waits")
		return err
	}
	for _, t := range ts {
		if _, err := fmt.Fprintf(w, "%s  when %s → %s\n", t.ID, t.Event(), t.Action()); err != nil {
			return err
		}
	}
	return nil
}

// cliWhen runs `matchblox stoker when`: --list reads the triggers, every
// other form asks the service.
func cliWhen(words []string, o whenOpts, w io.Writer, path string) error {
	if o.list {
		doc, err := readDoc(path, staleAfter)
		if err != nil {
			return err
		}
		return writeTriggers(w, doc)
	}
	a, err := whenCmdAct(words, o, os.Getenv("TMUX_PANE"))
	if err != nil {
		return err
	}
	res, err := doAct(path, a)
	if err != nil {
		return err
	}
	if err := reportResult(w, res); err != nil {
		return err
	}
	line := "the trigger is set: matchblox runs it at its event"
	if o.drop != "" {
		line = o.drop + " is dropped"
	}
	_, err = fmt.Fprintln(w, line)
	return err
}

// stokerDone is the line a stoker command prints when the service took it.
func stokerDone(words []string, state, rule string) string {
	switch words[0] {
	case "plan":
		return "the plan is on the card"
	case "quit":
		return "the stoker agent and its tmux session are ended"
	}
	if len(words) < 2 {
		return state
	}
	line := fmt.Sprintf("step %s logged: %s", words[1], state)
	if rule != "" {
		line += fmt.Sprintf(" (rule %q)", rule)
	}
	return line
}

// positionals takes the words a hand command was given, with its flags
// before or after them (`stoker step 3 --state done`). Only a word that
// names one of its flags is a flag: "-1 is wrong" is a word, and every
// word after -- is one.
func positionals(fl *flag.FlagSet, args []string) ([]string, error) {
	var words []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return append(words, args[i+1:]...), nil
		}
		f := flagOf(fl, a)
		if f == nil {
			words = append(words, a)
			continue
		}
		n := 2 // the flag and its value
		if b, ok := f.Value.(interface{ IsBoolFlag() bool }); strings.Contains(a, "=") || ok && b.IsBoolFlag() {
			n = 1
		}
		if i+n > len(args) {
			return nil, fmt.Errorf("flag needs an argument: %s", a)
		}
		if err := fl.Parse(args[i : i+n]); err != nil {
			return nil, err
		}
		i += n - 1
	}
	return words, nil
}

// flagOf is the flag a word names (-why, --why, --why=x); nil: a word.
func flagOf(fl *flag.FlagSet, a string) *flag.Flag {
	name, ok := strings.CutPrefix(a, "-")
	if !ok {
		return nil
	}
	name = strings.TrimPrefix(name, "-")
	name, _, _ = strings.Cut(name, "=")
	if name == "" {
		return nil
	}
	return fl.Lookup(name)
}

// handAct is the act a hand command asks the service for. The service
// holds every guard; the command only names the session and the words.
func handAct(doc state.Doc, cmd string, words []string, pick int, why, from string) (proto.Act, error) {
	if len(words) == 0 {
		return proto.Act{}, fmt.Errorf("%s needs a session: matchblox %s <who>", cmd, cmd)
	}
	sess, err := resolve(doc, words[0])
	if errors.Is(err, errNoSession) && cmd == "send" {
		sess, err = waitingMate(doc, words[0])
	}
	if err != nil {
		return proto.Act{}, err
	}
	text := strings.Join(words[1:], " ")
	a := proto.Act{Confirm: "y", From: from}
	switch cmd {
	case "send":
		switch {
		case pick > 0 && text != "":
			return a, errors.New("send takes words or --pick, not both")
		case pick > 0:
			return pickAct(a, sess, pick)
		case text == "":
			return a, errors.New(`send needs words: matchblox send <who> "<text>", or - to send standard input`)
		}
		a.RecID, a.Text = "message:"+sess.Pane, text
	case "compact":
		a.RecID = "compact:" + sess.Pane
	case "hold":
		if why == "" {
			return a, errors.New(`hold needs its reason: matchblox hold <who> --why "<text>"`)
		}
		a.RecID, a.Text = "hold:"+sess.Pane, why
	case "release":
		a.RecID = "release:" + sess.Pane
	}
	return a, nil
}

// pickAct answers the one question a session asks with its n-th option.
func pickAct(a proto.Act, sess sample.Session, n int) (proto.Act, error) {
	ask := sess.Ask
	switch {
	case ask == nil:
		return a, fmt.Errorf("%s asks no question", sess.Name)
	case len(ask.Questions) != 1:
		return a, fmt.Errorf("%s asks %d questions: answer them in its pane", sess.Name, len(ask.Questions))
	case n > len(ask.Questions[0].Options):
		return a, fmt.Errorf("%s offers %d options, not %d", sess.Name, len(ask.Questions[0].Options), n)
	}
	body, err := json.Marshal(said.Answer{ID: ask.ID, Choices: []said.Choice{{Picks: []int{n}}}})
	if err != nil {
		return a, err
	}
	a.RecID, a.Text = "pick:"+sess.Pane, string(body)
	return a, nil
}

// maxStdin bounds what send reads from standard input, in bytes: more than
// the longest message the service takes, which counts characters.
const maxStdin = 1 << 20

// sendWords are the words of a send, with the text of stdin for a "-" that
// is all it sends.
func sendWords(words []string, stdin io.Reader) ([]string, error) {
	if len(words) != 2 || words[1] != "-" {
		return words, nil
	}
	b, err := io.ReadAll(io.LimitReader(stdin, maxStdin+1))
	switch {
	case err != nil:
		return nil, fmt.Errorf("send: standard input: %w", err)
	case len(b) > maxStdin:
		return nil, errors.New("send: standard input is too long for a message")
	case !utf8.Valid(b): // JSON would change it on its way
		return nil, errors.New("send: standard input is not UTF-8 text")
	}
	text, cut := strings.CutSuffix(string(b), "\n") // the end of what a command prints
	if cut {
		text = strings.TrimSuffix(text, "\r")
	}
	return []string{words[0], text}, nil
}

// cliReadMessage prints the text of the message words names, and nothing
// else.
func cliReadMessage(words []string, w io.Writer, path string) error {
	if len(words) != 1 {
		return errors.New("read needs one message: matchblox read <id>")
	}
	res, err := doAct(path, proto.Act{RecID: proto.ReadPrefix + words[0], From: os.Getenv("TMUX_PANE")})
	if err == nil && res.Err != "" {
		err = errors.New(res.Err)
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", words[0], err)
	}
	_, err = io.WriteString(w, res.Text)
	return err
}

// cliHand runs one hand command: it reads the sessions, asks the service
// for the act and reports what the service says.
func cliHand(cmd string, words []string, pick int, why string, stdin io.Reader, w io.Writer, path string) error {
	if cmd == "send" {
		var err error
		if words, err = sendWords(words, stdin); err != nil {
			return err
		}
	}
	doc, err := readDoc(path, staleAfter)
	if err != nil {
		return err
	}
	a, err := handAct(doc, cmd, words, pick, why, os.Getenv("TMUX_PANE"))
	if err != nil {
		return err
	}
	res, err := doAct(path, a)
	return handOutcome(w, cmd, words[0], res, err)
}

// handOutcome says what became of a hand's act, naming the command:
// typed (and the keys), typed without its Enter, refused with why, not
// typed, or not known, when the service took the act and never answered.
func handOutcome(w io.Writer, cmd, who string, res proto.Result, err error) error {
	name := cmd + " " + who
	done := "it ran"
	if cmd == "send" {
		done = "it was typed"
	}
	switch {
	case errors.Is(err, errNoResult) && cmd == "send":
		return fmt.Errorf("%s: not known whether %s: peek %s before you send again", name, done, who)
	case errors.Is(err, errNoResult) && cmd == "merge":
		return fmt.Errorf("%s: not known whether it merged: matchblox ships shows it", name)
	case errors.Is(err, errNoResult):
		return fmt.Errorf("%s: not known whether %s: peek %s before you try again", name, done, who)
	case err != nil && cmd == "send":
		return fmt.Errorf("%s: not typed: %w", name, err)
	case err != nil:
		return fmt.Errorf("%s: did not run: %w", name, err)
	}
	var out bytes.Buffer
	if err := reportResult(&out, res); err != nil {
		if cmd == "send" && len(res.Ran) > 0 {
			// The text went, and a guard or tmux stopped the Enter: a send
			// again would type it twice.
			return fmt.Errorf("%s: typed, not sent (Enter not pressed): %w", name, err)
		}
		return fmt.Errorf("%s: refused: %w", name, err)
	}
	switch {
	case cmd == "send" && len(res.Ran) > 0:
		if _, err := fmt.Fprintf(w, "%s: typed\n", name); err != nil {
			return err
		}
		if res.Note != "" && res.Note != "sent" { // what the line went without
			if _, err := fmt.Fprintln(w, res.Note); err != nil {
				return err
			}
		}
	case cmd == "send" && res.Note != "":
		// Nothing was typed: the service kept the line, and its note says where.
		if _, err := fmt.Fprintln(w, res.Note); err != nil {
			return err
		}
	}
	_, err = w.Write(out.Bytes())
	return err
}

// reportResult is a nil error when the act ran or was already done, and the
// service's own words when it was refused or a guard stopped it.
func reportResult(w io.Writer, res proto.Result) error {
	switch {
	case res.Err != "":
		return errors.New(res.Err)
	case len(res.Skipped) == 1 && res.Skipped[0] == "already done":
		_, err := fmt.Fprintln(w, "already done")
		return err
	case len(res.Skipped) > 0:
		return errors.New(strings.Join(res.Skipped, "; "))
	}
	for _, argv := range res.Ran {
		if _, err := fmt.Fprintln(w, strings.Join(argv, " ")); err != nil {
			return err
		}
	}
	return nil
}

const actWait = 30 * time.Second

// doAct sends one act to the running service and waits for its result.
func doAct(path string, a proto.Act) (proto.Result, error) { return doActFor(path, a, actWait) }

func doActFor(path string, a proto.Act, wait time.Duration) (proto.Result, error) {
	return doActWatching(path, a, wait, nil)
}

// actWatch is what a switch watches while its act runs: the record refresh
// of pane. When the snapshot shows it, w is told, arm is called, and an
// interrupt sends switchnow once.
type actWatch struct {
	pane      string
	w         io.Writer
	interrupt <-chan os.Signal
	arm       func()
	disarm    func()
}

// doActWatching is doActFor that also watches the snapshots for watch's
// record refresh. A nil watch watches nothing.
func doActWatching(path string, a proto.Act, wait time.Duration, watch *actWatch) (proto.Result, error) {
	return doActAs(path, proto.Hello{Version: proto.Version, Binary: version, Client: proto.ClientCLI}, a, wait, watch)
}

// doActAs is doActWatching that says hello as h.
func doActAs(path string, h proto.Hello, a proto.Act, wait time.Duration, watch *actWatch) (proto.Result, error) {
	c, err := transport.Dial(path, time.Second)
	if err != nil {
		return proto.Result{}, errNotRunning
	}
	defer c.Close()
	timer := time.AfterFunc(wait, func() { c.Close() })
	defer timer.Stop()
	if err := c.Send(proto.KindHello, "", h); err != nil {
		return proto.Result{}, errNotRunning
	}
	const id = "cli"
	sent, told, ended := false, false, false
	if watch != nil {
		done := make(chan struct{})
		defer close(done)
		go func() {
			select {
			case <-watch.interrupt:
				watch.disarm()
				_ = c.Send(proto.KindAct, "cli-now", proto.Act{RecID: proto.SwitchNowPrefix + watch.pane, From: a.From})
			case <-done:
			}
		}()
	}
	for {
		env, err := c.Recv()
		if err != nil {
			if sent {
				return proto.Result{}, errNoResult
			}
			return proto.Result{}, errNotSent
		}
		switch env.Kind {
		case proto.KindHello:
			var h proto.Hello
			if json.Unmarshal(env.Body, &h) != nil || h.Version != proto.Version {
				return proto.Result{}, errors.New("the service speaks another version: restart it")
			}
			if !sent {
				sent = true
				if err := c.Send(proto.KindAct, id, a); err != nil {
					return proto.Result{}, errNoResult // part of it may have gone
				}
			}
		case proto.KindSnapshot:
			var st proto.State
			if watch == nil || !sent || ended || json.Unmarshal(env.Body, &st) != nil {
				break
			}
			i := slices.IndexFunc(st.Refreshes, func(r proto.Refresh) bool { return r.Pane == watch.pane })
			switch {
			case i >= 0 && !told:
				told = true
				watch.arm()
				_, _ = fmt.Fprintf(watch.w, "%s writes its task record first; Ctrl-C switches now\n", st.Refreshes[i].Name)
			case i < 0 && told:
				ended = true
				watch.disarm()
			}
		case proto.KindResult:
			var res proto.Result
			if env.ID == id && json.Unmarshal(env.Body, &res) == nil {
				return res, nil
			}
		}
	}
}

// chainAct is the act `chain` asks for: join a team by its name, or the
// team of a match (a team's name wins over a match's), take no chains
// (--off), take them again (--on), or rename a team (rename <chain> <name>).
func chainAct(doc state.Doc, words []string, off, on bool, from string) (proto.Act, error) {
	a := proto.Act{Confirm: "y", From: from}
	switch {
	case off && on:
		return a, errors.New("chain takes --off or --on, not both")
	case (off || on) && len(words) > 0:
		return a, errors.New("chain --off and --on take no session")
	case off:
		a.RecID = proto.ChainPrefix + "off"
	case on:
		a.RecID = proto.ChainPrefix + "on"
	case len(words) > 0 && words[0] == "rename" && len(words) != 1:
		if len(words) != 3 {
			return a, errors.New("rename takes a chain and its new name: matchblox chain rename <chain> <name>")
		}
		if err := proto.CheckName(words[2]); err != nil {
			return a, err
		}
		a.RecID = proto.ChainPrefix + "rename:" + words[1] + "=" + words[2]
	case len(words) != 1:
		return a, errors.New("chain takes one session: matchblox chain <who>")
	case doc.Chains != nil && slices.ContainsFunc(doc.Chains.Chains, func(c chains.Chain) bool { return c.Name == words[0] }):
		a.RecID = proto.ChainPrefix + "@" + words[0]
	default:
		sess, err := resolve(doc, words[0])
		if err != nil {
			return a, err
		}
		a.RecID = proto.ChainPrefix + sess.Pane
	}
	return a, nil
}

var errChainNeedsPane = errors.New("chain needs a match: run it from an agent's pane")

// cliChain asks or accepts a chain, renames one, switches the notices, or, with no
// words, lists the chain of the pane it runs in.
func cliChain(words []string, off, on, asJSON bool, w io.Writer, path string) error {
	from := os.Getenv("TMUX_PANE")
	if from == "" && (len(words) == 0 || words[0] != "rename") { // the person renames from any terminal
		return errChainNeedsPane
	}
	var doc state.Doc
	if len(words) > 0 || !off && !on { // --off and --on name no session and list nothing
		var err error
		if doc, err = readDoc(path, staleAfter); err != nil {
			return err
		}
	}
	if len(words) == 0 && !off && !on {
		return writeChain(w, doc, from, asJSON)
	}
	a, err := chainAct(doc, words, off, on, from)
	if err != nil {
		return err
	}
	return chainOutcome(w, path, a)
}

// unchainAct is the act `unchain` asks for: leave the only team, the team
// named, or every team (--all).
func unchainAct(words []string, all bool, from string) (proto.Act, error) {
	a := proto.Act{RecID: proto.ChainPrefix + "-", Confirm: "y", From: from}
	switch {
	case len(words) > 1 || all && len(words) > 0:
		return a, errors.New("unchain takes one chain: matchblox unchain [<chain>|--all]")
	case all:
		a.RecID += "*"
	case len(words) == 1:
		a.RecID += "@" + words[0]
	}
	return a, nil
}

// cliUnchain leaves a team of the pane it runs in.
func cliUnchain(words []string, all bool, w io.Writer, path string) error {
	from := os.Getenv("TMUX_PANE")
	if from == "" {
		return errChainNeedsPane
	}
	a, err := unchainAct(words, all, from)
	if err != nil {
		return err
	}
	return chainOutcome(w, path, a)
}

func chainOutcome(w io.Writer, path string, a proto.Act) error {
	res, err := doAct(path, a)
	switch {
	case errors.Is(err, errNoResult):
		return errors.New("not known whether the chain changed: run matchblox chain")
	case err != nil:
		return err
	case res.Err != "":
		return errors.New(res.Err)
	}
	_, err = fmt.Fprintln(w, res.Note)
	return err
}

type chainMemberJSON struct {
	Name string `json:"name"`
	Pane string `json:"pane"`
	Repo string `json:"repo"`
}

type chainTeamJSON struct {
	Name    string            `json:"name"`
	Members []chainMemberJSON `json:"members"`
}

// writeChain lists each team pane is in, with its members.
func writeChain(w io.Writer, doc state.Doc, pane string, asJSON bool) error {
	session := func(m chains.Member) (sample.Session, bool) {
		i := slices.IndexFunc(doc.Sessions, func(s sample.Session) bool { return s.Pane == m.Pane })
		if i < 0 {
			return sample.Session{}, false
		}
		return doc.Sessions[i], true
	}
	teams := []chainTeamJSON{}
	var lines []string
	if doc.Chains != nil {
		for _, c := range doc.Chains.Chains {
			if !slices.ContainsFunc(c.Members, func(m chains.Member) bool { return m.Pane == pane }) {
				continue
			}
			t := chainTeamJSON{Name: c.Name, Members: []chainMemberJSON{}}
			lines = append(lines, c.Name+":")
			for _, m := range c.Members {
				name := m.Pane
				s, ok := session(m)
				if ok {
					name = s.Name
				}
				repo := repoName(doc, s.Cwd)
				t.Members = append(t.Members, chainMemberJSON{name, m.Pane, repo})
				line := "  " + name + " " + m.Pane
				if repo != "" {
					line += " in " + repo
				}
				lines = append(lines, line)
			}
			teams = append(teams, t)
		}
	}
	if asJSON {
		return json.NewEncoder(w).Encode(struct {
			Chains []chainTeamJSON `json:"chains"`
		}{teams})
	}
	if len(lines) == 0 {
		lines = []string{"not in a chain. To join one, run: matchblox chain <who>"}
	}
	_, err := fmt.Fprintln(w, strings.Join(lines, "\n"))
	return err
}
