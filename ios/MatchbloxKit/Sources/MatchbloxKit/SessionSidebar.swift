import Foundation

extension ReviewCard {
    /// The review of a session with no card, from its sidebar: the read names no head, so the
    /// host reads the session's change at its HEAD, and Finish approves no branch.
    public static func session(id: String, pane: String, name: String, branch: String) -> ReviewCard {
        ReviewCard(id: id, pane: pane, name: name, branch: branch, state: "")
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
    }

    public struct Section: Equatable, Sendable {
        public let title: String
        public let lines: [Line]
    }

    public enum NextAct: Equatable, Sendable {
        case review(files: Int)
        case send(comments: Int, to: String)

        /// `Review 3 files`; `Send 2 comments to hearth-api`.
        public var title: String {
            switch self {
            case let .review(files): "Review \(files) " + (files == 1 ? "file" : "files")
            case let .send(comments, to): "Send \(comments) " + (comments == 1 ? "comment" : "comments") + " to " + to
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
    public let next: NextAct?

    public init(
        name: String, agent: String?, destinations: ChatDestinations?, reviewer: Reviewer,
        now: Date = Date(), zone: TimeZone = .current
    ) {
        var agentLines: [Line] = []
        if let running = destinations?.now {
            agentLines.append(Line(text: HandoffWords.title(running.agent, running.account)))
            if !running.login.isEmpty { agentLines.append(Line(text: running.login, tone: .muted)) }
            agentLines.append(Line(text: HandoffWords.limits(running.meters, asOf: running.asOf, now: now, zone: zone), tone: .muted))
        } else if let agent {
            agentLines.append(Line(text: HandoffWords.name(agent)))
        }
        self.agent = Section(title: "Agent", lines: agentLines)

        var changeLines: [Line] = []
        var next: NextAct?
        if let destinations {
            if let c = destinations.change {
                if c.files == 0 && c.comments == 0 {
                    changeLines.append(Line(text: c.branch.isEmpty ? "No branch" : "No change on " + c.branch))
                } else {
                    changeLines.append(Line(text: (c.branch.isEmpty ? "No branch" : c.branch) + " · against " + c.base))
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
                        next = .send(comments: c.comments, to: name)
                    } else if c.files > 0 {
                        next = .review(files: c.files)
                    }
                }
            } else if !destinations.changeError.isEmpty {
                changeLines.append(Line(text: "! Could not read the change", tone: .warns))
                changeLines.append(Line(text: destinations.changeError, tone: .muted))
            } else {
                changeLines.append(Line(text: "Update matchblox on this host to see the change", tone: .muted))
            }
        }
        self.change = Section(title: "Change", lines: changeLines)
        self.next = next

        var shipLines: [Line] = []
        for pr in destinations?.pullRequests ?? [] {
            shipLines.append(Line(text: "#\(pr.number) \(pr.title)", link: pr.webURL))
            if let failed = pr.failed {
                shipLines.append(Line(text: "✗ " + failed, tone: .fails))
            } else {
                shipLines.append(Line(text: pr.status, tone: .muted))
            }
        }
        if shipLines.isEmpty, destinations != nil {
            shipLines.append(Line(text: "No pull request", tone: .muted))
        }
        self.ship = Section(title: "Ship", lines: shipLines)
    }
}
