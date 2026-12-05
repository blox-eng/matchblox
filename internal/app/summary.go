package app

import (
	"fmt"
	"strings"

	"github.com/blox-eng/matchblox/internal/advice"
	"github.com/blox-eng/matchblox/internal/limits"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/state"
)

// Summary is the plain-text form for an agent or a log: the machine line,
// alerts, then the ranked recommendations with their exact commands.
func Summary(s state.Doc) string {
	var b strings.Builder
	mc := s.Machine
	fmt.Fprintf(&b, "at %s\n", s.At.Format("2006-01-02 15:04:05"))
	fmt.Fprintf(&b, "machine: cpu %.0f%%  load %.1f  mem %s/%s  swap %s  psi cpu %.0f io %.0f mem %.0f\n",
		mc.CPU, mc.Load[0], gib(mc.MemTotal-mc.MemAvail), gib(mc.MemTotal), gib(mc.SwapUsed), mc.PSI.CPU, mc.PSI.IO, mc.PSI.Memory)
	busy, out := 0, 0
	for _, x := range s.Sessions {
		switch {
		case x.Busy:
			busy++
		case x.Stopped():
			out++
		}
	}
	stopped := ""
	if out > 0 {
		stopped = fmt.Sprintf(", out %d", out)
	}
	fmt.Fprintf(&b, "sessions: %d (busy %d, idle %d%s), %d panes without an agent\n", len(s.Sessions), busy, len(s.Sessions)-busy-out, stopped, len(s.IdlePanes))
	for _, a := range s.Limits {
		fmt.Fprintf(&b, "limits %s: %s\n", strings.TrimSpace(a.Provider+" "+a.Account), limits.Plain(limits.Parts(a, s.At)))
	}
	hostLine := false
	if v := s.Stoker; v != nil && v.On {
		hostLine = true
		fmt.Fprintf(&b, "stoker: %s\n", stokerWordOf(v.Mode))
	} else if v != nil && v.Card != nil && v.Unseen {
		hostLine = true
		c := *v.Card
		run := "stoker"
		if c.Night {
			run = "night"
		}
		fmt.Fprintf(&b, "stoker: %s %s → %s · ready %d/%d · %s\n", run, c.Since.Local().Format("15:04"), c.Ended.Local().Format("15:04"),
			c.Ready, c.Of, cardLines(c, false)[0])
		for _, l := range lapseLines(c) {
			fmt.Fprintf(&b, "  %s\n", l)
		}
		for _, x := range c.NotReady {
			fmt.Fprintf(&b, "  not ready: %s (%s)\n", x.Name, missWhy(x, c.Ended))
		}
		for _, x := range c.Left {
			fmt.Fprintf(&b, "  left alone: %s (%s)\n", x.Name, strings.TrimSuffix(x.Why, " · left alone"))
		}
	}
	if len(s.Stokers) > 0 && !hostLine {
		b.WriteString("stoker: off\n")
	}
	for _, c := range s.Stokers {
		fmt.Fprintf(&b, "  chain %s (%s): %s\n", c.Name, c.ID, chainStokerLine(c.View))
	}
	for _, line := range s.Off {
		fmt.Fprintln(&b, line)
	}
	for _, r := range s.Reviews {
		fmt.Fprintf(&b, "review: %s\n", r.Line())
	}
	for _, a := range s.Alerts {
		fmt.Fprintf(&b, "alert %s: %s (%s)\n", a.Level, a.Title, a.Evidence)
	}
	for _, r := range s.Recommendations {
		fmt.Fprintf(&b, "%s: %s\n  why: %s\n", r.Level, r.Title, r.Evidence)
		for _, a := range []*advice.Action{r.Primary, r.Second} {
			if a == nil {
				continue
			}
			confirm := ""
			if a.Destructive {
				confirm = " (destructive)"
			}
			for i, step := range a.Steps {
				if i == 3 {
					fmt.Fprintf(&b, "  … %d more like these (status JSON lists every step)\n", len(a.Steps)-3)
					break
				}
				fmt.Fprintf(&b, "  %s%s: %s\n", a.Label, confirm, strings.Join(step, " "))
			}
		}
	}
	for _, e := range s.Errors {
		fmt.Fprintf(&b, "error: %s\n", e)
	}
	return b.String()
}

// chainStokerLine is a chain stoker's state and the steps of its plan done.
func chainStokerLine(v proto.StokerView) string {
	word := "off"
	switch {
	case v.On && v.Nightly:
		word = "night"
	case v.On:
		word = "on"
	}
	done, all := v.PlanProgress()
	return fmt.Sprintf("%s · plan %d/%d", word, done, all)
}
