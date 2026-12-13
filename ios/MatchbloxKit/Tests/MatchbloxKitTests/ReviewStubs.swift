import Foundation
@testable import MatchbloxKit

/// What the stubs saw, in order: `check` for each Face ID check, `act <prefix>` for each act.
actor ReviewLog {
    private(set) var lines: [String] = []
    private(set) var acts: [PhoneAct] = []
    /// The reason each Face ID check gave, in order.
    private(set) var reasons: [String] = []

    func checked(_ reason: String = "") {
        lines.append("check")
        reasons.append(reason)
    }

    func sent(_ act: PhoneAct) {
        acts.append(act)
        lines.append("act " + ReviewLog.prefix(of: act))
    }

    static func prefix(of act: PhoneAct) -> String {
        guard let colon = act.recID.firstIndex(of: ":") else { return act.recID }
        return String(act.recID[...colon])
    }
}

/// A host that answers each act by its prefix (`review-ok:`), `.answered(nil)` when told
/// nothing, or is out of reach.
actor StubReviewHost: ReviewHost {
    private let label: String
    private let log: ReviewLog
    private let reachable: Bool
    private var replies: [String: ReviewReply] = [:]

    init(name: String = "build-box", log: ReviewLog, reachable: Bool = true) {
        label = name
        self.log = log
        self.reachable = reachable
    }

    nonisolated var name: String { label }

    func answer(_ prefix: String, with reply: ReviewReply) {
        replies[prefix] = reply
    }

    func ask(_ act: PhoneAct) async -> ReviewReply {
        guard reachable else { return .unreached }
        await log.sent(act)
        return replies[ReviewLog.prefix(of: act)] ?? .answered(nil)
    }
}

/// The Face ID check, passed or failed as told.
struct StubOwnerCheck: OwnerCheck {
    let passes: Bool
    let log: ReviewLog

    func check(_ reason: String) async -> Bool {
        await log.checked(reason)
        return passes
    }
}

enum ReviewSample {
    static let card = ReviewCard(id: "a1b2c3d4e5f6", number: 3, pane: "%3", name: "api-fix", branch: "api-fix", head: "3f9a2c1d",
                                 base: "1a2b3c4d", commits: 3, files: 3, added: 4, removed: 1, why: ["ci"])
    static let push = ReviewFor(branch: "api-fix", remote: "origin", url: "t:0a1b2c3d", over: "9e8d7c6b")

    static func hunk(_ start: Int, changed: Int = 1) -> ReviewHunk {
        var lines = [ReviewLine(kind: "ctx", old: start, new: start, text: "\tif err != nil {")]
        for i in 0..<changed {
            lines.append(ReviewLine(kind: "del", old: start + 1 + i, text: "\t\treturn err"))
            lines.append(ReviewLine(kind: "add", new: start + 1 + i, text: "\t\treturn fmt.Errorf(\"%w\", err)"))
        }
        return ReviewHunk(oldStart: start, newStart: start, lines: lines)
    }

    /// Two hunks in `api/limits.go`, a binary file with none, one hunk in `api/check.go`.
    static let review = Review(head: "3f9a2c1d", files: [
        ReviewFile(old: "api/limits.go", new: "api/limits.go", added: 2, removed: 2, hunks: [hunk(10), hunk(40)]),
        ReviewFile(old: "assets/logo.png", new: "assets/logo.png", binary: true),
        ReviewFile(old: "api/check.go", new: "api/check.go", added: 1, removed: 1, hunks: [hunk(5)]),
    ])

    static let shown = ReviewBody(dir: "t:9f8e7d6c", against: "main", review: review)

    static func comment(_ text: String = "Say which file failed.", line: Int = 11) -> ReviewComment {
        ReviewComment(file: "api/limits.go", line: line, side: "new", code: "\t\treturn fmt.Errorf(\"%w\", err)", text: text, head: "3f9a2c1d")
    }

    /// A branch ready for review: pushed, approved by no one, blocking nothing (#618).
    static var readyCard: ReviewCard {
        var c = card
        c.state = "ready"
        c.name = "docs"
        c.branch = "docs-quick-start"
        c.why = []
        return c
    }

    static func finish(comments: Int, push: ReviewFor? = push, card: ReviewCard = ReviewSample.card) -> ReviewFinish {
        let kept = (0..<comments).map { comment(line: 11 + $0) }
        return ReviewFinish(card: card, shown: shown, comments: ReviewComments(unsent: kept, pushFor: push))
    }

    /// The text of an act as a JSON object.
    static func text(_ act: PhoneAct) throws -> [String: Any] {
        try JSONSerialization.jsonObject(with: Data(act.text.utf8)) as? [String: Any] ?? [:]
    }
}
