import MatchbloxKit
import SwiftTerm
import SwiftUI
import UIKit

/// A session on the navigation path, known by its computer and phone id only: the name the
/// feed gives later must not pop and push the screen again.
struct SessionPath: Hashable {
    let place: SessionPlace

    static func == (a: SessionPath, b: SessionPath) -> Bool {
        a.place.target.host.fingerprint == b.place.target.host.fingerprint && a.place.target.id == b.place.target.id
    }

    func hash(into hasher: inout Hasher) {
        hasher.combine(place.target.host.fingerprint)
        hasher.combine(place.target.id)
    }
}

/// One open session's stream: what its computer's link says, drawn on the terminal in order,
/// and the keys typed on it, to its own stream only. It keeps nothing on disk.
@MainActor
@Observable
final class SessionStream {
    let path: SessionPath
    /// The router's count of opens: a second tap on the same session opens a new stream.
    let opens: Int
    /// The machine the session runs on, as the top bar names it.
    let computer: String
    /// The paired computer the link goes to: `computer`, or the desk that relays it.
    let via: String
    /// The machine the open names to the desk: "" for its own, nil for the desk's list to name.
    let machine: String?
    /// The feed's name for the session: "" until the feed names it.
    private(set) var name: String
    private(set) var sessionID: String
    /// The screen follows the pane's phase, not each byte it draws.
    private(set) var phase: PaneScreen.Phase
    @ObservationIgnored private var screen: PaneScreen
    @ObservationIgnored let core: HostLinkCore?
    @ObservationIgnored private var reading: Task<Void, Never>?
    @ObservationIgnored private var sizing: Task<Void, Never>?
    @ObservationIgnored private var closed = false
    @ObservationIgnored private let keys: AsyncStream<PaneInput>.Continuation
    @ObservationIgnored private weak var terminal: AgentTerminalView?
    /// True while the terminal parses output. tmux has answered the agent's queries (cursor
    /// position, terminal identity, colours) already; the terminal answers them again while it
    /// parses, and those answers must not reach the agent as typed keys.
    @ObservationIgnored private var feeding = false
    /// The session ended on its computer: the line says so.
    @ObservationIgnored var onEnded: (String) -> Void = { _ in }

    /// `machine` is the target's, or the one home's list names for it.
    init(place: SessionPlace, opens: Int, link: (core: HostLinkCore, computer: String)?, machine: String?) {
        let via = link?.computer ?? place.target.host.label
        let computer = machine.flatMap { $0.isEmpty ? nil : $0 } ?? via
        var screen = PaneScreen(name: place.target.name, host: computer, via: via)
        if link == nil { _ = screen.apply(.stopped(line: PaneScreen.notPairedLine(host: via))) }
        path = SessionPath(place: place)
        self.opens = opens
        core = link?.core
        self.computer = computer
        self.via = via
        self.machine = machine
        name = place.target.name
        sessionID = place.target.id
        self.screen = screen
        phase = screen.phase
        let (typed, keys) = AsyncStream<PaneInput>.makeStream()
        self.keys = keys
        if let core = link?.core {
            Task { for await input in typed { await core.input(input) } }
        }
    }

    var openingLine: String { PaneScreen.openingLine(name: name, host: computer) }

    /// A session with no link has nothing to dial, and one whose machine the desk lost waits for
    /// the desk: its screen offers no Try again.
    var canTryAgain: Bool { core != nil && !reconnecting }

    /// The line over a dimmed screen: this phone's link, or the desk's to the session's machine.
    private(set) var reach: String?
    private var reconnecting = false

    /// The link dials now, not at its next try. A refused session opens again: the pane comes
    /// back at the opening line, and its terminal opens the stream at its size.
    func tryAgain() {
        guard let core else { return }
        Task {
            await core.tryAgain()
            guard case .refused = phase, !closed else { return }
            reading = nil
            screen = PaneScreen(name: name, host: computer, via: via)
            phase = screen.phase
            reach = nil
            reconnecting = false
        }
    }

    /// The feed named the session: every later line says the name.
    func named(_ name: String) {
        guard name != self.name else { return }
        self.name = name
        screen.name = name
    }

    /// A new terminal draws what the screen shows already.
    func attach(_ terminal: AgentTerminalView) {
        self.terminal = terminal
        if !screen.lastFeed.isEmpty { feed(screen.lastFeed) }
    }

    /// The terminal has its size: the pane opens at it, once.
    func open(cols: Int, rows: Int) {
        guard reading == nil, !closed, let core = core else { return }
        let id = sessionID
        let machine = machine
        reading = Task {
            for await event in await core.openPane(id: id, host: machine, cols: cols, rows: rows) {
                guard !Task.isCancelled, sessionID == id else { break }
                apply(event)
            }
        }
    }

    /// The terminal's rows changed, as when the keyboard rises: once it settles the pane takes the
    /// new size, so the agent draws its input line in the rows left.
    func resize(cols: Int, rows: Int) {
        sizing?.cancel()
        guard !closed, let core = core else { return }
        let id = sessionID
        sizing = Task {
            try? await Task.sleep(for: .milliseconds(150))
            guard !Task.isCancelled else { return }
            await core.size(id: id, cols: cols, rows: rows)
        }
    }

    func send(_ bytes: [UInt8]) {
        guard !feeding, let input = screen.input(bytes) else { return }
        #if DEBUG
        UITestLog.shared.add("sent")
        #endif
        keys.yield(input)
    }

    /// Home's list says whether the desk reaches the session's machine now. The desk's own
    /// session hears nothing of it.
    func machine(reachable: Bool) {
        guard computer != via, !closed else { return }
        apply(reachable ? .machineBack : .machineDropped)
    }

    func followHandoff(to id: String) {
        guard !closed, sessionID != id else { return }
        suspendTerminal()
        sessionID = id
    }

    func suspendTerminal() {
        guard !closed else { return }
        reading?.cancel()
        reading = nil
        sizing?.cancel()
        screen = PaneScreen(name: name, host: computer, via: via)
        phase = screen.phase
        reach = nil
        reconnecting = false
    }

    /// Ends the stream, which closes the session on its computer. No key goes after it.
    func close() {
        closed = true
        reading?.cancel()
        reading = nil
        sizing?.cancel()
        keys.finish()
        screen.close()
    }

    private func apply(_ event: PaneEvent) {
        if let bytes = screen.apply(event) { feed(bytes) }
        if screen.reach != reach { reach = screen.reach }
        if screen.reconnecting != reconnecting { reconnecting = screen.reconnecting }
        guard screen.phase != phase else { return }
        phase = screen.phase
        if case .ended(let line) = phase { onEnded(line) }
    }

    /// A fresh screen comes as one reset frame in one feed, so the frame shown stays until the
    /// new one is whole.
    private func feed(_ bytes: [UInt8]) {
        guard let terminal else { return }
        // SwiftTerm 1.20 sends its answers during feed, on this thread: see `feeding`.
        feeding = true
        terminal.feed(byteArray: bytes[...])
        feeding = false
        #if DEBUG
        if UITestLog.logsFrames {
            UITestLog.shared.add(terminal.screenText.allSatisfy(\.isWhitespace) ? "empty" : "frame")
        }
        #endif
    }
}

/// The native session screen: a top bar with `‹`, the session's dot, name and computer; the agent's
/// pane, streamed; the belt under it. Away from the screen a cover hides the pane, so the app
/// switcher's snapshot holds none of it.
struct SessionView: View {
    let stream: SessionStream
    /// The session's island dot, as the desk names it now: it changes with the session.
    var dot: IslandLook.Dot?
    var agent: String?
    /// The session's view as its machine keeps it (`PhoneSession.view`); nil while the list
    /// lacks the session, as just after a handoff.
    var view: String?
    /// How full the session's context is, in percent; nil when its machine does not say.
    var context: Int?
    let onBack: () -> Void
    let onBox: () -> Void
    /// In `SessionDeck`, ☰ brings the list in place of `‹`, and the belt's `◂ matchblox` does too.
    @Environment(\.showSessions) private var showSessions
    private var back: () -> Void { showSessions ?? onBack }

    @Environment(\.scenePhase) private var scenePhase
    /// An open that takes a moment says what it opens; a quick one draws with no line at all.
    @State private var saysOpening = false
    /// The toggle's choice on this screen; nil follows the machine's view.
    @State private var chatMode: Bool?
    /// The machine's last view of the session, kept while the list lacks it.
    @State private var lastView = ""
    @State private var chat = ChatDemo()
    @State private var chatAgent: String?
    @State private var showsChatContext = false
    @State private var chatNeedsReload = false
    @State private var chatReload = 0
    /// The review the chat's sidebar opened, and a count of the ones that closed.
    @State private var sessionReview: ReviewCard?
    @State private var reviewsClosed = 0

    private var isDemo: Bool { stream.path.place.target.host.isDemo }

    /// The demo's chat is api-fix's. A session shows its chat as its machine says: chat first for
    /// Claude Code and Codex, and none for an agent with no chat or a machine older than the chat.
    private var offersChat: Bool {
        if isDemo { return stream.name == "api-fix" }
        return stream.core != nil && !machineView.isEmpty
    }

    private var machineView: String { view ?? lastView }

    private var showsChat: Bool { offersChat && (chatMode ?? (isDemo || machineView == "chat")) }

    /// Shows the other view at once, and keeps the choice on the session's machine.
    private func toggleChat() {
        let open = !showsChat
        setChat(open)
        guard !isDemo, let core = stream.core else { return }
        let id = stream.sessionID
        let machine = stream.machine
        Task { try? await core.keepChatView(open ? "chat" : "terminal", id: id, machine: machine) }
    }

    private func setChat(_ open: Bool) {
        UIApplication.shared.sendAction(#selector(UIResponder.resignFirstResponder), to: nil, from: nil, for: nil)
        if !open { showsChatContext = false }
        chatMode = open
    }

    /// The chat's sidebar opens the review of the session's change, for a session on the host
    /// the app reaches: `machine` is "" for its own. A review act names no machine, so for a
    /// session the desk relays from another machine, or one no list names yet, the desk would
    /// read and paste into its own pane: no review there.
    private var openReview: ((ReviewCard, ReviewPlace?) -> Void)? {
        guard stream.core != nil, stream.machine == "", stream.computer == stream.via else { return nil }
        return { card, place in
            if let place { ReviewBox.places.keep(place, for: card) }
            sessionReview = card
        }
    }

    private func closeReview() {
        sessionReview = nil
        reviewsClosed += 1
    }

    var body: some View {
        VStack(spacing: 0) {
            topBar
            if !showsChat {
                ReviewBanner(core: stream.core, session: stream.sessionID, onBox: onBox)
            }
            ZStack {
                if showsChat {
                    if isDemo {
                        ChatDemoView(chat: $chat, contextVisibility: $showsChatContext, openReview: openReview)
                    }
                } else {
                    terminal
                }
                if !isDemo, offersChat, let core = stream.core {
                    ChatTranscriptView(
                        core: core, session: stream.path.place.target.id, machine: stream.machine,
                        n: 40, agent: chatAgent ?? agent, visible: showsChat,
                        contextVisibility: $showsChatContext, refreshRequest: chatReload,
                        onReloadAvailability: { chatNeedsReload = $0 },
                        onOpenTerminal: { setChat(false) }, openReview: openReview, changeReads: reviewsClosed
                    ) { id, next in
                        chatAgent = next
                        stream.followHandoff(to: id)
                    }
                    .opacity(showsChat ? 1 : 0)
                    .allowsHitTesting(showsChat)
                    .accessibilityHidden(!showsChat)
                }
            }
        }
        .ignoresSafeArea(showsChat ? [] : .keyboard)
        .fullScreenCover(isPresented: Binding(get: { sessionReview != nil }, set: { if !$0 { closeReview() } })) {
            if let card = sessionReview, let core = stream.core {
                ReviewEntry(review: card, host: core, onChat: { _ in closeReview() }, onBox: onBox, onClose: closeReview)
            }
        }
        .background(Theme.bg.ignoresSafeArea())
        .overlay {
            if scenePhase != .active {
                Theme.bg
                    .ignoresSafeArea()
                    .accessibilityElement()
                    .accessibilityIdentifier("privacy-cover")
                    #if DEBUG
                    .onAppear { UITestLog.shared.add("cover") }
                    #endif
            }
        }
        #if DEBUG
        .overlay(alignment: .bottomTrailing) {
            if PasteboardNote.shows { PasteboardNote() }
        }
        #endif
        .task {
            try? await Task.sleep(for: .milliseconds(400))
            saysOpening = true
        }
        .onChange(of: agent, initial: true) { _, agent in
            if chatAgent == nil { chatAgent = agent }
        }
        .onChange(of: view, initial: true) { _, view in
            if let view { lastView = view }
        }
        .onChange(of: showsChat) { _, open in
            if open { stream.suspendTerminal() }
        }
        .onChange(of: showsChatContext) { _, open in
            if open {
                UIApplication.shared.sendAction(#selector(UIResponder.resignFirstResponder), to: nil, from: nil, for: nil)
            }
        }
    }

    private var terminal: some View {
        ZStack(alignment: .top) {
            if case .refused(let line) = stream.phase {
                VStack(alignment: .leading, spacing: 12) {
                    Text(line)
                        .foregroundStyle(Theme.fg)
                    if stream.canTryAgain {
                        Button("Try again") { stream.tryAgain() }
                            .buttonStyle(.borderedProminent)
                            .foregroundStyle(Theme.bg)
                    }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                .padding(16)
            } else {
                SessionPane(stream: stream, onBack: back, onBox: onBox)
                    .opacity(stream.phase == .dimmed ? 0.5 : 1)
            }
            if stream.phase == .dimmed, let reach = stream.reach {
                VStack(alignment: .leading, spacing: 12) {
                    Text(reach)
                        .foregroundStyle(Theme.fg)
                    if stream.canTryAgain {
                        Button("Try again") { stream.tryAgain() }
                            .buttonStyle(.borderedProminent)
                            .foregroundStyle(Theme.bg)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(16)
                .background(Theme.wash)
            }
            if saysOpening, stream.phase == .opening {
                Text(stream.openingLine)
                    .foregroundStyle(Theme.muted)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(16)
            }
        }
    }

    private var topBar: some View {
        HStack(spacing: 8) {
            Button(action: back) {
                Group {
                    if showSessions != nil {
                        Image(systemName: "sidebar.left")
                    } else {
                        Text("‹").font(.title2)
                    }
                }
                .foregroundStyle(Theme.accent)
                .frame(minWidth: 44, minHeight: 44)
                .contentShape(Rectangle())
            }
            .accessibilityLabel(showSessions != nil ? "Sessions" : "Back to Needs you")
            .accessibilityIdentifier("back-needs-you")
            if let dot {
                DotView(dot: dot, size: 8)
                    .animation(.easeOut(duration: 0.25), value: dot)
                    .accessibilityLabel(dot.spoken)
                    .accessibilityIdentifier("session-dot")
            }
            VStack(alignment: .leading, spacing: 1) {
                if !stream.name.isEmpty {
                    Text(stream.name).font(.subheadline.weight(.semibold))
                        .foregroundStyle(Theme.fg)
                }
                HStack(spacing: 0) {
                    Text(stream.computer)
                    if let context {
                        Text(" · context \(context)%")
                            .monospacedDigit()
                            .accessibilityIdentifier("chat-context-level")
                    }
                }
                .font(.caption)
                .foregroundStyle(Theme.muted)
            }
            Spacer(minLength: 0)
            if offersChat {
                HStack(spacing: 0) {
                    Button(action: toggleChat) {
                        Image(systemName: "terminal")
                            .frame(width: 44, height: 44)
                            .background(showsChat ? Color.clear : Theme.wash, in: RoundedRectangle(cornerRadius: 8))
                            .contentShape(Rectangle())
                    }
                    .accessibilityLabel(showsChat ? "Open Terminal" : "Open Chat")
                    .accessibilityValue(showsChat ? "Chat" : "Terminal")
                    .accessibilityIdentifier("chat-mode")
                    if showsChat {
                        if chatNeedsReload {
                            Button { chatReload += 1 } label: {
                                Image(systemName: "arrow.clockwise").frame(width: 44, height: 44)
                            }
                            .accessibilityLabel("Reload chat")
                            .accessibilityIdentifier("chat-reload")
                        }
                        ChatContextButton(isOpen: $showsChatContext)
                    }
                }
                .buttonStyle(.plain)
                .foregroundStyle(Theme.accent)
            }
        }
        .lineLimit(1)
        .padding(.horizontal, 4)
        .background(Theme.bg)
        .overlay(alignment: .bottom) { Rectangle().fill(Theme.hair).frame(height: 1) }
    }
}

#if DEBUG
/// With `-uiTestPasteboard` the UI tests read what Copy put on the pasteboard: a point the eye
/// cannot see. It reads the pasteboard only when the app changed it, so no paste prompt shows.
private struct PasteboardNote: View {
    static let shows = ProcessInfo.processInfo.arguments.contains("-uiTestPasteboard")
    @State private var copied = ""

    var body: some View {
        Text("pasteboard")
            .font(.system(size: 1))
            .opacity(0.05)
            .allowsHitTesting(false)
            .accessibilityIdentifier("ui-test-pasteboard")
            .accessibilityValue(copied)
            .task {
                for await _ in NotificationCenter.default.notifications(named: UIPasteboard.changedNotification) {
                    copied = UIPasteboard.general.string ?? ""
                }
            }
    }
}
#endif

private struct SessionPane: UIViewRepresentable {
    let stream: SessionStream
    let onBack: () -> Void
    let onBox: () -> Void

    func makeUIView(context: Context) -> SessionPaneView {
        SessionPaneView(stream: stream, onBack: onBack, onBox: onBox)
    }

    func updateUIView(_ view: SessionPaneView, context: Context) {}
}

/// The terminal over the belt, the belt on the keyboard while it is up. A typed key, a belt key
/// and a tap on the match head reach the pane through the stream; the terminal sends no mouse.
private final class SessionPaneView: UIView {
    private let terminal: AgentTerminalView
    private let belt: BeltView
    private let stream: SessionStream
    nonisolated(unsafe) private var ctrlObserver: NSObjectProtocol?

    /// SwiftTerm disarms ctrl after the next typed key and posts this; its name is not public.
    private static let ctrlReset = Notification.Name("SwiftTerm.TerminalView.controlModifierReset")

    init(stream: SessionStream, onBack: @escaping () -> Void, onBox: @escaping () -> Void) {
        let terminal = AgentTerminalView(textSize: TextSize.load(from: .standard))
        let belt = BeltView()
        self.terminal = terminal
        self.belt = belt
        self.stream = stream
        super.init(frame: .zero)
        let bg = UIColor(Theme.bg)
        backgroundColor = bg
        terminal.backgroundColor = bg
        terminal.nativeBackgroundColor = bg
        terminal.nativeForegroundColor = UIColor(Theme.fg)
        terminal.caretColor = UIColor(Theme.accent)
        terminal.keyboardAppearance = .dark
        // SwiftTerm puts its own key bar (esc, ctrl, tab, arrows) on the keyboard; the belt is
        // this screen's one band.
        terminal.inputAccessoryView = nil
        terminal.autocorrectionType = .no
        terminal.spellCheckingType = .no
        terminal.smartQuotesType = .no
        terminal.smartDashesType = .no
        terminal.smartInsertDeleteType = .no
        terminal.autocapitalizationType = .none
        terminal.inlinePredictionType = .no
        terminal.contentInsetAdjustmentBehavior = .never
        terminal.allowMouseReporting = false
        terminal.changeScrollback(PaneSnapshot.historyLines)
        terminal.terminalDelegate = self
        terminal.onFocus = { [weak belt] focused in belt?.keyboardUp = focused }
        terminal.onTyped = { [weak belt, weak terminal] in
            belt?.stopHead()
            terminal?.jumpToBottom()
        }
        terminal.onLink = { [weak terminal] link, spot in
            if let terminal { LinkSheet.present(link, from: terminal, at: spot) }
        }

        belt.isDemo = stream.path.place.target.host.isDemo
        belt.commandsLive = true
        belt.inSession = true
        // `◂ matchblox` leaves the session; a console's own code never reaches the agent's input.
        belt.onSend = { [weak terminal] bytes in
            switch PaneKey(bytes) {
            case .back: onBack()
            case .send(let bytes): terminal?.send(bytes)
            case .drop: break
            }
        }
        belt.onHead = { [weak terminal] lines in terminal?.head(lines: lines) ?? .nothing }
        belt.onHeadPage = { [weak terminal] older in terminal?.headPage(older: older) ?? .nothing }
        belt.onCtrl = { [weak terminal, weak belt] in
            guard let terminal else { return }
            terminal.controlModifier.toggle()
            belt?.ctrlArmed = terminal.controlModifier
        }
        belt.onKeyboard = { [weak terminal] in
            guard let terminal else { return }
            _ = terminal.isFirstResponder ? terminal.resignFirstResponder() : terminal.becomeFirstResponder()
        }
        belt.onEditMine = { [weak belt] in
            guard let belt else { return }
            _ = BeltEditor.present(over: belt) { [weak belt] done in belt?.mineEdited(show: done) }
        }
        belt.onBox = onBox
        ctrlObserver = NotificationCenter.default.addObserver(forName: Self.ctrlReset, object: terminal, queue: .main) {
            [weak belt] _ in MainActor.assumeIsolated { belt?.ctrlArmed = false }
        }

        terminal.translatesAutoresizingMaskIntoConstraints = false
        belt.translatesAutoresizingMaskIntoConstraints = false
        addSubview(terminal)
        addSubview(belt)
        NSLayoutConstraint.activate([
            terminal.topAnchor.constraint(equalTo: topAnchor),
            terminal.leadingAnchor.constraint(equalTo: leadingAnchor),
            terminal.trailingAnchor.constraint(equalTo: trailingAnchor),
            terminal.bottomAnchor.constraint(equalTo: belt.topAnchor),
            belt.leadingAnchor.constraint(equalTo: leadingAnchor),
            belt.trailingAnchor.constraint(equalTo: trailingAnchor),
            belt.bottomAnchor.constraint(equalTo: keyboardLayoutGuide.topAnchor),
        ])
        stream.attach(terminal)
        #if DEBUG
        terminal.accessibilityIdentifier = "session-terminal"
        belt.accessibilityIdentifier = "session-belt"
        // A blinking caret is an endless animation: each XCUITest event waited 60 s for idle.
        if ProcessInfo.processInfo.arguments.contains("-uiTestTerminalText") {
            terminal.getTerminal().setCursorStyle(.steadyBlock)
        }
        terminal.onSelectedLink = { [weak terminal] _ in
            if terminal?.selection.active == true { UITestLog.shared.add("selected") }
        }
        #endif
    }

    required init(coder: NSCoder) { fatalError("init(coder:) is not used") }

    deinit {
        if let ctrlObserver { NotificationCenter.default.removeObserver(ctrlObserver) }
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        guard terminal.bounds.width > 0, terminal.bounds.height > 0 else { return }
        terminal.layoutIfNeeded()
        let size = terminal.getTerminal()
        stream.open(cols: size.cols, rows: size.rows)
    }

    override func didMoveToWindow() {
        super.didMoveToWindow()
        if window != nil { SwipeBack.shared.adopt(from: self) }
    }
}

extension SessionPaneView: @preconcurrency TerminalViewDelegate {
    func send(source: TerminalView, data: ArraySlice<UInt8>) {
        stream.send(Array(data))
    }

    func sizeChanged(source: TerminalView, newCols: Int, newRows: Int) {
        stream.resize(cols: newCols, rows: newRows)
    }

    func scrolled(source: TerminalView, position: Double) {
        terminal.scrollChanged()
    }

    func requestOpenLink(source: TerminalView, link: String, params: [String: String]) {
        terminal.onLink(link, CGRect(x: terminal.bounds.midX, y: terminal.bounds.midY, width: 0, height: 0))
    }

    func setTerminalTitle(source: TerminalView, title: String) {}
    func hostCurrentDirectoryUpdate(source: TerminalView, directory: String?) {}
    func rangeChanged(source: TerminalView, startY: Int, endY: Int) {}
}

/// The session screen hides the stack's bar for its own top bar, and a hidden bar turns UIKit's
/// swipe back off. This turns it on again while a screen is pushed; on the stack's root it never
/// begins. It lives as long as the app: a gesture's delegate is weak.
@MainActor
private final class SwipeBack: NSObject, UIGestureRecognizerDelegate {
    static let shared = SwipeBack()
    private weak var stack: UINavigationController?

    func adopt(from view: UIView) {
        var responder = view.next
        while let current = responder, !(current is UIViewController) { responder = current.next }
        guard let stack = (responder as? UIViewController)?.navigationController else { return }
        self.stack = stack
        stack.interactivePopGestureRecognizer?.delegate = self
    }

    func gestureRecognizerShouldBegin(_ gesture: UIGestureRecognizer) -> Bool {
        (stack?.viewControllers.count ?? 0) > 1
    }
}
