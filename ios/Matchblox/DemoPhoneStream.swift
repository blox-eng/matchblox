import Foundation
import MatchbloxKit
import Observation

/// One computer of the demo: its state from the bundled `testdata/phone/demo.json`, the desk's
/// list of desk and build-box, with the times moved so the newest change is now. An answer marks
/// the session working and moves it to WORKING, as the desk does.
actor DemoPhoneStream: PhoneFeed {
    nonisolated let label: String
    /// The host key its own entry names, as a paired computer's pinned key.
    nonisolated let fingerprint: String
    private var state: PhoneState
    /// Each held row as it was before its hold, by phone id, and where it stood: letting go
    /// puts it back.
    private var unheld: [String: (session: PhoneSession, at: Int)] = [:]
    private var out: AsyncStream<PhoneStream.Event>.Continuation?
    /// Every phone id this desk has listed: an act on one that is gone from its pane names an
    /// agent that ended, as the desk says.
    private var listed: Set<String>

    init(state: PhoneState) {
        label = state.host
        fingerprint = state.hosts.first { $0.name == state.host }?.hostKeys.first ?? Host.demoFingerprint
        self.state = state
        listed = Set(state.sessions.map(\.id))
    }

    /// One feed for each computer of the vector.
    static func load(now: Date) -> [DemoPhoneStream] {
        guard let url = Bundle.main.url(forResource: "demo", withExtension: "json"),
              let data = try? Data(contentsOf: url),
              let states = try? PhoneState.decodeList(data)
        else { return [] }
        let feeds = states.map { DemoPhoneStream(state: $0.moved(to: now)) }
        #if DEBUG
        // The UI test's build-box, paired directly before desk, which also reaches it.
        if ProcessInfo.processInfo.arguments.contains("-demoDirectBuildBox"), let desk = states.first.map({ $0.moved(to: now) }),
           let box = desk.hosts.first(where: { $0.name == "build-box" }) {
            let direct = PhoneState(
                host: box.name, at: desk.at, sessions: desk.sessions.filter { $0.host == box.name }, meters: box.meters, hosts: [box]
            )
            return [DemoPhoneStream(state: direct)] + feeds
        }
        #endif
        return feeds
    }

    #if DEBUG
    /// The UI test's reviews on desk. `-demoReview`: docs (in NEEDS YOU) and pocket (it works)
    /// wait for the owner.
    nonisolated static func reviews(on label: String) -> ReviewSnapshot {
        let arguments = ProcessInfo.processInfo.arguments
        guard label == "desk" else { return ReviewSnapshot() }
        if arguments.contains("-demoReady") {
            // `-demoReady`: docs and api-fix each pushed a branch ready for review; api-fix's
            // rewrites history.
            return ReviewSnapshot(host: "desk", reviews: [
                ReviewCard(id: "a2fc3e2f1409", pane: "%2", name: "docs", branch: "docs-quick-start", head: "3f9a2c1d", base: "1a2b3c4d",
                           state: "ready", commits: 3, files: 2, added: 14, removed: 3),
                ReviewCard(id: "a3c65041dd67", pane: "%1", name: "api-fix", branch: "api-fix-retry", head: "77aa88bb", base: "1a2b3c4d",
                           state: "ready", commits: 1, files: 1, added: 6, removed: 2, drops: 2),
            ])
        }
        guard arguments.contains("-demoReview") else { return ReviewSnapshot() }
        return ReviewSnapshot(host: "desk", reviews: [
            ReviewCard(id: "a2fc3e2f1409", pane: "%2", name: "docs", branch: "docs-quick-start", files: 2, added: 14, removed: 3),
            ReviewCard(id: "4e0b36a4abf1", pane: "%4", name: "pocket", branch: "pocket-belt", files: 1, added: 6, removed: 1),
        ])
    }
    #endif

    nonisolated func events() -> AsyncStream<PhoneStream.Event> {
        let (events, out) = AsyncStream<PhoneStream.Event>.makeStream()
        Task { await self.begin(out) }
        return events
    }

    func send(_ act: PhoneAct, id: String) async -> Bool {
        guard let out else { return false }
        await MainActor.run { DemoActs.shared.sent.append(act) }
        #if DEBUG
        // `-demoSlowPick`: the desk answers a pick only once its keys are typed, as a real pane takes.
        if act.recID.hasPrefix("pick:"), ProcessInfo.processInfo.arguments.contains("-demoSlowPick") {
            try? await Task.sleep(for: .seconds(3))
        }
        #endif
        let outcome = apply(act)
        out.yield(.state(state))
        out.yield(.result(actID: id, outcome))
        return true
    }

    private func begin(_ out: AsyncStream<PhoneStream.Event>.Continuation) {
        self.out = out
        #if DEBUG
        // The UI test's computer that was never reached: desk sends no state at all.
        if state.host == "desk", ProcessInfo.processInfo.arguments.contains("-demoSilent") {
            out.yield(.reaching(since: Date(), says: true))
            out.finish()
            self.out = nil
            return
        }
        // The UI test's computer whose matchblox is too old to open sessions in Pocket.
        if state.host == "desk", ProcessInfo.processInfo.arguments.contains("-demoOldHost") {
            out.yield(.outdated(.host))
            out.finish()
            self.out = nil
            return
        }
        #endif
        #if DEBUG
        // The UI test's desk with three sessions that wait to merge, right under NEEDS YOU.
        if ProcessInfo.processInfo.arguments.contains("-demoShip") {
            let waits = [("kindle-web", 214, "merge?", 1), ("ember-billing", 219, "behind", 1), ("flint-auth", 205, "ci 14/30", 5)]
            let rows = waits.enumerated().map { i, w in
                var s = PhoneSession(id: "5419000000\(i)0", pane: "%2\(i)", name: w.0, agent: "claude", host: state.host, repo: "web",
                                     word: "idle", statusAt: Date(), turnEnd: Date(), group: DeskList.ship, dot: "d")
                s.ship = PhoneShip(n: i + 1, number: w.1, word: w.2, open: w.3, can: i == 0, first: i == 0)
                return s
            }
            if state.host == "desk" {
                state.sessions.insert(contentsOf: rows, at: state.sessions.firstIndex { $0.group != DeskList.needsYou } ?? 0)
            }
        }
        // The UI test's desk that cannot reach build-box: its rows go, and its chip says why.
        if ProcessInfo.processInfo.arguments.contains("-demoBuildBoxDown"),
           let i = state.hosts.firstIndex(where: { $0.name == "build-box" }) {
            state.hosts[i].reachable = false
            state.hosts[i].why = "host key changed: check it on desk"
            state.sessions.removeAll { $0.host == "build-box" }
        }
        // The UI test's desk on an older matchblox: no list, only its own sessions, ungrouped.
        if ProcessInfo.processInfo.arguments.contains("-demoOldDesk") {
            let own = state.host
            state.hosts = []
            state.sessions = state.sessions.filter { $0.host == own }.map { session in
                var session = session
                session.group = ""
                session.asks = false
                return session
            }
            out.yield(.live(host: state.host, panes: true, list: false))
            out.yield(.state(state))
            return
        }
        // The UI test's slow desk: the list comes 8 s after the hello, longer than a cold launch on
        // CI, so home still shows its loading dots when the test looks.
        if ProcessInfo.processInfo.arguments.contains("-demoListLate") {
            out.yield(.live(host: state.host, panes: true, list: true))
            let late = state
            Task {
                try? await Task.sleep(for: .seconds(8))
                out.yield(.state(late))
            }
            return
        }
        #endif
        out.yield(.live(host: state.host, panes: true, list: true))
        out.yield(.state(state))
        #if DEBUG
        Task { await DemoDesk.shared.listen { [weak self] event in await self?.take(event) } }
        // The UI test's dropped stream: desk was last seen 4 minutes ago, past the quiet tries.
        if state.host == "desk", ProcessInfo.processInfo.arguments.contains("-demoAsleep") {
            out.yield(.reaching(since: Date().addingTimeInterval(-4 * 60), says: true))
            out.finish()
            self.out = nil
            return
        }
        // The UI test's busy desk: a fresh state every 0.7 s, as a real desk sends while an agent
        // works, so a swipe runs while home takes new states.
        if state.host == "desk", ProcessInfo.processInfo.arguments.contains("-demoTicks") {
            Task {
                while !Task.isCancelled {
                    try? await Task.sleep(for: .milliseconds(700))
                    await self.tick()
                }
            }
        }
        // The UI test's new ask: a row that asks on desk, 5 s after the start, so the test is on
        // the screen before the 1.5 s banner comes and goes.
        if state.host == "desk", ProcessInfo.processInfo.arguments.contains("-demoNewAsk") {
            Task {
                try? await Task.sleep(for: .seconds(5))
                await self.ask(Self.newAsk(now: Date()))
            }
        }
        #endif
    }

    #if DEBUG
    /// One state of the busy desk: a working row says something new.
    private func tick() {
        guard let out else { return }
        state.at = Date()
        if let i = state.sessions.firstIndex(where: \.busy) {
            state.sessions[i].said = ["Working, step \(Int(Date().timeIntervalSince1970 * 10) % 1000)"]
        }
        out.yield(.state(state))
    }

    private func take(_ event: DemoDesk.Event) async {
        switch event {
        case .lose(let machine): await lose(machine)
        case .swapAgent(let pane, let host): swapAgent(pane: pane, host: host)
        }
    }

    /// The UI test's new agent in a pane: a new id, as a new process gets; the row stays.
    private func swapAgent(pane: String, host: String) {
        guard let i = state.sessions.firstIndex(where: { $0.pane == pane && $0.host == host }) else { return }
        state.sessions[i].id = String(state.sessions[i].id.reversed())
        state.sessions[i].said = ["A new agent started in this pane."]
        listed.insert(state.sessions[i].id)
        state.at = Date()
        out?.yield(.state(state))
    }

    /// The UI test's lost machine: for 5 s desk lists it as not reachable, without its rows, as
    /// the desk does while it reconnects; then as before.
    private func lose(_ machine: String) async {
        guard let i = state.hosts.firstIndex(where: { $0.name == machine }), state.hosts[i].reachable else { return }
        let before = state
        state.hosts[i].reachable = false
        state.hosts[i].why = "not reachable — desk tries again"
        state.sessions.removeAll { $0.host == machine }
        out?.yield(.state(state))
        try? await Task.sleep(for: .seconds(5))
        state.hosts = before.hosts
        state.sessions = before.sessions
        out?.yield(.state(state))
    }
    #endif

    private func ask(_ session: PhoneSession) {
        state.sessions.insert(session, at: 0)
        state.at = session.statusAt
        out?.yield(.state(state))
    }

    private static func newAsk(now: Date) -> PhoneSession {
        PhoneSession(
            id: "7a7e57000001", number: 11, pane: "%11", name: "api-tests", agent: "claude", host: "desk", repo: "billing",
            word: "idle",
            ask: PhoneAsk(id: "toolu_7", questions: [
                PhoneQuestion(question: "Run the API tests against staging?", options: [
                    PhoneOption(label: "Yes, staging"),
                    PhoneOption(label: "No, local only"),
                ]),
            ]),
            said: ["The API tests are ready.", "Run the API tests against staging?"],
            statusAt: now, turnEnd: now, group: "NEEDS YOU", asks: true
        )
    }

    /// A hold, a snooze or a kill acts as the desk's phone allow list does; any other act is a
    /// pick.
    private func apply(_ act: PhoneAct) -> PhoneStream.ActOutcome {
        let host = act.host.isEmpty ? state.host : act.host
        for prefix in ["park:", "snooze:", "kill:"] where act.recID.hasPrefix(prefix) {
            let pane = String(act.recID.dropFirst(prefix.count))
            guard !act.id.isEmpty,
                  let i = state.sessions.firstIndex(where: { $0.pane == pane && $0.host == host && $0.id == act.id })
            else { return .failed(listed.contains(act.id) ? "That session ended" : "That session is not on this list") }
            state.at = Date()
            switch prefix {
            case "park:" where act.text == "on":
                hold(i, until: nil)
            case "park:" where act.text == "off":
                letGo(i)
            case "snooze:":
                switch act.text {
                case "15m": hold(i, until: Date().addingTimeInterval(15 * 60))
                case "1h": hold(i, until: Date().addingTimeInterval(60 * 60))
                case "asks": hold(i, until: nil)
                default: return .failed("Snooze takes 15m, 1h or asks")
                }
            case "kill:" where act.confirm == "y" && act.text == "anyway":
                unheld.removeValue(forKey: act.id)
                state.sessions.remove(at: i)
            case "kill:":
                return .failed("needs confirm")
            default:
                return .failed("a phone holds with on and lets go with off")
            }
            return .sent
        }
        return pick(act, host: host)
    }

    /// The row moves to the top of HELD, as the desk shows a hold.
    private func hold(_ i: Int, until: Date?) {
        var s = state.sessions[i]
        if s.group != "HELD" { unheld[s.id] = (s, i) }
        s.group = "HELD"
        s.word = "held"
        s.heldUntil = until
        state.sessions.remove(at: i)
        state.sessions.insert(s, at: state.sessions.firstIndex { $0.group == "HELD" } ?? state.sessions.endIndex)
    }

    /// The row goes back where it stood before its hold; one held from the start goes to QUIET.
    private func letGo(_ i: Int) {
        var s = state.sessions.remove(at: i)
        if let was = unheld.removeValue(forKey: s.id) {
            state.sessions.insert(was.session, at: min(was.at, state.sessions.endIndex))
            return
        }
        s.group = "QUIET"
        s.word = "idle"
        s.heldUntil = nil
        state.sessions.insert(s, at: state.sessions.firstIndex { $0.group == "HELD" } ?? state.sessions.endIndex)
    }

    /// A pick for the question the session still asks, on the machine the act names: the
    /// session takes it, works, and moves to the top of WORKING.
    private func pick(_ act: PhoneAct, host: String) -> PhoneStream.ActOutcome {
        let pane = String(act.recID.dropFirst("pick:".count))
        guard act.recID.hasPrefix("pick:"),
              let answer = try? JSONDecoder().decode(PhoneAnswer.self, from: Data(act.text.utf8)),
              let i = state.sessions.firstIndex(where: { $0.pane == pane && $0.host == host })
        else { return .failed("\(state.host) refused the answer: no such session") }
        guard let ask = state.sessions[i].ask, ask.id == answer.id else {
            return .gone("the session in \(pane) asks another question")
        }
        let pick = answer.choices.first?.picks.first ?? 0
        let label = ask.questions.first?.options.indices.contains(pick - 1) == true
            ? ask.questions[0].options[pick - 1].label : "\(pick)"
        var s = state.sessions[i]
        s.ask = nil
        s.busy = true
        s.word = "busy"
        s.said = ["Took the answer: \(label)."]
        s.statusAt = Date()
        s.turnEnd = nil
        s.asks = false
        s.group = "WORKING"
        state.sessions.remove(at: i)
        state.sessions.insert(s, at: state.sessions.firstIndex { $0.group == "WORKING" } ?? state.sessions.endIndex)
        state.at = Date()
        return .sent
    }
}

#if DEBUG
/// What the UI tests make happen on the demo desk from elsewhere in the app: a demo pane that
/// streams a session of a machine loses that machine for a while, and a kill dialog sees another
/// agent start in its pane.
actor DemoDesk {
    enum Event: Sendable {
        case lose(machine: String)
        case swapAgent(pane: String, host: String)
    }

    static let shared = DemoDesk()
    private var listeners: [@Sendable (Event) async -> Void] = []

    func listen(_ listener: @escaping @Sendable (Event) async -> Void) {
        listeners.append(listener)
    }

    func send(_ event: Event) async {
        for listener in listeners { await listener(event) }
    }

    /// With `-demoSwapAgent`, a second after the kill dialog opens on `session`, another agent
    /// starts in its pane.
    static func swapAgentUnder(_ session: PhoneSession?) async {
        guard let session, ProcessInfo.processInfo.arguments.contains("-demoSwapAgent") else { return }
        try? await Task.sleep(for: .seconds(1))
        guard !Task.isCancelled else { return }
        await shared.send(.swapAgent(pane: session.pane, host: session.host))
    }
}
#endif

/// The acts the demo's feeds received.
@MainActor
@Observable
final class DemoActs {
    static let shared = DemoActs()
    var sent: [PhoneAct] = []
}

#if DEBUG
/// The UI tests' `ui-test-log`, with `-uiTestCoverLog`, `-uiTestScanContainer` or
/// `-uiTestFrameLog`: `cover` each time the session's privacy cover shows, `sent` for each key a
/// session sends, `selected` when its text is selected, `keyboard-touched` for each touch on the
/// belt's keyboard key and `keyboard-up` or `keyboard-down` for what it did to a session, `clean`
/// or `found` for each scan of the data container, and with `-uiTestFrameLog` `frame` or `empty`
/// (the terminal's text is blank) after each feed of a session's terminal.
@MainActor
@Observable
final class UITestLog {
    static let shared = UITestLog()
    static let logsFrames = ProcessInfo.processInfo.arguments.contains("-uiTestFrameLog")
    static let shows = logsFrames || ["-uiTestCoverLog", "-uiTestScanContainer"].contains { ProcessInfo.processInfo.arguments.contains($0) }
    private(set) var words: [String] = []

    func add(_ word: String) {
        guard Self.shows else { return }
        words.append(word)
    }

    /// With `-uiTestScanContainer`: does any file of the app's data container (Documents,
    /// Library, tmp; not the bundle) hold the demo pane's marker?
    func scanContainer() {
        guard ProcessInfo.processInfo.arguments.contains("-uiTestScanContainer") else { return }
        let marker = Data("PANE-MARKER-7f3a".utf8)
        let files = FileManager.default.enumerator(at: URL(fileURLWithPath: NSHomeDirectory()), includingPropertiesForKeys: nil)
        var found = false
        while !found, let file = files?.nextObject() as? URL {
            found = (try? Data(contentsOf: file, options: .mappedIfSafe))?.range(of: marker) != nil
        }
        add(found ? "found" : "clean")
    }
}
#endif

private extension PhoneState {
    /// The same state with every time moved by one shift, so its `at` is `now`.
    func moved(to now: Date) -> PhoneState {
        guard let at else { return self }
        let shift = now.timeIntervalSince(at)
        var moved = self
        moved.at = now
        moved.sessions = sessions.map { s in
            var s = s
            s.statusAt = s.statusAt?.addingTimeInterval(shift)
            s.turnEnd = s.turnEnd?.addingTimeInterval(shift)
            s.heldUntil = s.heldUntil?.addingTimeInterval(shift)
            return s
        }
        let move = { (meters: [PhoneMeter]) in
            meters.map { m in
                var m = m
                m.resets = m.resets?.addingTimeInterval(shift)
                return m
            }
        }
        moved.meters = move(meters)
        moved.hosts = hosts.map { h in
            var h = h
            h.meters = move(h.meters)
            return h
        }
        return moved
    }
}
