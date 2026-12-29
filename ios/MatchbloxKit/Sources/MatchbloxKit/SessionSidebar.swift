import Foundation

extension ReviewCard {
    /// The review of a session with no card, from its sidebar: the read names no head, so the
    /// host reads the session's change at its HEAD, and Finish approves no branch.
    public static func session(id: String, pane: String, name: String, branch: String) -> ReviewCard {
        var card = ReviewCard(id: id, pane: pane, name: name, branch: branch, state: "")
        card.session = id
        return card
    }

    /// The review of the session's `change`: its card in `cards` when the list has one at that
    /// branch and head, so Finish knows a push that waits from a branch to approve; else `session`.
    public static func session(id: String, pane: String, name: String, change: ChatChange, cards: [ReviewCard]) -> ReviewCard {
        guard var card = cards.first(where: { $0.id == id && $0.branch == change.branch && $0.head == change.head }) else {
            return session(id: id, pane: pane, name: name, branch: change.branch)
        }
        card.session = id
        return card
    }
}

/// The sidebar of a session's chat: what runs it (Agent), what it changed (Change) and where
/// the change goes (Ship), and the one next act, the sidebar's only gold button. `name` is the
/// session's, so an act names its session: `Send 2 comments to hearth-api`. Where the change is
/// not reviewed here, the Change section says where it is, with no act.
public struct SessionSidebarModel: Equatable, Sendable {
    /// Where the change is reviewed: here, by the gold button, or where the line says.
    public enum Reviewer: Equatable, Sendable {
        case here
        case elsewhere(String)
    }

    public struct Line: Equatable, Sendable {
        public enum Tone: Equatable, Sendable { case plain, muted, warns, fails }
        public let text: String
        public var tone: Tone = .plain
        public var link: URL?
        /// The line names a thing, and the lines after it tell about it.
        public var isTitle = false
    }

    public struct Section: Equatable, Sendable {
        public let title: String
        public let lines: [Line]
    }

    public enum NextAct: Hashable, Sendable {
        case review(files: Int)
        case send(comments: Int, to: String)
        case sendFailure(to: String)
        case merge(number: Int)

        /// The act is about the pull request: its button stands in the Ship section.
        public var ships: Bool {
            switch self {
            case .review, .send: false
            case .sendFailure, .merge: true
            }
        }

        /// `Review 3 files`; `Send 2 comments to hearth-api`; `Merge #214`.
        public var title: String {
            switch self {
            case let .review(files): "Review \(files) " + (files == 1 ? "file" : "files")
            case let .send(comments, to): "Send \(comments) " + (comments == 1 ? "comment" : "comments") + " to " + to
            case let .sendFailure(to): "Send the failure to " + to
            case let .merge(number): "Merge #\(number)"
            }
        }

        /// Where the review opens for the act, at `head`: a send opens on Finish, where the
        /// comments go; a review opens on its files.
        public func place(head: String) -> ReviewPlace? {
            guard case .send = self else { return nil }
            return ReviewPlace(head: head, screen: .finish, stop: 0, line: 0)
        }
    }

    public let agent: Section
    public let change: Section
    public let ship: Section
    /// The one gold button, and the acts that stand beside it as plain ones.
    public let next: NextAct?
    public let others: [NextAct]
    /// Whether a button puts the session in SHIP (true) or takes it out (false); nil: neither.
    public let queues: Bool?

    /// `failed`: why the host's answer did not come, while there is none. `far` is the machine
    /// the session runs on, when it is not the linked one: a merge is done there.
    public init(
        name: String, agent: String?, destinations: ChatDestinations?, failed: String? = nil, reviewer: Reviewer, far: String? = nil,
        now: Date = Date(), zone: TimeZone = .current
    ) {
        var agentLines: [Line] = []
        if let running = destinations?.now {
            agentLines.append(Line(text: HandoffWords.title(running.agent, running.account), isTitle: true))
            if !running.login.isEmpty { agentLines.append(Line(text: running.login, tone: .muted)) }
            agentLines.append(Line(text: HandoffWords.limits(running.meters, asOf: running.asOf, now: now, zone: zone), tone: .muted))
        } else if let agent {
            agentLines.append(Line(text: HandoffWords.name(agent), isTitle: true))
        }
        self.agent = Section(title: "Agent", lines: agentLines)

        var changeLines: [Line] = []
        var acts: [NextAct] = []
        if let destinations {
            if let c = destinations.change {
                if c.files == 0 && c.comments == 0 {
                    changeLines.append(Line(text: c.branch.isEmpty ? "No branch" : "No change on " + c.branch, isTitle: true))
                } else {
                    changeLines.append(Line(text: (c.branch.isEmpty ? "No branch" : c.branch) + " · against " + c.base, isTitle: true))
                    changeLines.append(Line(text: "\(c.files) " + (c.files == 1 ? "file" : "files") + " · +\(c.added) −\(c.removed)", tone: .muted))
                    if c.comments > 0 {
                        changeLines.append(Line(text: "\(c.comments) " + (c.comments == 1 ? "comment" : "comments") + " kept", tone: .muted))
                    }
                    if case let .elsewhere(line) = reviewer {
                        changeLines.append(Line(text: line, tone: .muted))
                    } else if c.branch.isEmpty {
                        // A review keeps its comments by branch: on a detached HEAD there is no act.
                        changeLines.append(Line(text: "Check out a branch to review", tone: .muted))
                    } else if c.comments > 0 {
                        acts.append(.send(comments: c.comments, to: name))
                    } else if c.files > 0 {
                        acts.append(.review(files: c.files))
                    }
                }
            } else if !destinations.changeError.isEmpty {
                changeLines.append(Line(text: "! Could not read the change", tone: .warns, isTitle: true))
                changeLines.append(Line(text: destinations.changeError, tone: .muted))
            } else {
                changeLines.append(Line(text: "Update matchblox on this host to see the change", tone: .muted))
            }
        } else if let failed {
            changeLines.append(Line(text: "! Could not read the session", tone: .warns, isTitle: true))
            changeLines.append(Line(text: failed, tone: .muted))
        } else {
            changeLines.append(Line(text: "Reading the change…", tone: .muted))
        }
        self.change = Section(title: "Change", lines: changeLines)

        var shipLines: [Line] = []
        if let ship = destinations?.ship {
            shipLines = Self.queueLines(ship, far: far, zone: zone)
            if far == nil {
                if !ship.failed.isEmpty { acts.append(.sendFailure(to: name)) }
                if ship.can && ship.first { acts.append(.merge(number: ship.number)) }
            }
        }
        let ranked = acts.sorted { Self.rank($0) < Self.rank($1) }
        next = ranked.first
        others = Array(ranked.dropFirst())
        queues = far != nil ? nil : destinations?.ship.flatMap { $0.isIn ? false : $0.canAdd ? true : nil }

        // One that failed goes first: it needs the builder before any other.
        let all = destinations?.pullRequests ?? []
        let pulls = all.filter { $0.failed != nil } + all.filter { $0.failed == nil }
        let manyRepos = Set(pulls.map(\.repo)).count > 1
        for pr in pulls {
            shipLines.append(Line(text: "#\(pr.number) \(pr.title)", link: pr.webURL, isTitle: true))
            let repo = manyRepos ? pr.repo + " · " : ""
            if let failed = pr.failed {
                shipLines.append(Line(text: "✗ " + repo + failed, tone: .fails))
            } else {
                shipLines.append(Line(text: repo + pr.status, tone: .muted))
            }
        }
        if shipLines.isEmpty {
            let empty = destinations != nil ? "No pull request" : failed != nil ? "Not read" : "Reading the pull requests…"
            shipLines.append(Line(text: empty, tone: .muted))
        }
        self.ship = Section(title: "Ship", lines: shipLines)
    }

    /// Which act is the gold one: what the builder already wrote, then what is broken, then the
    /// merge, then a new review.
    private static func rank(_ act: NextAct) -> Int {
        switch act {
        case .send: 0
        case .sendFailure: 1
        case .merge: 2
        case .review: 3
        }
    }

    /// The session's place in SHIP and why, what goes before it, and where to act on it when
    /// that is not here.
    private static func queueLines(_ ship: ChatShip, far: String?, zone: TimeZone) -> [Line] {
        var lines: [Line] = []
        if ship.isIn {
            if ship.place > 0 {
                lines.append(Line(text: "\(ship.place) in SHIP" + (ship.why.isEmpty ? "" : " · " + ship.why), isTitle: true))
            } else if ship.failed.isEmpty {
                lines.append(Line(text: "Back in SHIP when it rests", tone: .muted))
            }
            if ship.place > 0, ship.word == "behind" {
                lines.append(Line(text: "Update its branch, then merge", tone: .muted))
            }
            if !ship.after.isEmpty, ship.can {
                lines.append(Line(text: "Merges after " + ship.after, tone: .muted))
            }
        }
        if let old = ship.old {
            lines.append(Line(text: "GitHub was last read at " + clock(old, zone) + " · no merge until it is read again", tone: .warns))
        }
        if let far {
            if !ship.failed.isEmpty {
                lines.append(Line(text: "See it on " + far, tone: .muted))
            } else if ship.can && ship.first {
                lines.append(Line(text: "Merge it on " + far, tone: .muted))
            } else if ship.canAdd {
                lines.append(Line(text: "Add it on " + far, tone: .muted))
            }
        }
        return lines
    }

    private static func clock(_ at: Date, _ zone: TimeZone) -> String {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.timeZone = zone
        f.dateFormat = "HH:mm"
        return f.string(from: at)
    }
}
