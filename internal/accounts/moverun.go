package accounts

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/blox-eng/matchblox/internal/procfs"
	"github.com/blox-eng/matchblox/internal/recovery"
)

// MoveRun is the hidden command that a moved session's pane runs.
const MoveRun = "move-run"

// moveTimes bound a move: an agent that never says it is up counts as up
// after settle, one that says so has to stay for steady, and the old one has
// end to end.
type moveTimes struct{ settle, steady, end time.Duration }

var moveLimits = moveTimes{settle: 10 * time.Second, steady: 3 * time.Second, end: 20 * time.Second}

// MoveLimit is how long a move can take to say what came of it.
const MoveLimit = 45 * time.Second

// Move is a session's move to another account, as its pane carries it out
// once the old agent has ended: the conversation goes into the agent's
// home, and the agent goes on with it on the new account. When that fails
// no agent starts by itself: the move says why, and the person picks how
// to go on, in the pane when no record of the service keeps it.
type Move struct {
	Conversation string   `json:"conversation"`
	Home         string   `json:"home"`    // the user's home: the conversation is kept in its .claude
	Project      string   `json:"project"` // the conversation's folder under projects
	From         string   `json:"from"`    // the config folders
	To           string   `json:"to"`
	FromName     string   `json:"from_name"`
	ToName       string   `json:"to_name"`
	New          []string `json:"new"`     // the command that resumes it
	Old          []string `json:"old"`     // the one that resumes it on From, only when the person asks in the pane
	OldPID       int      `json:"old_pid"` // the agent the move takes over from
	OldStart     uint64   `json:"old_start"`
	Report       string   `json:"report"` // the file a move that did not start writes why to
	Stays        bool     `json:"stays"`  // the service keeps the pane when this ends: a failure waits for no key
	Up           string   `json:"up"`     // the file it makes once the agent is up on To, with what it has to add
}

// Save writes m for RunMove, readable by its owner only.
func (m Move) Save(path string) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

// loadMove reads a move and takes its file away: it runs once.
func loadMove(path string) (Move, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Move{}, err
	}
	var m Move
	if err := json.Unmarshal(b, &m); err != nil {
		return Move{}, err
	}
	if len(m.New) == 0 || len(m.Old) == 0 {
		return Move{}, errors.New("the move names no command")
	}
	if m.Home == "" {
		return Move{}, errors.New("the move names no home")
	}
	if !ConversationID(m.Conversation) {
		return Move{}, fmt.Errorf("%q is no conversation id", m.Conversation)
	}
	return m, os.Remove(path)
}

// RunMove carries out the move saved at path in this terminal, and returns
// the exit status of its agent.
func RunMove(path string) int {
	m, err := loadMove(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "matchblox:", err)
		return 1
	}
	return m.run(os.Stdin, os.Stdout, os.Stderr, moveLimits)
}

// tell says text in the pane. A pane that takes no text has nobody to tell.
func tell(w io.Writer, text string) { _, _ = fmt.Fprintln(w, "matchblox: "+text) }

func (m Move) run(in io.Reader, out, errOut io.Writer, limit moveTimes) int {
	// The agent has the terminal's signals; this process only waits for it.
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGQUIT)
	defer signal.Stop(sigs)
	// The pane closes with this process: what it says stays on the screen
	// until a key, unless the service keeps the pane.
	failed := func(on, why string) { tell(errOut, "the session did not start on "+on+": "+why) }
	report := func(why string) {
		if err := os.WriteFile(m.Report, []byte(why), 0o600); err != nil {
			tell(errOut, err.Error())
		}
	}

	// The service reads each word as one line.
	oneLine := func(err error) string { return strings.ReplaceAll(err.Error(), "\n", "; ") }
	// The service waits for the first word only: later tries write none.
	mark := m.Up
	onNew := func() (code int, why string) {
		note := ""
		if err := m.share(); errors.Is(err, ErrBothKept) {
			note = oneLine(err)
			tell(errOut, note)
		} else if err != nil {
			return 1, fmt.Sprintf("the conversation is not shared with %s: %s", m.ToName, oneLine(err))
		}
		if code, why = endedAtOnce(m.agent(m.New, m.To, mark, note, in, out, errOut, limit)); why != "" && note != "" {
			why += "; " + note
		}
		return code, why
	}
	on := m.ToName
	read := func() (string, bool) { return readLine(in) }
	var code int
	var why string
	first := true
	if waitEnd(m.OldPID, m.OldStart, limit.end) {
		code, why = onNew()
	} else {
		// The old agent may still write: its pane offers no start, and names
		// no resume, which would be a second agent on the conversation.
		code, why = 1, fmt.Sprintf("the agent on %s has not ended (pid %d): end it first", m.FromName, m.OldPID)
		failed(m.ToName, why)
		report(why)
		if m.Stays {
			return 1 // the record's acts find the pane free
		}
		// Nobody but this pane knows the conversation of a console's
		// switch: it waits for the old agent, with no limit, and then asks.
		first, mark = false, ""
		tell(errOut, fmt.Sprintf("kill %d ends it. This pane asks how to go on once it has ended. Enter closes this pane.", m.OldPID))
		if read = m.untilOldEnded(in); read == nil {
			return 1
		}
		tell(errOut, "the agent on "+m.FromName+" has ended.")
		if err := m.share(); errors.Is(err, ErrBothKept) {
			tell(errOut, oneLine(err))
		} else if err != nil {
			tell(errOut, fmt.Sprintf("the conversation is not shared with %s: %s", m.ToName, oneLine(err)))
		}
	}
	for said := !first; why != ""; first, said = false, false {
		if !said {
			failed(on, why)
		}
		if m.inHome() {
			tell(errOut, "go on with: claude --resume "+m.Conversation)
		} else {
			tell(errOut, "the conversation is still on "+m.FromName)
		}
		if first {
			report(why)
			mark = ""
		}
		if m.Stays {
			break // the record's acts find the pane free
		}
		switch m.ask(read, errOut) {
		case 'o':
			on = m.FromName
			code, why = endedAtOnce(m.agent(m.Old, m.From, "", "", in, out, errOut, limit))
		case 'n':
			on = m.ToName
			code, why = onNew()
		default:
			return code
		}
	}
	return code
}

// untilOldEnded waits, with no limit, until the old agent has ended, and
// gives how to read the pane's next line: one read of the terminal is in
// flight by then, and the first answer comes from it. It gives nil when
// the person closed the pane first, with Enter alone or by closing the
// input. Other keys start nothing while the old agent runs.
func (m Move) untilOldEnded(in io.Reader) (read func() (string, bool)) {
	type typed struct {
		line string
		ok   bool
	}
	lines := make(chan typed, 1)
	next := func() {
		go func() {
			line, ok := readLine(in)
			lines <- typed{line, ok}
		}()
	}
	next()
	look := time.NewTicker(50 * time.Millisecond)
	defer look.Stop()
	for runs(m.OldPID, m.OldStart) {
		select {
		case l := <-lines:
			if !l.ok || strings.TrimSpace(l.line) == "" {
				return nil
			}
			next()
		case <-look.C:
		}
	}
	inFlight := true
	return func() (string, bool) {
		if inFlight {
			inFlight = false
			l := <-lines
			return l.line, l.ok
		}
		return readLine(in)
	}
}

// endedAtOnce is why an agent that ended with code was not up: "" when it
// was, or ended well.
func endedAtOnce(code int, up bool) (int, string) {
	if up || code == 0 {
		return code, ""
	}
	return code, fmt.Sprintf("claude ended at once (exit %d)", code)
}

// ask asks in the pane how to go on, until the answer is one it knows: 'o'
// for the old account, 'n' for the new one, and 0 to close the pane, for
// Enter alone and for an input that is closed. Nothing starts without it.
func (m Move) ask(read func() (string, bool), errOut io.Writer) byte {
	for {
		tell(errOut, fmt.Sprintf("o then Enter starts it again on %s · n then Enter tries %s again · Enter closes this pane.", m.FromName, m.ToName))
		line, ok := read()
		switch line = strings.TrimSpace(line); {
		case !ok || line == "":
			return 0
		case line == "o" || line == "n":
			return line[0]
		}
	}
}

// readLine reads one line a byte at a time, so the next agent finds the
// rest of the input. A terminal an agent left raw ends a line with a
// return. ok is false for an input that is closed.
func readLine(in io.Reader) (line string, ok bool) {
	var b [1]byte
	for {
		if n, err := in.Read(b[:]); n == 0 && err != nil {
			return line, false
		} else if n == 0 {
			continue
		}
		if b[0] == '\n' || b[0] == '\r' {
			return line, true
		}
		line += string(b[:])
	}
}

// inHome tells whether the conversation is a file in the agent's home,
// where a plain resume finds it.
func (m Move) inHome() bool {
	fi, err := os.Lstat(filepath.Join(DefaultDir(m.Home, "claude"), "projects", m.Project, m.Conversation+".jsonl"))
	return err == nil && fi.Mode().IsRegular()
}

// share moves the conversation into the agent's home and gives the new
// account a link to it. The old agent has ended: nothing writes the file.
// The default's folder is the home itself, and has nothing to move or link.
func (m Move) share() error {
	def := DefaultDir(m.Home, "claude")
	var kept error
	for _, step := range []struct {
		folder string
		do     func(home, folder, project, id string) error
	}{{m.From, ShareConversation}, {m.To, LinkConversation}} {
		if filepath.Clean(step.folder) == def {
			continue
		}
		err := step.do(m.Home, step.folder, m.Project, m.Conversation)
		if err != nil && !errors.Is(err, ErrBothKept) {
			return err
		}
		kept = errors.Join(kept, err)
	}
	return kept
}

// agent runs argv in this terminal until it ends, and tells if it was up:
// Claude Code writes sessions/<pid>.json in its config folder as it starts,
// before it opens the conversation, so it has to stay for a while after
// that; one that ran for settle counts too. It makes the file mark then, or
// when the agent ended well, with note in it; with no mark it makes none.
func (m Move) agent(argv []string, folder, mark, note string, in io.Reader, out, errOut io.Writer, limit moveTimes) (code int, up bool) {
	cmd := exec.Command(argv[0], argv[1:]...) //nolint:gosec // the service wrote the command
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, errOut
	began := time.Now()
	if err := cmd.Start(); err != nil {
		tell(errOut, err.Error())
		return 127, false
	}
	ended := make(chan struct{})
	go func() {
		_ = cmd.Wait() // its status is read below
		close(ended)
	}()
	said := false
	markUp := func() {
		if up = true; mark != "" && !said {
			said = true
			if err := os.WriteFile(mark, []byte(note), 0o600); err != nil {
				tell(errOut, err.Error())
			}
		}
	}
	var seen time.Time // when the agent's file was there first
	file := filepath.Join(folder, "sessions", strconv.Itoa(cmd.Process.Pid)+".json")
	look := time.NewTicker(100 * time.Millisecond)
	defer look.Stop()
	for {
		select {
		case <-ended:
			if code = cmd.ProcessState.ExitCode(); code == 0 {
				markUp()
			}
			return code, up
		case <-look.C:
			if up {
				continue
			}
			// An older process of this pid can have left its file.
			if fi, err := os.Stat(file); seen.IsZero() && err == nil && fi.ModTime().After(began.Add(-time.Second)) {
				seen = time.Now()
			}
			if !seen.IsZero() && time.Since(seen) >= limit.steady || time.Since(began) >= limit.settle {
				markUp()
			}
		}
	}
}

// waitEnd waits until process pid that began at start (0: not known) has
// ended, up to limit: an agent whose pane is gone still writes the end of
// its turn. One that takes over a third of that is asked to end.
func waitEnd(pid int, start uint64, limit time.Duration) bool {
	if pid <= 0 {
		return true
	}
	began, asked := time.Now(), false
	for runs(pid, start) {
		switch waited := time.Since(began); {
		case waited >= limit:
			return false
		case waited >= limit/3 && !asked:
			asked = true
			if p, err := os.FindProcess(pid); err == nil {
				_ = p.Signal(syscall.SIGTERM)
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	return true
}

// runs tells whether process pid that began at start (0: not known) has
// not ended.
func runs(pid int, start uint64) bool {
	if pid <= 0 {
		return false
	}
	if p, ok := (procfs.FS{Root: "/proc"}).Proc(pid); ok && start != 0 && p.StartTime != start {
		return false // another process has the pid now
	}
	return recovery.Running(pid)
}
