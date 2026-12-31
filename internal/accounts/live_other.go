//go:build !linux

package accounts

// namedInEnv finds nothing here: macOS gives no process's environment to
// read without more rights. There only Claude Code's own registry
// (<folder>/sessions) says that an agent runs; Codex has none.
func namedInEnv(string, string) []int { return nil }
