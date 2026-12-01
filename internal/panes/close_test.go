package panes

import (
	"strings"
	"testing"
)

func TestCloseKeyBeforeReadsTheBinding(t *testing.T) {
	ours := strings.Join(CloseKeyArgv(`display-message mine`), " ")
	for _, c := range []struct{ name, keys, kept, want string }{
		{"tmux's own", `bind-key    -T prefix x confirm-before -p "kill-pane #P? (y/n)" kill-pane`, "", `confirm-before -p "kill-pane #P? (y/n)" kill-pane`},
		{"a repeat key", `bind-key -r -T prefix x display-message mine`, "", `display-message mine`},
		{"none", "", "", closeKeyDefault},
		{"ours, kept", ours, `display-message mine`, `display-message mine`},
		{"ours, nothing kept", ours, "", closeKeyDefault},
	} {
		if got := CloseKeyBefore(c.keys, c.kept); got != c.want {
			t.Errorf("%s: CloseKeyBefore = %q, want %q", c.name, got, c.want)
		}
	}
}
