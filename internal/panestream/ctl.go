package panestream

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"

	"github.com/blox-eng/matchblox/internal/mux"
)

// outputCap bounds the output a Ctl holds for a reader that falls behind.
const outputCap = 1 << 20

var errEnded = errors.New("tmux control client ended")

// Ctl is one tmux control-mode client, attached to a pane's session without
// sizing its windows, that carries that pane's output and runs commands in
// order with it.
type Ctl struct {
	pane    string
	cmd     *exec.Cmd
	in      io.Writer
	run     sync.Mutex
	replies chan reply
	out     chan []byte
	paused  chan struct{}
	changed chan struct{}
	ended   chan struct{}
	closed  chan struct{}
	close   sync.Once

	mu      sync.Mutex
	pending []byte
	more    chan struct{}
}

type reply struct {
	text string
	err  error
}

// Open attaches a control client to the session of pane on server ("": the
// builder's). It attaches to the session, never the pane: a pane target
// makes its window current for every client of the session.
func Open(ctx context.Context, server, pane string) (*Ctl, error) {
	argv := append(mux.Command(server, "-u"), "display-message", "-p", "-t", pane, "#{session_id}")
	id, err := exec.CommandContext(ctx, argv[0], argv[1:]...).Output() //nolint:gosec // argv built here, never a shell string
	if err != nil {
		return nil, fmt.Errorf("tmux display-message -t %s: %w", pane, err)
	}
	argv = append(mux.Command(server, "-u", "-C"), "attach-session", "-t", strings.TrimSpace(string(id)), "-f", "ignore-size")
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // argv built here, never a shell string
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("tmux -C attach-session: %w", err)
	}
	c := &Ctl{
		pane:    pane,
		cmd:     cmd,
		in:      in,
		replies: make(chan reply, 1),
		out:     make(chan []byte),
		paused:  make(chan struct{}, 1),
		changed: make(chan struct{}, 1),
		ended:   make(chan struct{}),
		closed:  make(chan struct{}),
		more:    make(chan struct{}, 1),
	}
	go c.read(out)
	go c.send()
	if _, err := c.Run("refresh-client", "-f", "pause-after=2"); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// Output carries the pane's output; it closes once the client ends and all
// of it is read.
func (c *Ctl) Output() <-chan []byte { return c.out }

// Paused tells that tmux paused the pane for this client, or that the
// output outgrew outputCap and was dropped: the reader needs a fresh screen.
func (c *Ctl) Paused() <-chan struct{} { return c.paused }

// Changed tells that a window of the session closed or changed its layout.
func (c *Ctl) Changed() <-chan struct{} { return c.changed }

// Run runs one tmux command and gives its reply. Each arg is quoted, so it
// is one argument whatever it holds; a newline would end the command line,
// so an arg with one is refused.
func (c *Ctl) Run(args ...string) (string, error) {
	quoted := make([]string, len(args))
	for i, a := range args {
		if strings.ContainsAny(a, "\r\n") {
			return "", fmt.Errorf("tmux argument %q holds a line break", a)
		}
		quoted[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	c.run.Lock()
	defer c.run.Unlock()
	if _, err := io.WriteString(c.in, strings.Join(quoted, " ")+"\n"); err != nil {
		return "", errEnded
	}
	select {
	case r := <-c.replies:
		return r.text, r.err
	case <-c.ended:
		return "", errEnded
	}
}

// Close ends the client.
func (c *Ctl) Close() {
	c.close.Do(func() {
		close(c.closed)
		_ = c.cmd.Process.Kill()
		<-c.ended
		_ = c.cmd.Wait()
	})
}

// read parses the client's lines. It never blocks: a reply goes to the one
// Run waiting, the pane's output to pending. A reply is the pane's text
// unescaped, so a block ends only on the %end or %error with its %begin's
// mark; any other line in it is reply text.
func (c *Ctl) read(r io.Reader) {
	defer close(c.ended)
	lines := bufio.NewReader(r)
	var block Mark
	var text strings.Builder
	inBlock := false
	for {
		line, err := lines.ReadBytes('\n')
		if err != nil {
			return
		}
		line = bytes.TrimSuffix(line, []byte("\n"))
		if inBlock {
			switch e := parseLine(line, true).(type) {
			case End:
				if Mark(e) == block {
					inBlock = false
					c.answer(block, reply{text: text.String()})
					continue
				}
			case Error:
				if Mark(e) == block {
					inBlock = false
					c.answer(block, reply{err: fmt.Errorf("tmux: %s", strings.TrimSpace(text.String()))})
					continue
				}
			}
			text.Write(line)
			text.WriteByte('\n')
			continue
		}
		switch e := parseLine(line, false).(type) {
		case Begin:
			block, inBlock = Mark(e), true
			text.Reset()
		case Output:
			if e.Pane == c.pane {
				c.push(e.Data)
			}
		case Pause:
			if e.Pane == c.pane {
				signal(c.paused)
			}
		case WindowChange:
			signal(c.changed)
		case Exit:
			return
		}
	}
}

// answer hands a block to Run: flags 1 marks the reply to a command this
// client sent; the block of the attach itself has none.
func (c *Ctl) answer(block Mark, r reply) {
	if block.Flags == 1 {
		c.replies <- r
	}
}

func (c *Ctl) push(data []byte) {
	c.mu.Lock()
	if len(c.pending)+len(data) > outputCap {
		c.pending = nil
		signal(c.paused)
	} else {
		c.pending = append(c.pending, data...)
	}
	c.mu.Unlock()
	signal(c.more)
}

// send hands pending output to Output's reader, as one chunk of all that
// came while it waited.
func (c *Ctl) send() {
	defer close(c.out)
	for {
		select {
		case <-c.more:
		case <-c.ended:
		}
		c.mu.Lock()
		b := c.pending
		c.pending = nil
		c.mu.Unlock()
		if len(b) == 0 {
			select {
			case <-c.ended:
				return
			default:
				continue
			}
		}
		select {
		case c.out <- b:
		case <-c.closed:
			return
		}
	}
}

func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}
