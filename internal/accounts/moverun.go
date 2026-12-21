package accounts

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"
)

// MoveRun is the hidden command that a moved session's pane runs.
const MoveRun = "move-run"

// moveSettle is how long the agent of a move must run before it counts as
// moved: one that ends sooner, with an error, goes back.
const moveSettle = 10 * time.Second

// Move is a session's move to another account, as its pane carries it out
// once the old agent has ended: the copy is made complete, and the agent
// goes on with the conversation on the new account, or on the old one when
// that fails.
type Move struct {
	Conversation string   `json:"conversation"`
	From         string   `json:"from"` // the config folders
	To           string   `json:"to"`
	FromName     string   `json:"from_name"`
	ToName       string   `json:"to_name"`
	New          []string `json:"new"` // the commands that resume it
	Old          []string `json:"old"`
	Report       string   `json:"report"` // the file a move that went back writes why to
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
	return m.run(os.Stdin, os.Stdout, os.Stderr, moveSettle)
}

func (m Move) run(in io.Reader, out, errOut io.Writer, settle time.Duration) int {
	// The agent has the terminal's signals; this process only waits for it.
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGQUIT)
	defer signal.Stop(sigs)
	agent := func(argv []string) (int, time.Duration) {
		cmd := exec.Command(argv[0], argv[1:]...) //nolint:gosec // the service wrote the command
		cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, errOut
		began := time.Now()
		err := cmd.Run()
		if err != nil && cmd.ProcessState == nil {
			fmt.Fprintln(errOut, "matchblox:", err)
			return 127, 0
		}
		return cmd.ProcessState.ExitCode(), time.Since(began)
	}

	why := ""
	if err := CopyConversation(m.From, m.To, m.Conversation, time.Now()); err != nil {
		why = "the conversation did not copy: " + err.Error()
	} else {
		code, ran := agent(m.New)
		if code == 0 || ran >= settle {
			return code
		}
		why = fmt.Sprintf("claude ended at once on %s (exit %d)", m.ToName, code)
	}
	why += ": the conversation goes on on " + m.FromName
	fmt.Fprintln(errOut, "matchblox:", why)
	if err := os.WriteFile(m.Report, []byte(why), 0o600); err != nil {
		fmt.Fprintln(errOut, "matchblox:", err)
	}
	code, ran := agent(m.Old)
	if code != 0 && ran < settle {
		// The pane closes with this process: the way on stays on the screen
		// until a key.
		fmt.Fprintf(errOut, "matchblox: it ended there too (exit %d). Go on with: claude --resume %s\nEnter closes this pane.\n", code, m.Conversation)
		_, _ = in.Read(make([]byte, 1))
	}
	return code
}
