import MatchbloxKit
import Observation
import SwiftTerm

/// One open session: its pane streamed from its machine, its keys sent back. The Mac shows one
/// at a time; selecting another row closes this one.
@MainActor
@Observable
final class MacPane {
    let target: SessionTarget
    private(set) var phase: PaneScreen.Phase

    @ObservationIgnored private var screen: PaneScreen
    @ObservationIgnored private let core: HostLinkCore?
    @ObservationIgnored private let machine: String?
    @ObservationIgnored private var reading: Task<Void, Never>?
    @ObservationIgnored private var sizing: Task<Void, Never>?
    @ObservationIgnored private let keys: AsyncStream<PaneInput>.Continuation
    @ObservationIgnored private var closed = false
    /// SwiftTerm answers some sequences while it is fed; those answers are not the person's keys.
    @ObservationIgnored private var feeding = false
    @ObservationIgnored weak var terminal: TerminalView?
    /// Spoken words for a pane still opening: they go once it is live.
    @ObservationIgnored private var pendingWords: [UInt8]?

    init(target: SessionTarget, link: (core: HostLinkCore, computer: String)?, machine: String?) {
        self.target = target
        core = link?.core
        self.machine = machine
        let via = link?.computer ?? target.host.label
        let computer = machine.flatMap { $0.isEmpty ? nil : $0 } ?? via
        var screen = PaneScreen(name: target.name, host: computer, via: via)
        if link == nil { _ = screen.apply(.stopped(line: PaneScreen.notPairedLine(host: via))) }
        self.screen = screen
        phase = screen.phase
        let (typed, keys) = AsyncStream<PaneInput>.makeStream()
        self.keys = keys
        if let core {
            Task { for await input in typed { await core.input(input) } }
        }
    }

    var openingLine: String { screen.openingLine }

    /// The terminal has its size: the pane opens at it, once.
    func open(cols: Int, rows: Int) {
        guard reading == nil, !closed, let core else { return }
        let id = target.id
        let machine = machine
        reading = Task { [weak self] in
            for await event in await core.openPane(id: id, host: machine, cols: cols, rows: rows) {
                self?.apply(event)
            }
        }
    }

    func resize(cols: Int, rows: Int) {
        sizing?.cancel()
        guard !closed, let core else { return }
        let id = target.id
        sizing = Task {
            try? await Task.sleep(for: .milliseconds(150))
            guard !Task.isCancelled else { return }
            await core.size(id: id, cols: cols, rows: rows)
        }
    }

    /// The person's keys, or spoken words.
    func send(_ bytes: [UInt8]) {
        guard !feeding, !closed, let input = screen.input(bytes) else { return }
        keys.yield(input)
    }

    /// Spoken words for the prompt: now when live, else once the pane is live.
    func say(_ bytes: [UInt8]) {
        guard !closed else { return }
        if phase == .live { send(bytes) } else { pendingWords = bytes }
    }

    /// The program in the pane takes pastes: words then go in as one, as ⌘V puts them.
    var takesPastes: Bool { terminal?.getTerminal().bracketedPasteMode ?? false }

    func close() {
        closed = true
        reading?.cancel()
        reading = nil
        sizing?.cancel()
        keys.finish()
        screen.close()
    }

    private func apply(_ event: PaneEvent) {
        if let bytes = screen.apply(event), let terminal {
            feeding = true
            terminal.feed(byteArray: bytes[...])
            feeding = false
        }
        if screen.phase != phase { phase = screen.phase }
        if phase == .live, let words = pendingWords {
            pendingWords = nil
            send(words)
        }
    }
}
