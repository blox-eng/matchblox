package service

// parentOf finds no parent on iOS: the app cannot read the process table, and
// the demo's panes come from its own world, not from tmux.
func parentOf(int) (int, bool) { return 0, false }

// startOf finds no start on iOS, for the same reason.
func startOf(int) (uint64, bool) { return 0, false }

// cwdOf finds no folder on iOS.
func cwdOf(int) (string, bool) { return "", false }
