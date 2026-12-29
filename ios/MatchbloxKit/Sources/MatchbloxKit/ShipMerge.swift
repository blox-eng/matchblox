import Foundation

/// The merge of a session's next pull request, from its sidebar: what the sheet shows, and the
/// owner's check before the act leaves the phone. The act names the pull request, the branch it
/// goes into and the commit on the sheet: the desk merges nothing at another one.
public struct ShipMerge: Equatable, Sendable {
    public enum Phase: Equatable, Sendable {
        /// The sheet asks.
        case asks
        /// The check runs, then the merge: a second tap sends nothing.
        case merging
        case merged
        /// Nothing merged, and the line says why. The builder can try again.
        case refused(String)
        /// The answer did not come, or GitHub queued it: it may merge, or have merged.
        case unknown(String)
    }

    public let session: String
    public let id: String
    public let pane: String
    public let number: Int
    public let repo: String
    public let title: String
    public let base: String
    public let head: String
    public let checks: String
    public private(set) var phase = Phase.asks

    /// Nil when the session has nothing that merges now.
    public init?(session: String, id: String, pane: String, ship: ChatShip) {
        guard ship.can, ship.first, ship.number > 0, !ship.head.isEmpty else { return nil }
        self.session = session
        self.id = id
        self.pane = pane
        number = ship.number
        repo = ship.repo
        title = ship.title
        base = ship.base
        head = ship.head
        checks = ship.checks
    }

    /// The owner's check, as the device names it.
    static var checkName: String {
        #if os(macOS)
        "Touch ID"
        #else
        "Face ID"
        #endif
    }

    /// How a line starts that knows no end of the merge: from here, or from the desk when GitHub
    /// did not answer it (`lostAnswer`).
    static let noAnswer = "No answer from "
    /// How the desk's line starts when GitHub took the merge into a queue of its own.
    static let queued = "In GitHub's queue"

    public var label: String { "Merge #\(number)" }

    /// What the sheet lists under the title: where it goes, at which commit, and what tested it.
    public var lines: [String] {
        ["\(repo) · into \(base)", "commit \(head.prefix(7))", checks].filter { !$0.isEmpty }
    }

    /// The line under the button: what happens now, or what came of it.
    public var says: String {
        switch phase {
        case .asks: Self.checkName + " comes next."
        case .merging: "Merging #\(number)…"
        case .merged: "Merged #\(number)"
        case let .refused(why), let .unknown(why): why
        }
    }

    /// The sign before `says` once the merge ended: `✓` merged, `✗` refused, `!` not known.
    public var sign: String? {
        switch phase {
        case .asks, .merging: nil
        case .merged: "✓"
        case .refused: "✗"
        case .unknown: "!"
        }
    }

    /// The button merges now. Once the answer is not known, the builder looks at the pull
    /// request first: the sheet offers no second merge.
    public var canMerge: Bool {
        switch phase {
        case .asks, .refused: true
        case .merging, .merged, .unknown: false
        }
    }

    /// Takes the tap: false when a merge already runs, or ended.
    public mutating func begin() -> Bool {
        guard canMerge else { return false }
        phase = .merging
        return true
    }

    public mutating func end(_ phase: Phase) { self.phase = phase }

    /// Checks the owner, then sends the merge. Nothing is sent before the check answers.
    public func run(via host: some ReviewHost, check: some OwnerCheck) async -> Phase {
        guard await check.check("Merge #\(number) of \(repo) into \(base).") else {
            return .refused(Self.checkName + " did not pass · nothing merged")
        }
        switch await host.ask(.merge(pane: pane, id: id, number: number, repo: repo, base: base, head: head)) {
        case .answered: return .merged
        case let .refused(why): return why.hasPrefix(Self.noAnswer) || why.hasPrefix(Self.queued) ? .unknown(why) : .refused(why)
        case .unreached: return .unknown(Self.noAnswer + "\(host.name). Check #\(number) before you try again.")
        }
    }
}
