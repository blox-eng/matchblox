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

    /// `failed`: why the host's answer did not come, while there is none.
    public init(
        name: String, agent: String?, destinations: ChatDestinations?, failed: String? = nil, reviewer: Reviewer,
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
        var next: NextAct?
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
                        next = .send(comments: c.comments, to: name)
                    } else if c.files > 0 {
                        next = .review(files: c.files)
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
        self.next = next

        var shipLines: [Line] = []
        let pulls = destinations?.pullRequests ?? []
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
}
