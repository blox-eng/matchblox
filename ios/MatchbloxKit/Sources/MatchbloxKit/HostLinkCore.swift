import Foundation

/// One connection to a computer that carries the phone stream: `matchblox serve --stdio` over
/// SSH in the app, a fake in tests. Each `open` is a new connection.
public protocol LinkTransport: Sendable {
    func open() async throws(ConnectFailure) -> AsyncStream<Data>
    func write(_ data: Data) async
    func close() async
    /// The line for a failure that stops the link, when the transport knows better than the
    /// failure alone (a key Face ID did not unlock); nil for the usual line.
    func stopLine(for failure: ConnectFailure) async -> String?
}

extension LinkTransport {
    public func stopLine(for failure: ConnectFailure) async -> String? { nil }
}

/// Pocket's one link to a computer: one connection carries the Needs you feed and every open
/// session, each session by its own stream. `LinkSchedule` decides when it dials, pings and
/// hangs up. A session asked before the host's hello waits for it: a host that streams panes
/// gets the open, an older one refuses it here. A desk that sends its list refuses an id it has not
/// listed to this phone, so there the open also waits for the connection's first list. After a
/// drop each session resumes where it was.
public actor HostLinkCore {
    private struct Pane {
        let id: String
        /// The machine the desk relays the session to; "" for the desk's own, nil until the
        /// desk's list names it.
        var host: String?
        var cols: Int
        var rows: Int
        /// The size the host has: the last open's or size message's.
        var sentCols = 0
        var sentRows = 0
        var screen: PaneScreen
        /// The open in flight on this connection.
        var request: String?
        let asked: ContinuousClock.Instant
        var drawn = false
        let out: AsyncStream<PaneEvent>.Continuation
    }

    private let transport: any LinkTransport
    private let label: String
    private let log: @Sendable (String) -> Void
    private let snapshotRead: @Sendable () -> Void
    private let tickEvery: Duration
    private let now: @Sendable () -> ContinuousClock.Instant
    private var schedule = LinkSchedule()
    private var phone: PhoneStream?
    /// The hello's `panes`; nil until this connection is live.
    private var streamsPanes: Bool?
    /// The hello's `list`: opens wait for this connection's first list.
    private var sendsList = false
    /// This connection's hello named its own machine so.
    private var helloHost = ""
    /// The host's matchblox speaks no phone mode this Pocket reads: no dial until the feed asks again.
    private var outdated: PhoneStream.Outdated?
    /// The fix line of a link that stopped: no dial until the feed asks again.
    private var stopped: String?
    /// Bumped by every dial and hang-up: a connection that is no longer the link's says nothing.
    private var generation = 0
    private var started = false
    private var ticker: Task<Void, Never>?
    private var feedOut: AsyncStream<PhoneStream.Event>.Continuation?
    /// This connection's hello and latest state, for a feed that subscribes while it is live.
    private var hello: PhoneStream.Event?
    private var state: PhoneStream.Event?
    /// While any session shows, a failed dial waits at most `LinkSchedule`'s 2 s.
    private var panes: [Int: Pane] = [:] {
        didSet { _ = schedule.on(.sessionShown(!panes.isEmpty), at: now()) }
    }
    private var nextPane = 0
    /// Answers that came before their open's request id was known.
    private var early: [String: PaneOpened] = [:]
    /// Opens whose session was left before their answer: the answer's stream closes at once.
    private var dropped: Set<String> = []
    private var seen: Date?
    private var downSince: ContinuousClock.Instant?
    /// Who reads the review cards: each gets them after every snapshot.
    private var reviewFeeds: [UUID: AsyncStream<ReviewSnapshot>.Continuation] = [:]

    /// `log` gets one line per open, with no pane text. `snapshotRead` runs where a snapshot is read.
    /// `now` is the link's clock, moved by the tests past its waits.
    public init(
        transport: any LinkTransport,
        label: String,
        log: @escaping @Sendable (String) -> Void = { _ in },
        snapshotRead: @escaping @Sendable () -> Void = {},
        tickEvery: Duration = .milliseconds(500),
        now: @escaping @Sendable () -> ContinuousClock.Instant = { .now }
    ) {
        self.transport = transport
        self.label = label
        self.log = log
        self.snapshotRead = snapshotRead
        self.tickEvery = tickEvery
        self.now = now
    }

    /// The Needs you feed. A new feed replaces the last one and dials again if the link stopped.
    public nonisolated func feed() -> AsyncStream<PhoneStream.Event> {
        let (events, out) = AsyncStream<PhoneStream.Event>.makeStream()
        Task { await self.subscribe(out) }
        return events
    }

    /// Sends one act; false, and nothing sent, when the link is not live.
    public func send(_ act: PhoneAct, id: String) async -> Bool {
        guard let phone else { return false }
        return await phone.send(act, id: id)
    }

    /// Sends one act and waits for its answer; nil, and nothing sent, when the link is not live,
    /// and nil too when it drops before the answer.
    public func ask(_ act: PhoneAct, id: String) async -> PhoneStream.Reply? {
        guard let phone else { return nil }
        return await phone.ask(act, id: id)
    }

    /// The review and rule cards of this connection's last snapshot.
    public func reviews() async -> ReviewSnapshot {
        await phone?.reviews ?? ReviewSnapshot()
    }

    /// The review cards now, then again after each snapshot, until the stream is dropped. It
    /// keeps only the newest: a slow reader skips to the cards of now.
    public nonisolated func reviewFeed() -> AsyncStream<ReviewSnapshot> {
        let (cards, out) = AsyncStream<ReviewSnapshot>.makeStream(bufferingPolicy: .bufferingNewest(1))
        let key = UUID()
        out.onTermination = { _ in Task { await self.dropReviewFeed(key) } }
        Task { await self.addReviewFeed(key, out) }
        return cards
    }

    private func addReviewFeed(_ key: UUID, _ out: AsyncStream<ReviewSnapshot>.Continuation) async {
        reviewFeeds[key] = out
        out.yield(await reviews())
    }

    private func dropReviewFeed(_ key: UUID) {
        reviewFeeds[key] = nil
    }

    /// Opens a listed session by its phone id. `host` is the machine the desk relays it to, ""
    /// for the desk's own, nil when the tap does not know (a link, a buzz, the kept place): the
    /// desk's list names it then. The stream ends when the session ends, is refused or is
    /// closed; ending it closes the session.
    public func openPane(id: String, host: String? = nil, cols: Int, rows: Int) async -> AsyncStream<PaneEvent> {
        let (events, out) = AsyncStream<PaneEvent>.makeStream()
        if let outdated {
            out.yield(.refused(code: Self.code(outdated)))
            out.finish()
            return events
        }
        if let stopped {
            out.yield(.stopped(line: stopped))
            out.finish()
            return events
        }
        let key = nextPane
        nextPane += 1
        panes[key] = Pane(id: id, host: host, cols: cols, rows: rows, screen: PaneScreen(name: id, host: label), asked: now(), out: out)
        out.onTermination = { _ in Task { await self.forget(key) } }
        if !started {
            start()
            await act(schedule.on(.foreground, at: now()))
        }
        switch streamsPanes {
        case true? where listed: await sendOpen(key)
        case true?, nil: break
        case false?: finish(key, .refused(code: "matchblox"))
        }
        return events
    }

    /// The most one input carries: the host refuses more (`proto.MaxInput`).
    public static let maxInput = 4096

    /// Sends keys, only to a session live on that stream. A long paste goes in order, in pieces
    /// the host takes.
    public func input(_ input: PaneInput) async {
        guard let pane = panes.values.first(where: { $0.screen.stream == input.stream }),
              let keys = pane.screen.input([UInt8](input.data)) else { return }
        var at = keys.data.startIndex
        while at < keys.data.endIndex {
            let end = keys.data.index(at, offsetBy: Self.maxInput, limitedBy: keys.data.endIndex) ?? keys.data.endIndex
            guard await phone?.input(stream: keys.stream, data: Data(keys.data[at..<end])) == true else { return }
            at = end
        }
    }

    /// The newest open of the session takes the size. Asked before it is live, only the latest
    /// is kept, and it goes once the session is live.
    public func size(id: String, cols: Int, rows: Int) async {
        guard let key = panes.filter({ $0.value.id == id }).keys.max() else { return }
        panes[key]?.cols = cols
        panes[key]?.rows = rows
        await sendSize(key)
    }

    private func sendSize(_ key: Int) async {
        guard let pane = panes[key], pane.request == nil, pane.screen.phase == .live, let stream = pane.screen.stream,
              (pane.cols, pane.rows) != (pane.sentCols, pane.sentRows) else { return }
        panes[key]?.sentCols = pane.cols
        panes[key]?.sentRows = pane.rows
        _ = await phone?.size(stream: stream, cols: pane.cols, rows: pane.rows)
    }

    public func close(stream: String) async {
        guard let key = key(of: stream), let pane = panes.removeValue(forKey: key) else { return }
        pane.out.finish()
        _ = await phone?.close(stream: stream)
    }

    /// Pocket came to the front or left it.
    public func scene(active: Bool) async {
        guard started else { return }
        await act(schedule.on(active ? .foreground : .background, at: now()))
    }

    /// The network came back: a link that waits dials now.
    public func pathSatisfied() async {
        await act(schedule.on(.pathSatisfied, at: now()))
    }

    /// Try again on a session out of reach or refused: a link that waits or stopped dials now,
    /// and the next open is sent again.
    public func tryAgain() async {
        outdated = nil
        stopped = nil
        await act(schedule.on(.tryAgain, at: now()))
    }

    /// The computer is no longer paired: the link hangs up for good.
    public func end() async {
        ticker?.cancel()
        ticker = nil
        await hangUp()
        for key in panes.keys { finish(key, .ended(why: PaneCode.gone)) }
        feedOut?.finish()
        feedOut = nil
    }

    private func subscribe(_ out: AsyncStream<PhoneStream.Event>.Continuation) async {
        feedOut?.finish()
        feedOut = out
        outdated = nil
        stopped = nil
        for event in [hello, state].compactMap({ $0 }) { out.yield(event) }
        start()
        await act(schedule.on(.tryAgain, at: now()))
    }

    private func start() {
        started = true
        guard ticker == nil else { return }
        let every = tickEvery
        ticker = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: every)
                guard let self else { return }
                await self.tick()
            }
        }
    }

    private func tick() async {
        await act(schedule.tick(at: now()))
    }

    private func act(_ actions: [LinkAction]) async {
        for action in actions {
            switch action {
            case .dial:
                dial()
            case .ping:
                _ = await phone?.ping()
            case .hangUp:
                await hangUp()
                reach(says: false, panes: .held)
            case .dead:
                await hangUp()
                down()
            case .stop(let failure):
                let line = await transport.stopLine(for: failure) ?? Opening.feedStopLine(failure, host: label)
                stopped = line
                feedOut?.yield(.error(line))
                feedOut?.yield(.reaching(since: seen ?? Date(), says: true))
                for key in panes.keys { finish(key, .stopped(line: line)) }
            }
        }
    }

    private func dial() {
        generation += 1
        let dialed = generation
        Task { await self.connect(dialed) }
    }

    private func connect(_ dialed: Int) async {
        let input: AsyncStream<Data>
        do {
            input = try await transport.open()
        } catch {
            guard dialed == generation else { return }
            let next = schedule.on(.dialFailed(error), at: now())
            if next.isEmpty { down() }
            await act(next)
            return
        }
        guard dialed == generation else { return }
        let transport = transport
        let phone = PhoneStream(input: input, write: { await transport.write($0) })
        self.phone = phone
        await act(schedule.on(.dialed, at: now()))
        for await event in phone.events() {
            guard dialed == generation else { return }
            await handle(event)
        }
        guard dialed == generation else { return }
        forgetConnection()
        guard outdated == nil else {
            await transport.close()
            return
        }
        down()
        await act(schedule.on(.ended, at: now()))
    }

    private func hangUp() async {
        generation += 1
        forgetConnection()
        await transport.close()
    }

    /// The connection may take opens: a desk that sends its list has sent the first.
    private var listed: Bool {
        !sendsList || state != nil
    }

    private func forgetConnection() {
        phone = nil
        streamsPanes = nil
        sendsList = false
        helloHost = ""
        early = [:]
        dropped = []
        hello = nil
        state = nil
    }

    private func handle(_ event: PhoneStream.Event) async {
        await act(schedule.on(event == .pong ? .pong : .heard, at: now()))
        switch event {
        case .live(let host, let streams, let list):
            seen = Date()
            downSince = nil
            streamsPanes = streams
            sendsList = list
            helloHost = host
            hello = event
            feedOut?.yield(event)
            for key in panes.keys.sorted() {
                if !streams {
                    finish(key, .refused(code: "matchblox"))
                } else if listed {
                    await sendOpen(key)
                }
            }
        case .state:
            seen = Date()
            let first = !listed
            state = event
            feedOut?.yield(event)
            if first, streamsPanes == true {
                for key in panes.keys.sorted() { await sendOpen(key) }
            }
            if !reviewFeeds.isEmpty {
                let cards = await reviews()
                for out in reviewFeeds.values { out.yield(cards) }
            }
        case .result, .error:
            seen = Date()
            feedOut?.yield(event)
        case .outdated(let side):
            outdated = side
            schedule = LinkSchedule()
            feedOut?.yield(event)
            for key in panes.keys { finish(key, .refused(code: Self.code(side))) }
        case .opened(let request, let opened):
            if dropped.remove(request) != nil {
                await closeUnused(opened)
            } else if let key = panes.first(where: { $0.value.request == request })?.key {
                await deliver(key, .opened(opened))
            } else {
                early[request] = opened
            }
        case .output(let output):
            guard let key = key(of: output.stream) else { return }
            await deliver(key, .output(output))
        case .ended(let ended):
            guard let key = key(of: ended.stream) else { return }
            finish(key, .ended(why: ended.why))
        case .pong, .reaching:
            break
        }
    }

    private func sendOpen(_ key: Int) async {
        guard let phone, var pane = panes[key], pane.request == nil else { return }
        if pane.host == nil, let machine = machine(of: pane.id) {
            pane.host = machine
            panes[key]?.host = machine
        }
        let resume = pane.screen.stream.map { PaneResume(stream: $0, seq: pane.screen.seq) }
        guard let request = await phone.open(id: pane.id, host: pane.host, cols: pane.cols, rows: pane.rows, resume: resume)
        else { return }
        // The write can outlast its connection: the next one opens the session itself.
        guard self.phone === phone else { return }
        guard panes[key] != nil else {
            if let opened = early.removeValue(forKey: request) { await closeUnused(opened) } else { dropped.insert(request) }
            return
        }
        panes[key]?.request = request
        panes[key]?.sentCols = pane.cols
        panes[key]?.sentRows = pane.rows
        if let opened = early.removeValue(forKey: request) {
            await deliver(key, .opened(opened))
        }
    }

    private func deliver(_ key: Int, _ event: PaneEvent) async {
        guard panes[key] != nil else { return }
        switch event {
        case .opened(let opened):
            panes[key]?.request = nil
            if opened.snapshot != nil { snapshotRead() }
        case .output(let output):
            if output.reset != nil { snapshotRead() }
        default:
            break
        }
        // In place: a copy would share the kept bytes, and each output would copy them whole.
        let frame = panes[key]?.screen.apply(event)
        guard var pane = panes[key] else { return }
        if let frame, !pane.drawn {
            pane.drawn = true
            let ms = Int((now() - pane.asked) / .milliseconds(1))
            log("pane open \(pane.id) first frame \(ms) ms, \(frame.count) bytes")
        }
        panes[key] = pane
        pane.out.yield(event)
        switch pane.screen.phase {
        case .ended, .refused:
            panes[key] = nil
            pane.out.finish()
        case .opening, .live, .dimmed, .held:
            if pane.screen.needsSnapshot { await reopen(key) } else { await sendSize(key) }
        }
    }

    /// The screen needs a fresh one (`PaneScreen.needsSnapshot`): a fresh open brings it.
    private func reopen(_ key: Int) async {
        guard let stream = panes[key]?.screen.stream else { return }
        panes[key]?.screen.close()
        _ = await phone?.close(stream: stream)
        await sendOpen(key)
    }

    /// The link is down: the feed says so once the tries run past `QuietRetry.window`.
    private func down() {
        let at = now()
        let since = downSince ?? at
        downSince = since
        reach(says: at - since >= QuietRetry.window, panes: .dimmed)
    }

    /// The link is not live: the feed hears it, and each session takes `event`, `.dimmed` for a
    /// link that dropped or `.held` for one Pocket hung up on purpose.
    private func reach(says: Bool, panes event: PaneEvent) {
        feedOut?.yield(.reaching(since: seen ?? Date(), says: says))
        for key in panes.keys {
            panes[key]?.request = nil
            guard var pane = panes[key] else { continue }
            _ = pane.screen.apply(event)
            panes[key] = pane
            pane.out.yield(event)
        }
    }

    private func finish(_ key: Int, _ event: PaneEvent) {
        guard let pane = panes.removeValue(forKey: key) else { return }
        pane.out.yield(event)
        pane.out.finish()
    }

    private func forget(_ key: Int) async {
        guard let pane = panes.removeValue(forKey: key) else { return }
        if let stream = pane.screen.stream {
            _ = await phone?.close(stream: stream)
        } else if let request = pane.request {
            dropped.insert(request)
        }
    }

    /// The host opened a session Pocket already left: closing it gives the window back.
    private func closeUnused(_ opened: PaneOpened) async {
        guard !opened.stream.isEmpty else { return }
        _ = await phone?.close(stream: opened.stream)
    }

    /// The machine the connection's list names for a session id: "" for the desk's own.
    private func machine(of id: String) -> String? {
        guard case .state(let list)? = state, let session = list.sessions.first(where: { $0.id == id }) else { return nil }
        return session.host == helloHost || session.host == list.host ? "" : session.host
    }

    /// Once the host accepts a handoff, find the new process in the same seat.
    public func chatSuccessor(of id: String, pane: String, on host: String?, agent: String) -> String? {
        guard case .state(let list)? = state, !pane.isEmpty else { return nil }
        return list.sessions.first { row in
            let machine = row.host == helloHost || row.host == list.host ? "" : row.host
            return machine == (host ?? "") && row.pane == pane && row.agent == agent && row.id != id
        }?.id
    }

    public func chatSession(id: String) -> PhoneSession? {
        guard case .state(let list)? = state else { return nil }
        return list.sessions.first { $0.id == id }
    }

    private func key(of stream: String) -> Int? {
        panes.first(where: { $0.value.screen.stream == stream })?.key
    }

    private static func code(_ side: PhoneStream.Outdated) -> String {
        side == .host ? "matchblox" : "pocket"
    }
}

/// A review's acts go over the link, each with a fresh id.
extension HostLinkCore: ReviewHost {
    public nonisolated var name: String { label }

    public func ask(_ act: PhoneAct) async -> ReviewReply {
        guard let reply = await ask(act, id: UUID().uuidString) else { return .unreached }
        if let err = reply.err { return .refused(err) }
        return .answered(reply.body)
    }
}
