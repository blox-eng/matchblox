import Foundation
import MatchbloxKit
import Observation

/// One computer of the demo: its state from the bundled `testdata/phone/demo.json`, with the
/// times moved so the newest change is now. An answer marks the session working, as an agent
/// that takes it does.
actor DemoPhoneStream: PhoneFeed {
    nonisolated let label: String
    private var state: PhoneState
    private var out: AsyncStream<PhoneStream.Event>.Continuation?

    init(state: PhoneState) {
        label = state.host
        self.state = state
    }

    /// One feed for each computer of the vector.
    static func load(now: Date) -> [DemoPhoneStream] {
        guard let url = Bundle.main.url(forResource: "demo", withExtension: "json"),
              let data = try? Data(contentsOf: url),
              let states = try? PhoneState.decodeList(data)
        else { return [] }
        return states.map { DemoPhoneStream(state: $0.moved(to: now)) }
    }

    nonisolated func events() -> AsyncStream<PhoneStream.Event> {
        let (events, out) = AsyncStream<PhoneStream.Event>.makeStream()
        Task { await self.begin(out) }
        return events
    }

    func send(_ act: PhoneAct, id: String) async -> Bool {
        guard let out else { return false }
        await MainActor.run { DemoActs.shared.sent.append(act) }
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
        out.yield(.live(host: state.host, panes: true, list: true))
        out.yield(.state(state))
        #if DEBUG
        // The UI test's dropped stream: desk was last seen 4 minutes ago, past the quiet tries.
        if state.host == "desk", ProcessInfo.processInfo.arguments.contains("-demoAsleep") {
            out.yield(.reaching(since: Date().addingTimeInterval(-4 * 60), says: true))
            out.finish()
            self.out = nil
            return
        }
        // The UI test's new ask: a second card for the rate-limits chain, 5 s after the start, so
        // the test is on the screen before the 1.5 s banner comes and goes.
        if state.host == "desk", ProcessInfo.processInfo.arguments.contains("-demoNewAsk") {
            Task {
                try? await Task.sleep(for: .seconds(5))
                await self.ask(Self.newAsk(now: Date()))
            }
        }
        #endif
    }

    private func ask(_ session: PhoneSession) {
        state.sessions.append(session)
        state.at = session.statusAt
        out?.yield(.state(state))
    }

    private static func newAsk(now: Date) -> PhoneSession {
        PhoneSession(
            number: 7, pane: "%7", name: "api-tests", agent: "claude", host: "desk", repo: "billing",
            chain: "rate-limits", word: "idle",
            ask: PhoneAsk(id: "toolu_7", questions: [
                PhoneQuestion(question: "Run the API tests against staging?", options: [
                    PhoneOption(label: "Yes, staging"),
                    PhoneOption(label: "No, local only"),
                ]),
            ]),
            said: ["The API tests are ready.", "Run the API tests against staging?"],
            statusAt: now, turnEnd: now
        )
    }

    /// A pick for the question the session still asks: the session takes it and works.
    private func apply(_ act: PhoneAct) -> PhoneStream.ActOutcome {
        let pane = String(act.recID.dropFirst("pick:".count))
        guard act.recID.hasPrefix("pick:"),
              let answer = try? JSONDecoder().decode(PhoneAnswer.self, from: Data(act.text.utf8)),
              let i = state.sessions.firstIndex(where: { $0.pane == pane })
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
        state.sessions[i] = s
        state.at = Date()
        return .sent
    }
}

/// The acts the demo's feeds received: clears and snoozes add none.
@MainActor
@Observable
final class DemoActs {
    static let shared = DemoActs()
    var sent: [PhoneAct] = []
}

#if DEBUG
/// The UI tests' `ui-test-log`, with `-uiTestCoverLog`, `-uiTestScanContainer` or
/// `-uiTestFrameLog`: `cover` each time the session's privacy cover shows, `sent` for each key a
/// session sends, `selected` when its text is selected, `clean` or `found` for each scan of the
/// data container, and with `-uiTestFrameLog` `frame` or `empty` (the terminal's text is blank)
/// after each feed of a session's terminal.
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
