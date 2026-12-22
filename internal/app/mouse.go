package app

import (
	"slices"

	tea "charm.land/bubbletea/v2"
)

// tap is a click or a finger on a phone. A tap on a tab opens it, on a key
// of the key line presses it, on `● N need you` clears the board's filters
// (off the board it opens the board on the first match that waits). The
// board takes every tap on its body (boardTap): a tap on a card chooses
// it, a second goes in. The demo's stand-in is the whole screen: a tap on
// its title row goes back to the board, and a tap on its screen presses
// nothing (the belt answers it). Off the board a tap on a row selects it
// and shows the step a second tap runs, the row's Enter; the second tap
// runs it when it only moves this terminal, or asks to confirm it. A tap
// is never consent to a destructive step, and it cancels a pending one. On
// the board a right-click on a card opens its menu, and while the menu is
// open it takes every tap.
func (m Model) tap(ms tea.Mouse) (tea.Model, tea.Cmd) {
	m.goArmedTap, m.goArmed = m.goArmed, paneKey{} // any tap disarms a go; boardTap gives it on its own go
	jumped := m.machineJumped
	m.machineJumped = false
	switch {
	case m.pair.owns() || m.asking(): // the pair page and an ssh prompt take keys only
		return m, nil
	case m.keySheet != nil || m.cogSheet != nil || m.accountSheet != nil: // a sheet covers the list; a click does not reach the rows
		return m.sheetTap(ms)
	case m.spaceMenu != nil && m.boardShown():
		return m.spaceMenuTap(ms)
	case m.menu != nil && m.boardShown():
		return m.menuTap(ms)
	case ms.Button == tea.MouseRight && m.sideActive() && m.form == nil && m.sheet == nil: // a box beside the list takes every click
		return m.sideRightClick(ms)
	case ms.Button != tea.MouseLeft:
		return m, nil
	}
	if m.held != nil { // a tap is another key: it drops the question
		m.held, m.flash = nil, ""
		return m, nil
	}
	if m.scanShown() { // a tap is never an answer
		return m.closeScan(), nil
	}
	if m.splashing() {
		m.splashDone = true
		return m, nil
	}
	if m.pending != nil {
		said := m.say("cancelled: " + m.pending.String())
		m.pending = nil
		return m, said
	}
	if !m.shows() || m.hostCount() == 1 && m.mismatch {
		return m, nil
	}
	m = m.dragStart(ms.X, ms.Y)
	m.searching = false // keep the search; what the tap asks for shows on the key line
	w := max(m.width, minWidth)
	m.machineJumped = jumped // the tap hits the lines the screen shows
	sc := m.draw(w)
	m.machineJumped = false
	if m.sheet != nil {
		return m.tapSheet(ms, sc)
	}
	if m.form != nil {
		return m.tapForm(ms, sc)
	}
	if sc.placeFull && ms.Y != sc.keysAt {
		switch {
		case ms.Y == 0:
			return m.leaveStandIn(), nil
		case m.standIn:
			return m, nil
		}
		return m.intoSelected()
	}
	switch {
	case ms.Y == 0:
		if s, ok := spanAt([]span{sc.stokerAt}, ms.X); ok && s.press != "" {
			return m.openAgent()
		}
		if _, ok := spanAt([]span{sc.warnAt}, ms.X); ok && sc.warnAt.press != "" {
			said := m.sayStanding()
			return m, said
		}
		if s, ok := spanAt(sc.spaces, ms.X); ok && s.press != "" {
			return m.pickSpace(s.press)
		}
		if s, ok := spanAt([]span{sc.hostAt}, ms.X); ok && s.press != "" {
			return m.keyed(keyPress(s.press)) // the host filter: as s
		}
		if i := slices.IndexFunc(sc.names, func(s span) bool { return ms.X >= s.x0 && ms.X < s.x1 }); i >= 0 {
			return m.chooseSide(sc.namePanes[i]), nil // the list stays hidden
		}
		if s, ok := spanAt([]span{sc.waits}, ms.X); ok && s.press != "" {
			if m.boardShown() {
				m.clearBoardFilters()
			} else {
				m.setTab(tabSessions)
				if i := m.firstWaiting(); i >= 0 {
					m.selectRow(len(m.doors) + i)
				}
			}
			m.flash = ""
		}
		return m, nil
	case ms.Y == 1:
		if s, ok := spanAt(sc.tabs, ms.X); ok {
			if t, ok := tabOfPress(s.press); ok {
				m.setTab(t)
				m.flash = ""
				return m.seeStoker()
			}
		}
		return m, nil
	case ms.Y == sc.keysAt:
		if s, ok := spanAt(sc.keys, ms.X); ok {
			m.armed = ""
			if s.press == tapAgain {
				return m.startAgain()
			}
			if s.press == tapBack {
				return m.leaveStandIn(), nil
			}
			return m.keyed(keyPress(s.press))
		}
		return m, nil
	case sc.noteAt > 0 && ms.Y == sc.noteAt:
		if s, ok := spanAt([]span{sc.noteTap}, ms.X); ok && s.press != "" {
			return m.keyed(keyPress(s.press))
		}
		return m, nil
	case m.sideActive() && ms.Y >= sc.bodyTop && ms.Y < sc.bodyTop+len(sc.rows):
		if m.dragFrom != nil && m.sawRelease { // a drag may start here: the tap waits for the release
			m.tapLater = &point{ms.X, ms.Y}
			return m.holdPress(m, nil, ms)
		}
		next, cmd := m.sideTap(ms.X, ms.Y-sc.bodyTop)
		return m.holdPress(next, cmd, ms) // a long press opens the row's menu
	}
	i := ms.Y - sc.bodyTop
	if m.boardShown() || i < 0 || i >= len(sc.rows) {
		return m, nil // the list and the chat took every tap on their body above
	}
	if sc.rows[i] == headerRow {
		return m.tapHeader(ms.X)
	}
	if sc.rows[i] < 0 {
		return m, nil
	}
	picked := m.view().index != nil && m.rowIndex() == sc.rows[i]
	m.selectRow(sc.rows[i])
	if v, ok := m.selectedMachineView(); ok && m.tab == tabMachine {
		// A tap on the selected view row opens it, as Enter does.
		m.armed, m.flash = "", ""
		if picked {
			return m.openView(v).seeStoker() // taps are not wrapped in stokerSeen: the stoker's screen sees its steps here
		}
		return m, nil
	}
	if _, ok := m.selectedHostRow(); ok && m.tab == tabMachine {
		// A tap on the selected host row opens Hosts, as Enter does.
		m.armed, m.flash = "", ""
		if picked {
			return m.openHosts()
		}
		return m, nil
	}
	if h, ok := m.selectedMachine(); ok && m.tab == tabMachine {
		// A tap on the selected machine row moves to its section, as Enter does.
		m.armed, m.flash = "", ""
		if !picked {
			return m, nil
		}
		if m.machineEnterWord(h) == "" {
			said := m.say(m.nameOf(h) + " has no section yet: the line under its row says the fix")
			return m, said
		}
		return m.enterMachine(h), nil
	}
	if host, pane := m.tapTarget(); pane != "" {
		// A tap selects the row, and a tap on it once it is selected goes
		// into its pane, as Enter does (#351, #352).
		m.armed, m.flash = "", ""
		if !picked { // the default selection is not a tap
			return m, nil
		}
		return m.goIntoAsking(host, pane)
	}
	say, run, host := m.tapAct()
	if run == nil {
		m.armed = ""
		said := m.say("nothing to do here")
		return m, said
	}
	// The second tap runs what the first one showed, and only that: a row
	// that moved under the finger shows its own step first.
	if m.armed != say {
		m.armed, m.flash = say, "tap again: "+say
		return m, nil
	}
	m.armed = ""
	if _, door := m.selectedDoor(); !door && m.takeOverOn(host) {
		m.held, m.heldOn, m.flash = run, host, ""
		return m, nil
	}
	return run(m)
}

// tapAct is what a second tap on the selected row does, what the first
// one shows, and the host it acts on: the row's Enter.
func (m Model) tapAct() (string, func(Model) (tea.Model, tea.Cmd), string) {
	a := m.primary()
	if a == nil {
		return "", nil, ""
	}
	return a.String(), func(m Model) (tea.Model, tea.Cmd) {
		if a.pair {
			return m.openPairDoor()
		}
		if a.nav && !a.destructive {
			return m.confirm(*a)
		}
		m.pending = a
		return m, nil
	}, m.actHost(a)
}

// wheel is a swipe on a phone: over the stand-in it scrolls the agent's
// screen back; elsewhere it moves the selection, as ↑ and ↓ do.
func (m Model) wheel(ms tea.Mouse) (tea.Model, tea.Cmd) {
	if m.asking() || m.keySheet != nil || m.cogSheet != nil || m.accountSheet != nil || m.menu != nil && m.boardShown() { // the menu and a sheet move only with their keys
		return m, nil
	}
	m.held = nil // a swipe is another key: it drops the question
	if m.sideActive() {
		return m.sideWheel(ms)
	}
	if m.overView() {
		m.armed = ""
		return m.wheelView(ms.Button == tea.MouseWheelUp)
	}
	switch ms.Button {
	case tea.MouseWheelUp:
		m.move(-1)
	case tea.MouseWheelDown:
		m.move(1)
	}
	m.armed = ""
	return m, nil
}

// overView tells if the stand-in is under the finger: it is
// the whole screen.
func (m Model) overView() bool {
	if !m.have || m.mismatch || m.pair.owns() || m.sheet != nil || m.form != nil || m.pending != nil {
		return false
	}
	w := max(m.width, minWidth)
	sc, kept := m.onScreen(w)
	if !kept {
		sc = m.draw(w)
	}
	return sc.placeFull
}

// sheetTap is a tap while a sheet covers the list: on the sessions tab it
// closes the sheet, and nothing else answers it.
func (m Model) sheetTap(ms tea.Mouse) (tea.Model, tea.Cmd) {
	if ms.Button != tea.MouseLeft || ms.Y != 1 {
		return m, nil
	}
	sc := m.draw(max(m.width, minWidth))
	if s, ok := spanAt(sc.tabs, ms.X); ok && s.press == tabPress(tabSessions) {
		m.keySheet, m.cogSheet, m.accountSheet = nil, nil, nil
		return m, m.syncDeskMode()
	}
	return m, nil
}
