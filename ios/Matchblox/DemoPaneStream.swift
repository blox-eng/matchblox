import Foundation
import MatchbloxKit

/// One demo computer's link, in process: `DemoPanes` over the bundled
/// `testdata/phone/demo-panes.json`, so the session screen needs no host.
actor DemoPaneStream: LinkTransport {
    private var panes: DemoPanes
    private var out: AsyncStream<Data>.Continuation?
    /// Bumped by every open and close: a late line of an older connection is dropped.
    private var connection = 0
    private var ticks = 0
    private var ticker: Task<Void, Never>?

    init(panes: DemoPanes) {
        self.panes = panes
    }

    /// The link of one demo computer, by its label (`desk`, `build-box`).
    static func load(host: String) -> DemoPaneStream? {
        guard let url = Bundle.main.url(forResource: "demo-panes", withExtension: "json"),
              let data = try? Data(contentsOf: url),
              let panes = try? DemoPanes(fixture: data, host: host)
        else { return nil }
        #if DEBUG
        // The UI test's session that ended before the tap: migrate on desk is gone.
        if ProcessInfo.processInfo.arguments.contains("-demoGone"), host == "desk" {
            var gone = panes
            gone.panes["cb3d218f65b7"] = nil
            return DemoPaneStream(panes: gone)
        }
        #endif
        return DemoPaneStream(panes: panes)
    }

    func open() async throws(ConnectFailure) -> AsyncStream<Data> {
        hangUp()
        #if DEBUG
        if let downUntil, ContinuousClock.now < downUntil { throw .unreachable }
        let says = !arguments.contains("-demoNoPanes")
        #else
        let says = true
        #endif
        let (lines, out) = AsyncStream<Data>.makeStream()
        self.out = out
        out.yield(panes.hello(panes: says))
        ticker = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(10))
                await self?.tick()
            }
        }
        return lines
    }

    func write(_ data: Data) async {
        for line in data.split(separator: 0x0A) {
            #if DEBUG
            let before = panes.streams
            let answers = panes.answer(Data(line))
            let opened = panes.streams.subtracting(before)
            for stream in opened { afterOpen(stream) }
            // The UI test's slow open: its opening line shows from 0.4 s on, and the test's wait
            // looks about once a second, so the pane answers well after that.
            if !opened.isEmpty, arguments.contains("-demoSlowOpen") {
                later(.seconds(4), .send(answers))
                continue
            }
            #else
            let answers = panes.answer(Data(line))
            #endif
            send(answers)
        }
    }

    func close() async {
        hangUp()
    }

    private func hangUp() {
        connection += 1
        ticker?.cancel()
        ticker = nil
        out?.finish()
        out = nil
    }

    private func send(_ lines: [Data]) {
        for line in lines { out?.yield(line) }
    }

    /// The pane that ticks prints `tick <n>` every 10 s while its link is up.
    private func tick() {
        ticks += 1
        send(panes.tick(ticks))
    }

    #if DEBUG
    private let arguments = ProcessInfo.processInfo.arguments
    private var dropped = false
    private var machineDropped = false
    private var downUntil: ContinuousClock.Instant?

    private enum Step: Sendable {
        case send([Data])
        /// The link ends, and no open succeeds for 2 s.
        case drop
        case end(stream: String)
        /// The desk loses the stream's machine for a while; the stream stays.
        case dropMachine(String)
    }

    /// The UI tests' link drop (once, 3 s after an open), desk's lost machine (once, 3 s after
    /// an open on it) and pane end (3 s after each open).
    private func afterOpen(_ stream: String) {
        if arguments.contains("-demoLinkDrop"), !dropped {
            dropped = true
            later(.seconds(3), .drop)
        }
        if arguments.contains("-demoDropPane"), !machineDropped, let machine = panes.machine(of: stream), !machine.isEmpty {
            machineDropped = true
            later(.seconds(3), .dropMachine(machine))
        }
        if arguments.contains("-demoEnd") {
            later(.seconds(3), .end(stream: stream))
        }
    }

    /// Takes `step` after `delay`, unless this connection has closed by then.
    private func later(_ delay: Duration, _ step: Step) {
        let at = connection
        Task {
            try? await Task.sleep(for: delay)
            await self.take(step, on: at)
        }
    }

    private func take(_ step: Step, on at: Int) {
        guard at == connection else { return }
        switch step {
        case .send(let lines):
            send(lines)
        case .drop:
            downUntil = ContinuousClock.now + .seconds(2)
            hangUp()
        case .end(let stream):
            if let ended = panes.end(stream) { send([ended]) }
        case .dropMachine(let machine):
            Task { await DemoDesk.shared.send(.lose(machine: machine)) }
        }
    }
    #endif
}
