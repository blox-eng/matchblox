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
// no agent starts: the move says why, and the person picks how to go on.
type Move struct {
	Conversation string   `json:"conversation"`
	Home         string   `json:"home"`    // the user's home: the conversation is kept in its .claude
	Project      string   `json:"project"` // the conversation's folder under projects
	From         string   `json:"from"`    // the config folders
	To           string   `json:"to"`
	FromName     string   `json:"from_name"`
	ToName       string   `json:"to_name"`
	New          []string `json:"new"`     // the command that resumes it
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
	if len(m.New) == 0 {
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
	// The pane closes with this process. Unless the service keeps it, why
	// the agent did not start and how to go on stay on the screen until a
	// key.
	failed := func(why string, wait bool) {
		tell(errOut, "the session did not start on "+m.ToName+": "+why)
		if err := os.WriteFile(m.Report, []byte(why), 0o600); err != nil {
			tell(errOut, err.Error())
		}
		tell(errOut, "go on with: claude --resume "+m.Conversation)
		if wait {
			tell(errOut, "Enter closes this pane.")
			_, _ = in.Read(make([]byte, 1))
		}
	}

	if !waitEnd(m.OldPID, m.OldStart, limit.end) {
		// The old agent may still write: its pane takes no other start.
		failed(fmt.Sprintf("the agent on %s has not ended (pid %d): end it first", m.FromName, m.OldPID), true)
		return 1
	}
	// The service reads each word as one line.
	oneLine := func(err error) string { return strings.ReplaceAll(err.Error(), "\n", "; ") }
	note := ""
	if err := m.share(); errors.Is(err, ErrBothKept) {
		note = oneLine(err)
		tell(errOut, note)
	} else if err != nil {
		failed(fmt.Sprintf("the conversation is not shared with %s: %s", m.ToName, oneLine(err)), !m.Stays)
		return 1
	}
	code, up := m.agent(in, out, errOut, limit, note)
	if up || code == 0 {
		return code
	}
	why := fmt.Sprintf("claude ended at once (exit %d)", code)
	if note != "" {
		why += "; " + note
	}
	failed(why, !m.Stays)
	return code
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

// agent runs the new agent in this terminal until it ends, and tells if it
// was up: Claude Code writes sessions/<pid>.json in its config folder as it
// starts, before it opens the conversation, so it has to stay for a while
// after that; one that ran for settle counts too. It makes the file Up
// then, or when the agent ended well, with note in it.
func (m Move) agent(in io.Reader, out, errOut io.Writer, limit moveTimes, note string) (code int, up bool) {
	cmd := exec.Command(m.New[0], m.New[1:]...) //nolint:gosec // the service wrote the command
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
		if up = true; !said {
			said = true
			if err := os.WriteFile(m.Up, []byte(note), 0o600); err != nil {
				tell(errOut, err.Error())
			}
		}
	}
	var seen time.Time // when the agent's file was there first
	file := filepath.Join(m.To, "sessions", strconv.Itoa(cmd.Process.Pid)+".json")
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
	runs := func() bool {
		if p, ok := (procfs.FS{Root: "/proc"}).Proc(pid); ok && start != 0 && p.StartTime != start {
			return false // another process has the pid now
		}
		return recovery.Running(pid)
	}
	began, asked := time.Now(), false
	for runs() {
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
