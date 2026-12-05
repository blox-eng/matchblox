import MatchbloxKit
import SwiftTerm
import UIKit

/// An agent's terminal as both screens show it, the console and a session: hardware keys, a
/// long-press that selects text with its edit menu (Copy, Open link, Paste), the match head through
/// SwiftTerm's own scrollback, and a pinch that makes the text bigger or smaller. Inside a
/// navigation stack, a swipe in from the left edge goes back and selects nothing.
class AgentTerminalView: TerminalView {
    /// Called when the terminal takes or gives up the keyboard.
    var onFocus: @MainActor (Bool) -> Void = { _ in }
    /// Called when the terminal goes up from its live bottom (true) or comes back (false).
    var onScrolledBack: @MainActor (Bool) -> Void = { _ in }
    /// Called for each key typed or deleted: the match head's coast stops, so it cannot scroll
    /// the pane back into copy mode under the new text.
    var onTyped: @MainActor () -> Void = {}
    /// A tap on a link: the link, and the place on screen it was tapped.
    var onLink: @MainActor (String, CGRect) -> Void = { _, _ in }
    /// Called as the selection changes: the URL it holds, whole, or nil.
    var onSelectedLink: @MainActor (String?) -> Void = { _ in }

    /// SwiftTerm does not declare this trait, so UIKit would keep inline predictions on.
    @objc var inlinePredictionType: UITextInlinePredictionType = .no

    /// A swipe's or a pinch's tick.
    let tick = UISelectionFeedbackGenerator()
    /// The word a hold selected, while its press drags the selection on.
    private var heldWord: (start: Position, end: Position)?
    /// SwiftTerm's long-press is selecting: the terminal takes no keys meanwhile.
    fileprivate var selecting = false
    private var selectionHandles: [SelectionHandle] = []
    private var selectionLens: UIImageView?
    private var selectionGrabOffset: CGPoint?
    /// A vertical swipe on an agent that reads the mouse: wheel steps, then a short coast.
    private var swipeWheel: UIPanGestureRecognizer?
    private var swipeSteps = WheelScroll(cellHeight: 0)
    private var swipeCoast: (link: CADisplayLink, start: CFTimeInterval, velocity: CGFloat, carried: CGFloat)?
    private let selectGate = SelectGate()
    private lazy var editMenu = UIEditMenuInteraction(delegate: selectGate)
    /// The size the text has now; a pinch changes it, in whole points.
    private(set) var textSize: TextSize
    private var pinchStart: TextSize?
    private var scrolledBack = false
    /// The navigation stack's swipe back, once the view shows in one.
    private weak var stackPop: UIGestureRecognizer?
    nonisolated(unsafe) private var sizeObserver: NSObjectProtocol?

    static func font(_ size: TextSize) -> UIFont {
        UIFont.monospacedSystemFont(ofSize: CGFloat(size.points), weight: .regular)
    }

    /// True while the text document holds only the placeholder space of `keepDeleteRepeating`.
    private var deletePlaceholder = false

    init(textSize: TextSize) {
        self.textSize = textSize
        super.init(frame: .zero, font: AgentTerminalView.font(textSize))

        // SwiftTerm's long-press only shows its menu, and the drag after it went to tmux as a
        // mouse drag (#492): the same press selects the word and drags the selection on.
        // Its start gave the terminal the keys, which moved the belt or raised the keyboard: each
        // resize made SwiftTerm drop the selection (processSizeChange). The hold takes no keys,
        // and the menu is the app's own, which needs none.
        selectGate.view = self
        for other in gestureRecognizers ?? [] where other is UILongPressGestureRecognizer {
            other.delegate = selectGate
            other.addTarget(self, action: #selector(selectHeld))
        }
        addInteraction(editMenu)
        delegate = self
        selectionHandleColor = .clear
        for isStart in [true, false] {
            let handle = SelectionHandle(isStart: isStart)
            let pan = UIPanGestureRecognizer(target: self, action: #selector(resizeSelection))
            pan.delegate = handle
            handle.addGestureRecognizer(pan)
            for other in gestureRecognizers ?? [] where other is UIPanGestureRecognizer || other is UILongPressGestureRecognizer {
                other.require(toFail: pan)
            }
            addSubview(handle)
            selectionHandles.append(handle)
        }

        // Two fingers: the one-finger pans, the taps and the long-presses fail at once.
        addGestureRecognizer(UIPinchGestureRecognizer(target: self, action: #selector(pinched)))

        // A full-screen agent that reads the mouse has no scrollback here: a vertical swipe is
        // its wheel. On any other screen the pan fails at once and the scroll view scrolls.
        let swipe = UIPanGestureRecognizer(target: self, action: #selector(swiped))
        swipe.maximumNumberOfTouches = 1
        panGestureRecognizer.require(toFail: swipe)
        addGestureRecognizer(swipe)
        swipeWheel = swipe

        // A change in the Island screen reaches a terminal that is open.
        sizeObserver = NotificationCenter.default.addObserver(forName: UserDefaults.didChangeNotification, object: nil, queue: .main) {
            [weak self] _ in MainActor.assumeIsolated { self?.show(TextSize.load(from: .standard)) }
        }
    }

    required init?(coder: NSCoder) { nil }

    deinit {
        if let sizeObserver { NotificationCenter.default.removeObserver(sizeObserver) }
    }

    /// SwiftTerm adds its mouse and selection pans only once it needs them: they wait for the
    /// selection's handles, and for the stack's swipe back, too.
    override func addGestureRecognizer(_ gesture: UIGestureRecognizer) {
        super.addGestureRecognizer(gesture)
        guard gesture is UIPanGestureRecognizer || gesture is UILongPressGestureRecognizer else { return }
        for handle in selectionHandles {
            for pan in handle.gestureRecognizers ?? [] { gesture.require(toFail: pan) }
        }
        if let stackPop { gesture.require(toFail: stackPop) }
    }

    /// In a navigation stack the pans and long-presses, the selection's included, wait for its
    /// swipe back. That swipe begins only within the left edge, so the pop wins there and
    /// elsewhere fails at the touch's start.
    override func didMoveToWindow() {
        super.didMoveToWindow()
        var responder = next
        while let current = responder, !(current is UIViewController) { responder = current.next }
        guard window != nil, let pop = (responder as? UIViewController)?.navigationController?.interactivePopGestureRecognizer,
              pop !== stackPop else { return }
        stackPop = pop
        let handlePans = selectionHandles.flatMap { $0.gestureRecognizers ?? [] }
        for gesture in (gestureRecognizers ?? []) + handlePans
        where gesture is UIPanGestureRecognizer || gesture is UILongPressGestureRecognizer {
            gesture.require(toFail: pop)
        }
    }

    /// A lift ends any hold: the terminal may take the keys again.
    override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent?) {
        selecting = false
        super.touchesEnded(touches, with: event)
    }

    override func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent?) {
        selecting = false
        super.touchesCancelled(touches, with: event)
    }

    override func becomeFirstResponder() -> Bool {
        if selecting, !isFirstResponder { return false }
        let became = super.becomeFirstResponder()
        if became { onFocus(true) }
        return became
    }

    override func resignFirstResponder() -> Bool {
        let resigned = super.resignFirstResponder()
        if resigned { onFocus(false) }
        return resigned
    }

    override func gestureRecognizerShouldBegin(_ gesture: UIGestureRecognizer) -> Bool {
        // Two fingers pinch: the scroll view's pan and SwiftTerm's pans do not take them.
        if gesture is UIPanGestureRecognizer, gesture.numberOfTouches > 1 {
            return false
        }
        if gesture === swipeWheel, let pan = gesture as? UIPanGestureRecognizer {
            let velocity = pan.velocity(in: self)
            return headWheels && !selection.active && abs(velocity.y) > abs(velocity.x)
        }
        return super.gestureRecognizerShouldBegin(gesture)
    }

    @objc private func swiped(_ pan: UIPanGestureRecognizer) {
        switch pan.state {
        case .began, .changed:
            if pan.state == .began {
                endSwipeCoast()
                swipeSteps = WheelScroll(cellHeight: cellSize.height)
            }
            let dy = pan.translation(in: self).y
            pan.setTranslation(.zero, in: self)
            sendWheel(swipeSteps.move(dy))
        case .ended:
            let link = CADisplayLink(target: self, selector: #selector(swipeCoasted))
            swipeCoast = (link, CACurrentMediaTime(), pan.velocity(in: self).y, 0)
            link.add(to: .main, forMode: .common)
        default:
            break
        }
    }

    @objc private func swipeCoasted(_ link: CADisplayLink) {
        guard var coast = swipeCoast else { return }
        let elapsed = link.timestamp - coast.start
        let carried = WheelScroll.coast(velocity: coast.velocity, after: elapsed)
        sendWheel(swipeSteps.move(carried - coast.carried))
        coast.carried = carried
        swipeCoast = coast
        if elapsed >= WheelScroll.coastTime { endSwipeCoast() }
    }

    /// The display link holds the view until it stops.
    private func endSwipeCoast() {
        swipeCoast?.link.invalidate()
        swipeCoast = nil
    }

    /// SwiftTerm's long-press began: the word under the finger is selected. A drag of the same
    /// press moves the far end, the word's other end staying put, and the menu, Copy with it,
    /// shows when the finger lifts.
    @objc private func selectHeld(_ press: UILongPressGestureRecognizer) {
        switch press.state {
        case .began:
            if let spot = cell(at: press.location(in: self)) {
                let buffer = getTerminal().buffer
                selection.selectWordOrExpression(at: Position(col: spot.col, row: spot.row + buffer.yDisp), in: buffer)
            }
            heldWord = selection.active ? (selection.start, selection.end) : nil
            if selection.active { showSelectionLens(at: press.location(in: self)) }
        case .changed:
            guard let word = heldWord, let spot = cell(at: press.location(in: self)) else { return }
            let at = Position(col: spot.col, row: spot.row + getTerminal().buffer.yDisp)
            selection.pivot = Position.compare(at, word.start) == .before ? word.end : word.start
            selection.pivotExtend(row: spot.row, col: spot.col)
            showSelectionLens(at: press.location(in: self))
        case .ended:
            heldWord = nil
            selecting = false
            hideSelectionLens()
            guard selection.active else { return }
            UIMenuController.shared.hideMenu()
            editMenu.presentEditMenu(with: UIEditMenuConfiguration(identifier: nil, sourcePoint: press.location(in: self)))
        default:
            heldWord = nil
            selecting = false
            hideSelectionLens()
        }
    }

    @objc private func resizeSelection(_ pan: UIPanGestureRecognizer) {
        guard let handle = pan.view as? SelectionHandle else { return }
        let point = pan.location(in: self)
        // The end moves with the finger from where it touched the handle. A pan's translation
        // starts only once the pan is recognized, about 10 pt later: the end then trailed the
        // finger by a letter.
        let target = selectionGrabOffset.map { CGPoint(x: point.x + $0.x, y: point.y + $0.y) }
        switch pan.state {
        case .began:
            editMenu.dismissMenu()
            selecting = true
            let endpoint = handle.isStart ? selection.start : selection.end
            selection.pivot = handle.isStart ? selection.end : selection.start
            selection.selectionMode = .character
            let center = CGPoint(x: (CGFloat(endpoint.col) + 0.5) * cellSize.width,
                                 y: (CGFloat(endpoint.row) + 0.5) * cellSize.height)
            let touched = convert(handle.touchDown, from: handle)
            selectionGrabOffset = CGPoint(x: center.x - touched.x, y: center.y - touched.y)
            showSelectionLens(at: center)
        case .changed:
            guard let target, let spot = cell(at: target) else { return }
            selection.pivotExtend(row: spot.row, col: spot.col)
            showSelectionLens(at: target)
        case .ended, .cancelled, .failed:
            // The lift may carry the finger's last move, which no .changed reported.
            if pan.state == .ended, let target, let spot = cell(at: target) {
                selection.pivotExtend(row: spot.row, col: spot.col)
            }
            selecting = false
            selectionGrabOffset = nil
            hideSelectionLens()
            if pan.state == .ended, selection.active {
                editMenu.presentEditMenu(with: UIEditMenuConfiguration(identifier: nil, sourcePoint: point))
            }
        default: break
        }
    }

    private func updateSelectionHandles() {
        guard selectionHandles.count == 2 else { return }
        for handle in selectionHandles {
            handle.isHidden = !selection.active
            guard selection.active else { continue }
            let position = handle.isStart ? selection.start : selection.end
            let x = CGFloat(position.col + (handle.isStart ? 0 : 1)) * cellSize.width
            let y = CGFloat(position.row + (handle.isStart ? 0 : 1)) * cellSize.height
            handle.center = CGPoint(x: x, y: y)
            bringSubviewToFront(handle)
        }
    }

    private func showSelectionLens(at point: CGPoint) {
        let size = CGSize(width: 120, height: 54)
        let lens = selectionLens ?? UIImageView(frame: CGRect(origin: .zero, size: size))
        if selectionLens == nil {
            lens.layer.cornerRadius = size.height / 2
            lens.layer.borderWidth = 2
            lens.layer.borderColor = UIColor.secondaryLabel.cgColor
            lens.clipsToBounds = true
            lens.isUserInteractionEnabled = false
            addSubview(lens)
            selectionLens = lens
        }
        lens.isHidden = true
        let renderer = UIGraphicsImageRenderer(size: size)
        lens.image = renderer.image { context in
            context.cgContext.translateBy(x: size.width / 2 - point.x * 1.8, y: size.height / 2 - point.y * 1.8)
            context.cgContext.scaleBy(x: 1.8, y: 1.8)
            layer.render(in: context.cgContext)
        }
        let visible = CGRect(origin: contentOffset, size: bounds.size)
        lens.center = CGPoint(x: min(max(point.x, visible.minX + size.width / 2), visible.maxX - size.width / 2),
                              y: max(visible.minY + size.height / 2, point.y - 70))
        lens.isHidden = false
        bringSubviewToFront(lens)
    }

    private func hideSelectionLens() {
        selectionLens?.removeFromSuperview()
        selectionLens = nil
    }

    override func selectionChanged(source: Terminal) {
        super.selectionChanged(source: source)
        updateSelectionHandles()
        onSelectedLink(selection.active ? TerminalLink.url(inSelection: selection.getSelectedText()) : nil)
    }

    /// Each whole point of a pinch ticks once. The phone keeps the size when the fingers lift.
    @objc private func pinched(_ pinch: UIPinchGestureRecognizer) {
        switch pinch.state {
        case .began:
            tick.prepare()
            pinchStart = textSize
        case .changed:
            guard let pinchStart else { return }
            let before = textSize
            show(pinchStart.pinched(pinch.scale))
            if textSize != before { tick.selectionChanged() }
        case .ended, .cancelled:
            pinchStart = nil
            textSize.save(to: .standard)
        default:
            pinchStart = nil
        }
    }

    /// SwiftTerm counts the columns and rows again, and `sizeChanged` tells the host.
    private func show(_ size: TextSize) {
        guard size != textSize else { return }
        textSize = size
        font = Self.font(size)
    }

    /// The visible cell under `point`, kept on the screen; nil before the terminal has a size.
    func cell(at point: CGPoint) -> (col: Int, row: Int)? {
        let terminal = getTerminal()
        guard terminal.cols > 0, terminal.rows > 0 else { return nil }
        let size = cellSize
        let col = min(max(Int(point.x / size.width), 0), terminal.cols - 1)
        let row = min(max(Int(point.y / size.height) - terminal.buffer.yDisp, 0), terminal.rows - 1)
        return (col, row)
    }

    /// SwiftTerm's own cell size (`computeFontDimensions`), which it does not make public.
    var cellSize: CGSize {
        CGSize(
            width: "W".size(withAttributes: [.font: font]).width,
            height: ceil((font.ascender - font.descender + font.leading) * lineSpacing)
        )
    }

    // MARK: The match head

    /// The match head on the belt rolled `lines` lines (positive: older). Returns where they went.
    func head(lines: Int) -> HeadRoute {
        let route = HeadRoute.route(readsMouse: headWheels, inTmuxPane: false, canScroll: canScroll,
                                    position: scrollPosition, scrollBackSteps: 0, older: lines > 0)
        switch route {
        case .scrollback:
            if lines > 0 { scrollUp(lines: lines) } else { scrollDown(lines: -lines) }
            scrollChanged()
        case .wheel:
            endSwipeCoast()
            let events = WheelBurst.steps(lines: lines, linesPerStep: 1)
            sendWheel(Array(repeating: events > 0 ? .up : .down, count: abs(events)))
        default:
            break
        }
        return route
    }

    /// The agent reads the mouse, as a full-screen agent such as Claude Code does: it has no
    /// scrollback here, so the match head scrolls it with wheel events. The console's own head
    /// sends its wheel first.
    var headWheels: Bool { getTerminal().mouseMode != .off }

    /// The wheel's steps at the middle of the screen, encoded for the agent's mouse protocol.
    private func sendWheel(_ steps: [WheelScroll.Step]) {
        let point = CGPoint(x: bounds.midX, y: contentOffset.y + bounds.height / 2)
        guard !steps.isEmpty, let spot = cell(at: point) else { return }
        let terminal = getTerminal()
        for step in steps {
            let flags = terminal.encodeButton(button: step.button, release: false, shift: false, meta: false, control: false)
            terminal.sendEvent(buttonFlags: flags, x: spot.col, y: spot.row, pixelX: Int(point.x), pixelY: Int(bounds.height / 2))
        }
    }

    /// VoiceOver pages with the match head: a screen of lines at once.
    func headPage(older: Bool) -> HeadRoute {
        head(lines: (older ? 1 : -1) * max(getTerminal().rows, 1))
    }

    // MARK: The live bottom

    /// Up from the live bottom in SwiftTerm's own scrollback.
    var isScrolledBack: Bool {
        canScroll && scrollPosition < 1
    }

    /// Tells `onScrolledBack` when the terminal leaves the live bottom or comes back to it.
    func scrollChanged() {
        let up = isScrolledBack
        guard up != scrolledBack else { return }
        scrolledBack = up
        onScrolledBack(up)
    }

    func jumpToBottom() {
        if canScroll { scroll(toPosition: 1) }
        scrollChanged()
    }

    /// SwiftTerm moves its top row (`yDisp`) with the finger but not with the coast after a
    /// swipe, so a hold, Copy and the live bottom went by the row where the finger lifted, rows
    /// away from the text on screen. Up in the history, the top row follows the coast.
    override var contentOffset: CGPoint {
        didSet {
            let height = cellSize.height
            guard isDecelerating, !isTracking, isScrolledBack, height > 0 else { return }
            let row = Int(floor(contentOffset.y / height))
            if row != getTerminal().buffer.yDisp { scrollTo(row: row, notifyAccessibility: false) }
        }
    }

    /// Following the coast drops SwiftTerm's offset within the top row, so its next scroll update
    /// put the top row flush and the text jumped by up to a row under a still finger. Up in the
    /// history a swipe's coast ends on a whole row, where the two agree.
    @objc func scrollViewWillEndDragging(_ scrollView: UIScrollView, withVelocity velocity: CGPoint,
                                         targetContentOffset: UnsafeMutablePointer<CGPoint>) {
        let height = cellSize.height
        let bottom = contentSize.height - bounds.height + adjustedContentInset.bottom
        guard velocity.y != 0, height > 0, targetContentOffset.pointee.y < bottom - height else { return }
        let row = (targetContentOffset.pointee.y / height).rounded() * height
        targetContentOffset.pointee.y = max(0, min(row, bottom))
    }

    override func insertText(_ text: String) {
        onTyped()
        dropDeletePlaceholder()
        super.insertText(text)
    }

    /// The placeholder goes before SwiftTerm sees the delete: deleting a trailing space arms its
    /// auto-period undo, and the next "." would reach the agent as a space.
    override func deleteBackward() {
        onTyped()
        dropDeletePlaceholder()
        super.deleteBackward()
        keepDeleteRepeating()
    }

    /// The keyboard repeats a held delete only while the text document has text before the
    /// cursor. SwiftTerm 1.20's document holds only what this keyboard typed since the last
    /// Return, so over the agent's own text a held delete sent one backspace. Once a delete
    /// empties it, the document gets one space, never sent, and the keyboard goes on deleting.
    /// SwiftTerm 1.99.5 does the same inside (#861); its 1.99 API is not the one this app uses.
    private func keepDeleteRepeating() {
        guard !hasText, markedTextRange == nil else { return }
        quietly {
            setMarkedText(" ", selectedRange: NSRange(location: 1, length: 0))
            markedTextRange = nil
        }
        deletePlaceholder = true
    }

    /// Typed text starts a new document: kept, the placeholder would be part of what the keyboard
    /// corrects, and a correction would send a backspace for it.
    private func dropDeletePlaceholder() {
        guard deletePlaceholder else { return }
        deletePlaceholder = false
        guard markedTextRange == nil, let all = textRange(from: beginningOfDocument, to: endOfDocument),
              text(in: all) == " " else { return }
        quietly {
            selectedTextRange = all
            setMarkedText(nil, selectedRange: NSRange(location: 0, length: 0))
        }
    }

    /// Changes the text document without sending a key, and tells the keyboard once around the
    /// change: SwiftTerm's own notes would show it the placeholder as marked text for a moment.
    private func quietly(_ change: () -> Void) {
        let keyboard = inputDelegate
        keyboard?.selectionWillChange(self)
        keyboard?.textWillChange(self)
        inputDelegate = nil
        change()
        inputDelegate = keyboard
        keyboard?.textDidChange(self)
        keyboard?.selectionDidChange(self)
    }

    override func pressesBegan(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        onTyped()
        super.pressesBegan(presses, with: event)
    }

    #if DEBUG
    /// With `-uiTestTerminalText` the UI tests read the lines the terminal shows: its value is
    /// those lines, and the `ui-test-rows` element beside it lists each one with its row's frame.
    private static let showsText = ProcessInfo.processInfo.arguments.contains("-uiTestTerminalText")
    private lazy var rowsNote = RowsNote(terminal: self)
    /// The value set on the view, such as the console's click note. Read back through `super`,
    /// it reached the UI tests empty.
    private var note: String?

    override var accessibilityValue: String? {
        get { Self.showsText ? screenText : note }
        set { note = newValue }
    }

    override func didMoveToSuperview() {
        super.didMoveToSuperview()
        if Self.showsText { superview?.addSubview(rowsNote) }
    }

    /// The screen as text. A cell the program never drew holds NUL, and a space may be such a cell.
    var screenText: String {
        let terminal = getTerminal()
        return (0..<terminal.rows).map { row in
            let cells: [Character] = (0..<terminal.cols).map { col in
                let cell = terminal.getCharacter(col: col, row: row) ?? " "
                return cell == "\0" ? " " : cell
            }
            return String(cells)
        }.joined(separator: "\n")
    }

    /// Each visible line as `x y width height`, its row's frame in window points, a tab, its text.
    fileprivate var rowsText: String {
        let height = cellSize.height
        let top = getTerminal().buffer.yDisp
        return screenText.components(separatedBy: "\n").enumerated().map { row, line in
            let frame = convert(CGRect(x: 0, y: CGFloat(top + row) * height, width: bounds.width, height: height), to: nil)
            return "\(frame.minX) \(frame.minY) \(frame.width) \(frame.height)\t\(line)"
        }.joined(separator: "\n")
    }
    #endif
}

#if DEBUG
/// The `ui-test-rows` element: a point the eye cannot see, whose value is the terminal's rows.
private final class RowsNote: UIView {
    weak var terminal: AgentTerminalView?

    init(terminal: AgentTerminalView) {
        self.terminal = terminal
        super.init(frame: CGRect(x: 0, y: 0, width: 1, height: 1))
        isUserInteractionEnabled = false
        isAccessibilityElement = true
        accessibilityIdentifier = "ui-test-rows"
    }

    required init?(coder: NSCoder) { nil }

    override var accessibilityValue: String? {
        get { terminal?.rowsText }
        set {}
    }
}
#endif

/// The selecting hold's gate and menu: the hold marks that it selects before SwiftTerm's own
/// handler asks for the keys, and the menu offers Copy, Open link (a URL in the selection, whole)
/// and Paste.
@MainActor
private final class SelectGate: NSObject, UIGestureRecognizerDelegate, UIEditMenuInteractionDelegate {
    weak var view: AgentTerminalView?

    func gestureRecognizerShouldBegin(_ gesture: UIGestureRecognizer) -> Bool {
        view?.selecting = true
        return true
    }

    func editMenuInteraction(_ interaction: UIEditMenuInteraction, menuFor configuration: UIEditMenuConfiguration,
                             suggestedActions: [UIMenuElement]) -> UIMenu? {
        guard let view, view.selection.active else { return nil }
        let text = view.selection.getSelectedText()
        var items: [UIMenuElement] = [UIAction(title: "Copy") { [weak view] _ in
            UIPasteboard.general.string = text
            view?.selection.selectNone()
        }]
        if let link = TerminalLink.url(inSelection: text) {
            items.append(UIAction(title: "Open link") { [weak view] _ in
                guard let view else { return }
                view.onLink(link, CGRect(origin: configuration.sourcePoint, size: .zero))
            })
        }
        if UIPasteboard.general.hasStrings {
            items.append(UIAction(title: "Paste") { [weak view] _ in view?.paste(nil) })
        }
        return UIMenu(children: items)
    }
}

/// A generous touch target around each end of the highlighted text.
private final class SelectionHandle: UIView, UIGestureRecognizerDelegate {
    let isStart: Bool

    init(isStart: Bool) {
        self.isStart = isStart
        super.init(frame: CGRect(x: 0, y: 0, width: 44, height: 44))
        backgroundColor = .clear
        isHidden = true
    }

    required init?(coder: NSCoder) { nil }

    /// Where the finger first touched, in the handle's own space. The pan hears the touch
    /// at once; the view's own touchesBegan waits behind the scroll view's content delay.
    private(set) var touchDown = CGPoint(x: 22, y: 22)

    func gestureRecognizer(_ gesture: UIGestureRecognizer, shouldReceive touch: UITouch) -> Bool {
        touchDown = touch.location(in: self)
        return true
    }

    override func draw(_ rect: CGRect) {
        UIColor.systemBlue.setFill()
        let y: CGFloat = isStart ? 12 : 24
        UIBezierPath(roundedRect: CGRect(x: 21, y: y, width: 2, height: 8), cornerRadius: 1).fill()
        UIBezierPath(ovalIn: CGRect(x: 17, y: isStart ? 4 : 32, width: 10, height: 10)).fill()
    }
}
