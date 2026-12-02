package panes

import (
	"slices"
	"strings"
	"testing"
)

const tmuxsX = `bind-key -T prefix x confirm-before -p "kill-pane #P? (y/n)" kill-pane`

func TestCloseKeyBeforeReadsTheBinding(t *testing.T) {
	ours := strings.Join(CloseKeyArgv(`bind-key -T prefix x display-message mine`), " ")
	for _, c := range []struct{ name, keys, kept, want string }{
		{"tmux's own", "  " + tmuxsX + "\n", "", tmuxsX},
		{"a repeat key", `bind-key -r -T prefix x display-message mine`, "", `bind-key -r -T prefix x display-message mine`},
		{"none: the builder unbound x", "", "", ""},
		{"ours, kept", ours, `bind-key -T prefix x display-message mine`, `bind-key -T prefix x display-message mine`},
		{"ours, x was unbound", ours, "", ""},
		{"ours, kept ours", ours, ours, ""},
	} {
		if got := CloseKeyBefore(c.keys, c.kept); got != c.want {
			t.Errorf("%s: CloseKeyBefore = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestCloseKeyArgvRunsTheBindingBefore(t *testing.T) {
	for _, c := range []struct {
		name, before string
		repeat       bool
		runs         string // the last argv item: what prefix x runs elsewhere
	}{
		{"tmux's own", tmuxsX, false, `confirm-before -p "kill-pane #P? (y/n)" kill-pane`},
		{"a repeat key", `bind-key -r -T prefix x display-message mine`, true, `display-message mine`},
		{"two commands", `bind-key -T prefix x set-option -g @a 1 \; set-option -g @b "x y"`, false, `set-option -g @a 1 ; set-option -g @b "x y"`},
	} {
		argv := CloseKeyArgv(c.before)
		bind := slices.Index(argv, "bind-key")
		if got := argv[len(argv)-1]; got != c.runs {
			t.Errorf("%s: runs %q elsewhere, want %q", c.name, got, c.runs)
		}
		if got := argv[bind+1] == "-r"; got != c.repeat {
			t.Errorf("%s: repeat %v in %q", c.name, got, argv)
		}
		if argv[slices.Index(argv, CloseBeforeOption)+1] != c.before {
			t.Errorf("%s: keeps %q", c.name, argv)
		}
	}
	argv := CloseKeyArgv("")
	if !strings.HasPrefix(argv[len(argv)-1], "run-shell -C 'send-keys") {
		t.Errorf("an unbound x runs %q elsewhere, want nothing", argv[len(argv)-1])
	}
}
