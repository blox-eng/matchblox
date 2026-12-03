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
	"sync/atomic"
	"time"

	"github.com/blox-eng/matchblox/internal/mux"
)

// outputCap bounds the output a Ctl holds for a reader that falls behind.
const outputCap = 1 << 20

var errEnded = errors.New("tmux control client ended")

// Ctl is one tmux control-mode client, attached to a pane's session without
// sizing its windows, that carries that pane's output and runs commands in
// order with it.
type Ctl struct {
	server  string
	pane    string
	cmd     *exec.Cmd
	in      io.Writer
	run     sync.Mutex
	cutNext atomic.Bool
	cut     chan struct{}
	replies chan reply
	out     chan []byte
	paused  chan struct{}
	changed chan struct{}
	ended   chan struct{}
	closed  chan struct{}
	stop    sync.Once
	reaped  sync.Once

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
// makes its window current for every client of the session. ctx bounds
// the open; the client lives until Close.
func Open(ctx context.Context, server, pane string) (*Ctl, error) {
	argv := append(mux.Command(server, "-u"), "display-message", "-p", "-t", pane, "#{session_id}")
	id, err := commandUntil(ctx, argv).Output()
	if err != nil {
		return nil, fmt.Errorf("tmux display-message -t %s: %w", pane, err)
	}
	argv = append(mux.Command(server, "-u", "-C"), "attach-session", "-t", strings.TrimSpace(string(id)), "-f", "ignore-size")
	cmd := exec.Command(argv[0], argv[1:]...) //nolint:gosec // argv built here, never a shell string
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
		server:  server,
		pane:    pane,
		cmd:     cmd,
		in:      in,
		cut:     make(chan struct{}),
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
	if _, err := c.Run(ctx, "refresh-client", "-f", "pause-after=2"); err != nil {
		go c.Close() // a stalled server holds Close until it runs again
		return nil, err
	}
	return c, nil
}

// commandUntil is argv ended at ctx's end. A tmux client hands its
// stdout to the server, so a stalled server would hold the read past the
// kill: the wait stops soon after.
func commandUntil(ctx context.Context, argv []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // argv built here, never a shell string
	cmd.WaitDelay = 100 * time.Millisecond
	return cmd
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
// so an arg with one is refused. At ctx's end the client stops and Run
// returns at once, even on a stalled server; every later Run is refused, so
// a late reply is never read as the next command's.
func (c *Ctl) Run(ctx context.Context, args ...string) (string, error) {
	texts, err := c.do(ctx, false, [][]string{args})
	if err != nil {
		return "", err
	}
	return texts[0], nil
}

// Type types data into pane as one send-keys of hex bytes, on the line
// that first takes the pane out of copy mode or any other mode, which
// would take the keys. copy-mode -q, unlike an if-shell, answers with one
// reply whether or not the pane is in a mode.
func (c *Ctl) Type(ctx context.Context, pane string, data []byte) error {
	keys := []string{"send-keys", "-H", "-t", pane}
	for _, b := range data {
		keys = append(keys, fmt.Sprintf("%02x", b))
	}
	_, err := c.do(ctx, false, [][]string{{"copy-mode", "-q", "-t", pane}, keys})
	return err
}

// runCut runs cmds as one command line, so tmux reads no pane output between
// them, and gives one reply per command. It drops the output read before the
// replies' end: what a capture holds never comes on Output too.
func (c *Ctl) runCut(ctx context.Context, cmds ...[]string) ([]string, error) {
	return c.do(ctx, true, cmds)
}

// do sends cmds joined by a bare ";", tmux's separator on a control-mode
// line (a quoted or escaped one is an argument). tmux skips a line's
// commands after one fails, so the first error is the line's last reply.
func (c *Ctl) do(ctx context.Context, cut bool, cmds [][]string) ([]string, error) {
	line := make([]string, len(cmds))
	for i, args := range cmds {
		quoted := make([]string, len(args))
		for j, a := range args {
			if strings.ContainsAny(a, "\r\n") {
				return nil, fmt.Errorf("tmux argument %q holds a line break", a)
			}
			quoted[j] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
		line[i] = strings.Join(quoted, " ")
	}
	c.run.Lock()
	defer c.run.Unlock()
	select {
	case <-c.closed:
		return nil, errEnded
	default:
	}
	c.cutNext.Store(cut)
	if _, err := io.WriteString(c.in, strings.Join(line, " ; ")+"\n"); err != nil {
		return nil, errEnded
	}
	texts := make([]string, 0, len(cmds))
	for range cmds {
		select {
		case r := <-c.replies:
			if r.err != nil {
				return nil, r.err
			}
			texts = append(texts, r.text)
		case <-c.ended:
			return nil, errEnded
		case <-ctx.Done():
			c.kill()
			return nil, ctx.Err()
		}
	}
	return texts, nil
}

// Close ends the client and waits for its reader: a stalled server, which
// holds the client's output, delays it until it runs again.
func (c *Ctl) Close() {
	c.kill()
	c.reaped.Do(func() {
		<-c.ended
		_ = c.cmd.Wait()
	})
}

func (c *Ctl) kill() {
	c.stop.Do(func() {
		close(c.closed)
		_ = c.cmd.Process.Kill()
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
// client sent; the block of the attach itself has none. A cut empties
// pending and waits until send drops the chunk it holds.
func (c *Ctl) answer(block Mark, r reply) {
	if block.Flags != 1 {
		return
	}
	if c.cutNext.Load() {
		c.mu.Lock()
		c.pending = nil
		c.mu.Unlock()
		select {
		case c.cut <- struct{}{}:
		case <-c.closed:
		}
	}
	c.replies <- r
}

// Pending is how many bytes of output wait for Output's reader.
func (c *Ctl) Pending() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.pending)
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
		case <-c.cut:
			continue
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
		case <-c.cut:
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
