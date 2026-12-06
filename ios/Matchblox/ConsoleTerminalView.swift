import MatchbloxKit
import SwiftTerm
import UIKit

/// The console's terminal: an agent's terminal with the console's and tmux's touches. Three ways
/// lead back to matchblox: a swipe in from the left edge, a tap on "◂ matchblox" in the tmux
/// status line, and ⌘M or ctrl+M. Each one sends `HomeKey`.
/// While the program reads the mouse, a vertical swipe sends wheel steps (`WheelScroll`), each step
/// ticks once, and so does the match head. A tap sends a click: the console opens the row's chat.
/// While the console shows Sessions or Machine, a long-press sends a right click (`BoardTouch`).
/// A sideways swipe turns no page: the list and the chat have none. A tap on a link asks what to
/// do with it.
final class ConsoleTerminalView: AgentTerminalView {
    private struct Coast {
        let link: CADisplayLink
        let start: CFTimeInterval
        let velocity: CGFloat
        let point: CGPoint
        var carried: CGFloat = 0
    }

    var onHome: @MainActor () -> Void = {}
    /// Called for each key typed into the terminal: the console's own `c` may ask for a copy.
    var onAsksCopy: @MainActor () -> Void = {}
    /// The console shows Sessions or Machine (`BoardFollow`): a long-press opens the row's menu.
    /// Otherwise the terminal's own long-press acts.
    var showsConsole = false
    /// False on the demo: a tap only clicks, and the keyboard comes from the belt's key, so it does
    /// not cover the question the demo shows.
    var tapRaisesKeyboard = true

    private let haptic = UIImpactFeedbackGenerator(style: .light)
    /// The swipe's last tick: one for each step it moves, never closer than `MatchHead.tapGap`.
    private var lastTick: TimeInterval = 0
    private var edge: UIScreenEdgePanGestureRecognizer?
    private var labelTap: UITapGestureRecognizer?
    private var clickTap: UITapGestureRecognizer?
    /// Whether the keyboard was this view's when the touch began. SwiftTerm spends a tap on an
    /// unfocused terminal only on the keyboard and never sends it to the program.
    private var focusedAtTouch = false
    private var wheelPan: UIPanGestureRecognizer?
    private var wheel = WheelScroll(cellHeight: 0)
    private var coast: Coast?
    private var hold: UILongPressGestureRecognizer?
    private let holdGate = HoldGate()
    /// The wheel steps a swipe sent up in a tmux pane, less the steps down.
    private var scrollBack = ScrollBack()
    /// The swipe began in a tmux pane: its steps go into `scrollBack`.
    private var countsBack = false

    override init(textSize: TextSize) {
        super.init(textSize: textSize)

        let edge = UIScreenEdgePanGestureRecognizer(target: self, action: #selector(edgeSwiped))
        edge.edges = .left
        for other in gestureRecognizers ?? [] where other is UIPanGestureRecognizer {
            other.require(toFail: edge)
        }
        addGestureRecognizer(edge)
        self.edge = edge

        // SwiftTerm's own taps (keyboard, selection) wait until this one sees that the tap
        // is not on the label.
        let tap = UITapGestureRecognizer(target: self, action: #selector(goHome))
        for other in gestureRecognizers ?? [] where other is UITapGestureRecognizer {
            other.require(toFail: tap)
        }
        addGestureRecognizer(tap)
        labelTap = tap

        // The first tap on an unfocused console is a click too: a session's row opens at once.
        let click = UITapGestureRecognizer(target: self, action: #selector(clicked))
        click.cancelsTouchesInView = false
        // SwiftTerm's single tap decides up to 0.3 s after the touch, for a double tap. It waits
        // for the click too, so a tap the click answers is not answered a second time, whatever
        // touch comes in that window.
        for other in gestureRecognizers ?? [] {
            if let tap = other as? UITapGestureRecognizer, tap.numberOfTapsRequired == 1 {
                tap.require(toFail: click)
            }
        }
        addGestureRecognizer(click)
        clickTap = click

        // SwiftTerm's mouse pan sends a drag, which tmux and the console do not scroll on. A
        // vertical swipe goes to this pan first; the scroll view's own pan waits for it too.
        let wheelPan = UIPanGestureRecognizer(target: self, action: #selector(wheelPanned))
        wheelPan.maximumNumberOfTouches = 1
        panGestureRecognizer.require(toFail: wheelPan)
        addGestureRecognizer(wheelPan)
        self.wheelPan = wheelPan

        // SwiftTerm's long-press (its copy menu, at 0.7 s) waits for this one, which a program
        // that reads no clicks fails at once.
        let hold = UILongPressGestureRecognizer(target: self, action: #selector(held))
        hold.minimumPressDuration = BoardTouch.longPress
        hold.cancelsTouchesInView = false
        // The view's gestureRecognizerShouldBegin did not stop this hold in a chat (the demo's UI
        // test, #485): its delegate asks instead, and a hold it refuses fails at once.
        hold.delegate = holdGate
        holdGate.view = self
        for other in gestureRecognizers ?? [] where other is UILongPressGestureRecognizer {
            other.require(toFail: hold)
        }
        addGestureRecognizer(hold)
        self.hold = hold
        #if DEBUG
        for other in gestureRecognizers ?? [] where other is UILongPressGestureRecognizer && other !== hold {
            other.addTarget(self, action: #selector(terminalHeld))
        }
        #endif
    }

    required init?(coder: NSCoder) { nil }

    /// The hold opens the row's menu only on the list of Sessions or Machine, with clicks on and
    /// off the label; elsewhere SwiftTerm's own long-press, which waits for it, selects.
    fileprivate func holdOpensMenu(at point: CGPoint) -> Bool {
        showsConsole && sendsClicks && !inTmuxPane && !tapsLabel(at: point)
    }

    #if DEBUG
    /// The demo's UI test reads the clicks the terminal sent (`countClicks`), then how often
    /// SwiftTerm's own long-press began.
    var clickNote = "press=0 release=0 right=0" { didSet { showNote() } }
    private var terminalHolds = 0

    @objc private func terminalHeld(_ press: UILongPressGestureRecognizer) {
        guard press.state == .began else { return }
        terminalHolds += 1
        showNote()
    }

    private func showNote() {
        accessibilityValue = "\(clickNote) hold=\(terminalHolds)"
    }
    #endif

    /// SwiftTerm adds its mouse and selection pans only once it needs them: they wait for the
    /// edge swipe and the wheel pan too, or a swipe with the tmux mouse on would drag in the pane.
    override func addGestureRecognizer(_ gesture: UIGestureRecognizer) {
        super.addGestureRecognizer(gesture)
        guard let edge, gesture is UIPanGestureRecognizer, gesture !== edge else { return }
        gesture.require(toFail: edge)
        if let wheelPan, gesture !== wheelPan {
            gesture.require(toFail: wheelPan)
        }
    }

    override func willMove(toWindow newWindow: UIWindow?) {
        super.willMove(toWindow: newWindow)
        if newWindow == nil { stopCoast() }
    }

    /// A touch stops a flick, as in a scroll view.
    override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent?) {
        stopCoast()
        focusedAtTouch = isFirstResponder
        super.touchesBegan(touches, with: event)
    }

    override var keyCommands: [UIKeyCommand]? {
        let command = UIKeyCommand(title: "Back to matchblox", action: #selector(goHome), input: "m", modifierFlags: .command)
        // SwiftTerm's pressesBegan would send ctrl+M as a CR. The app sees the modifier, so the
        // Return key, which has no ctrl, still goes to the terminal.
        let control = UIKeyCommand(title: "Back to matchblox", action: #selector(goHome), input: "m", modifierFlags: .control)
        let home = [command, control]
        home.forEach { $0.wantsPriorityOverSystemBehavior = true }
        return (super.keyCommands ?? []) + home
    }

    override func gestureRecognizerShouldBegin(_ gesture: UIGestureRecognizer) -> Bool {
        if gesture === labelTap {
            return tapsLabel(at: gesture.location(in: self))
        }
        if gesture === clickTap {
            // A tap ends a selection: SwiftTerm's own tap clears it, with no click.
            if selection.active { return false }
            // A tap on a link asks what to do with it, focused or not.
            if linkUnder(gesture.location(in: self)) != nil, !tapsLabel(at: gesture.location(in: self)) {
                return true
            }
            let first = !focusedAtTouch
            let clicks = sendsClicks && (first || !tapRaisesKeyboard)
            return (clicks || (first && tapRaisesKeyboard)) && !tapsLabel(at: gesture.location(in: self))
        }
        // The click answers a first tap, and takes the keyboard on it; SwiftTerm's single tap
        // waits for the click to fail, so it answers only the taps on a focused terminal. On the
        // demo, no tap takes the keyboard.
        if !tapRaisesKeyboard, let tap = gesture as? UITapGestureRecognizer, tap.numberOfTapsRequired == 1 {
            return false
        }
        if gesture === wheelPan, let pan = gesture as? UIPanGestureRecognizer {
            let velocity = pan.velocity(in: self)
            return pan.numberOfTouches <= 1 && readsMouse && !selection.active && abs(velocity.y) > abs(velocity.x)
        }
        return super.gestureRecognizerShouldBegin(gesture)
    }

    @objc private func edgeSwiped(_ edge: UIScreenEdgePanGestureRecognizer) {
        switch edge.state {
        case .began:
            haptic.prepare()
        case .ended where BoardTouch.sideways(fromEdge: true, dx: edge.translation(in: self).x, velocity: edge.velocity(in: self).x) != nil:
            goHome()
        default:
            break
        }
    }

    @objc private func wheelPanned(_ pan: UIPanGestureRecognizer) {
        switch pan.state {
        case .began, .changed:
            if pan.state == .began {
                tick.prepare()
                stopCoast()
                countsBack = inTmuxPane
                wheel = WheelScroll(cellHeight: cellSize.height, linesPerStep: countsBack ? WheelScroll.tmuxLines : 1)
            }
            let dy = pan.translation(in: self).y
            pan.setTranslation(.zero, in: self)
            sendWheel(wheel.move(dy), at: pan.location(in: self))
        case .ended:
            let link = CADisplayLink(target: self, selector: #selector(coasted))
            coast = Coast(link: link, start: CACurrentMediaTime(), velocity: pan.velocity(in: self).y, point: pan.location(in: self))
            link.add(to: .main, forMode: .common)
        default:
            break
        }
    }

    @objc private func held(_ hold: UILongPressGestureRecognizer) {
        guard hold.state == .began, let spot = cell(at: hold.location(in: self)) else { return }
        haptic.impactOccurred()
        send(BoardTouch.rightClick(col: spot.col, row: spot.row))
    }

    @objc private func coasted(_ link: CADisplayLink) {
        guard var coast else { return }
        let elapsed = link.timestamp - coast.start
        let carried = WheelScroll.coast(velocity: coast.velocity, after: elapsed)
        sendWheel(wheel.move(carried - coast.carried), at: coast.point)
        coast.carried = carried
        self.coast = coast
        if elapsed >= WheelScroll.coastTime { stopCoast() }
    }

    /// The display link holds the view until it stops.
    private func stopCoast() {
        coast?.link.invalidate()
        coast = nil
    }

    private var readsMouse: Bool {
        allowMouseReporting && getTerminal().mouseMode != .off
    }

    /// SwiftTerm sends a tap as a press and a release in these modes only. In X10 mode it sends
    /// nothing, and so does the click.
    private var sendsClicks: Bool {
        guard allowMouseReporting else { return false }
        switch getTerminal().mouseMode {
        case .vt200, .buttonEventTracking, .anyEvent: return true
        default: return false
        }
    }

    /// Each step at the touch's cell, encoded by SwiftTerm for the program's mouse protocol. The
    /// match head plays its own taps, so its steps do not tick.
    private func sendWheel(_ steps: [WheelScroll.Step], at point: CGPoint, ticks: Bool = true) {
        guard readsMouse, !steps.isEmpty, let spot = cell(at: point) else { return }
        let now = ProcessInfo.processInfo.systemUptime
        if ticks, now - lastTick >= MatchHead.tapGap {
            lastTick = now
            tick.selectionChanged()
        }
        if countsBack {
            scrollBack.wheeled(steps)
            scrollChanged()
        }
        let terminal = getTerminal()
        let pixelX = Int(point.x)
        let pixelY = Int(point.y - contentOffset.y)
        for step in steps {
            let flags = terminal.encodeButton(button: step.button, release: false, shift: false, meta: false, control: false)
            terminal.sendEvent(buttonFlags: flags, x: spot.col, y: spot.row, pixelX: pixelX, pixelY: pixelY)
        }
    }

    /// The press and release at the touch's cell, then the keyboard on a first tap.
    @objc private func clicked(_ tap: UITapGestureRecognizer) {
        guard tap.state == .ended else { return }
        let point = tap.location(in: self)
        if let link = linkUnder(point) {
            haptic.impactOccurred()
            onLink(link, CGRect(origin: point, size: .zero))
            return
        }
        sendClick(at: point)
        if tapRaisesKeyboard, !focusedAtTouch { _ = becomeFirstResponder() }
    }

    private func sendClick(at point: CGPoint) {
        guard sendsClicks, let spot = cell(at: point) else { return }
        let terminal = getTerminal()
        let pixelX = Int(point.x)
        let pixelY = Int(point.y - contentOffset.y)
        for release in [false, true] {
            let flags = terminal.encodeButton(button: 0, release: release, shift: false, meta: false, control: false)
            terminal.sendEvent(buttonFlags: flags, x: spot.col, y: spot.row, pixelX: pixelX, pixelY: pixelY)
        }
    }

    /// SwiftTerm drops a selection at each output while mouse reporting is on (`feedPrepare`),
    /// and tmux and the agents write all the time (#492): a selection turns it off, and its end
    /// turns it back on.
    override func selectionChanged(source: Terminal) {
        allowMouseReporting = !selection.active
        super.selectionChanged(source: source)
    }

    /// The link under `point`: a hyperlink the program marked (OSC 8), else an http or https URL
    /// in the row's text.
    private func linkUnder(_ point: CGPoint) -> String? {
        guard let spot = cell(at: point) else { return nil }
        let terminal = getTerminal()
        if let marked = terminal.link(at: .screen(Position(col: spot.col, row: spot.row)), mode: .explicitOnly) {
            return marked
        }
        let rows = (0..<terminal.rows).map { row in (0..<terminal.cols).map { terminal.getCharacter(col: $0, row: row) ?? " " } }
        return TerminalLink.url(in: rows, row: spot.row, col: spot.col)
    }

    @objc private func goHome() {
        haptic.impactOccurred()
        forgetScrollBack()
        onHome()
    }

    // MARK: The match head

    /// A program that reads the mouse takes the head's lines as wheel steps; else the terminal's
    /// own scrollback moves.
    /// The console sends its own wheel (below), with its tmux pane's steps counted.
    override var headWheels: Bool { false }

    override func head(lines: Int) -> HeadRoute {
        stopCoast()
        guard readsMouse else { return super.head(lines: lines) }
        let route = HeadRoute.route(readsMouse: true, inTmuxPane: inTmuxPane, canScroll: canScroll,
                                    position: scrollPosition, scrollBackSteps: scrollBack.steps, older: lines > 0)
        if route == .wheel {
            let events = WheelBurst.steps(lines: lines, linesPerStep: inTmuxPane ? WheelScroll.tmuxLines : 1)
            countsBack = inTmuxPane
            let step: WheelScroll.Step = events > 0 ? .up : .down
            sendWheel(Array(repeating: step, count: abs(events)), at: CGPoint(x: bounds.midX, y: bounds.midY), ticks: false)
        }
        return route
    }

    // MARK: The live bottom

    /// A tmux pane the wheel scrolled up: it is in copy mode.
    var isUpInPane: Bool { scrollBack.isUp }

    /// Up from the live bottom: a tmux pane the wheel scrolled up, or SwiftTerm's own scrollback.
    override var isScrolledBack: Bool {
        scrollBack.isUp || super.isScrolledBack
    }

    /// The person types, or leaves the pane: the wheel steps no longer say where the pane is.
    func forgetScrollBack() {
        guard scrollBack.isUp else { return }
        scrollBack.typed()
        scrollChanged()
    }

    /// The wheel steps that bring the pane back down; at the bottom tmux leaves copy mode. A
    /// plain `q` would leave it at once, but it types into the agent when the pane is not in copy
    /// mode; a step down past the bottom does nothing.
    override func jumpToBottom() {
        stopCoast()
        sendWheel(scrollBack.jump(), at: CGPoint(x: bounds.midX, y: bounds.midY))
        super.jumpToBottom()
    }

    override func insertText(_ text: String) {
        forgetScrollBack()
        onAsksCopy()
        super.insertText(text)
    }

    override func deleteBackward() {
        forgetScrollBack()
        super.deleteBackward()
    }

    override func pressesBegan(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        forgetScrollBack()
        onAsksCopy()
        super.pressesBegan(presses, with: event)
    }

    /// The status line is the first or the last row, and a finger may land a row or a column off.
    /// The content holds the whole buffer, so the visible row is the content row less `yDisp`.
    private func tapsLabel(at point: CGPoint) -> Bool {
        let terminal = getTerminal()
        let cell = cellSize
        let col = Int(point.x / cell.width)
        let row = Int(point.y / cell.height) - terminal.buffer.yDisp
        for status in [0, terminal.rows - 1] where abs(row - status) <= 1 {
            if let label = labelColumns(row: status), (label.lowerBound - 1...label.upperBound).contains(col) {
                return true
            }
        }
        return false
    }

    /// A jumped tmux pane shows the way back in its status line; the console does not.
    var inTmuxPane: Bool {
        let terminal = getTerminal()
        return [0, terminal.rows - 1].contains { labelColumns(row: $0) != nil }
    }

    private func labelColumns(row: Int) -> Range<Int>? {
        let terminal = getTerminal()
        let cells = (0..<terminal.cols).map { terminal.getCharacter(col: $0, row: row) ?? " " }
        return HomeKey.labelColumns(in: cells)
    }
}

/// The delegate of the row menu's hold: it begins only where `holdOpensMenu` says.
private final class HoldGate: NSObject, UIGestureRecognizerDelegate {
    weak var view: ConsoleTerminalView?

    func gestureRecognizerShouldBegin(_ gesture: UIGestureRecognizer) -> Bool {
        guard let view else { return false }
        return view.holdOpensMenu(at: gesture.location(in: view))
    }
}
