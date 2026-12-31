package accounts

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A process that names the folder in its environment is an agent on it, or
// one that an agent started: a claude -p of a script has no terminal and
// is no session of any sample.
func TestUnifyRefusesAFolderAProcessNamesInItsEnvironment(t *testing.T) {
	for agent, key := range map[string]string{"claude": "CLAUDE_CONFIG_DIR", "codex": "CODEX_HOME"} {
		t.Run(agent, func(t *testing.T) {
			home := t.TempDir()
			f := Folder(home, agent, "work")
			write(t, filepath.Join(f, "history.jsonl"), "typed\n")
			write(t, filepath.Join(DefaultDir(home, agent), "history.jsonl"), "typed at home\n")
			cmd := exec.Command("sleep", "60")
			cmd.Env = append(os.Environ(), key+"="+f+"/")
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			ended := false
			end := func() {
				if !ended {
					ended = true
					_ = cmd.Process.Kill()
					_ = cmd.Wait()
				}
			}
			t.Cleanup(end)
			before := snapshot(t, home)
			if err := Unify(home, agent, f); !errors.Is(err, ErrAgentRuns) {
				t.Fatalf("err = %v, want ErrAgentRuns", err)
			}
			unchanged(t, "the history under a live process", before, snapshot(t, home))
			end()
			if err := Unify(home, agent, f); err != nil || !Joined(home, agent, f) {
				t.Errorf("with the process ended: %v, joined %v", err, Joined(home, agent, f))
			}
		})
	}
}
