import Foundation

/// The owner's own check before an act that leaves the phone: Face ID, or the passcode, over
/// `LAContext` in the app; a stub in the tests. False: the check failed or was cancelled.
public protocol OwnerCheck: Sendable {
    func check(_ reason: String) async -> Bool
}

/// How a host answered one review act.
public enum ReviewReply: Equatable, Sendable {
    /// Done; `body` is the answer of a read.
    case answered(Data?)
    /// The host refused, in its own words.
    case refused(String)
    /// The host is out of reach: nothing was sent, or no answer came.
    case unreached
}

/// The computer a review is on: its name for the person, and its review acts.
public protocol ReviewHost: Sendable {
    var name: String { get }
    func ask(_ act: PhoneAct) async -> ReviewReply
}

/// What came of a send or an ok, as the finish screen says it.
public enum ReviewOutcome: Equatable, Sendable {
    case done(String)
    case refused(String)
    /// Comments would be discarded, and the owner has not typed `yes`: nothing was checked or sent.
    case needsYes
    /// The Face ID check failed: nothing was sent.
    case notChecked
    case unreached(String)
}

/// Finish: the comments kept at the head the owner saw, and the two ways out. Send pastes them
/// to the agent. An ok approves that head for a push, or approves a branch ready for review;
/// with comments kept it first discards them, which takes a typed `yes`. Both take Face ID
/// first. The ok names the head and folder of the change shown and the push the comments read
/// named, never a newer snapshot's.
public struct ReviewFinish: Equatable, Sendable {
    public let card: ReviewCard
    public let shown: ReviewBody
    public let comments: [ReviewComment]
    public let pushFor: ReviewFor?

    public init(card: ReviewCard, shown: ReviewBody, comments: ReviewComments) {
        self.card = card
        self.shown = shown
        self.comments = comments.unsent
        pushFor = comments.pushFor
    }

    /// An ok with comments kept discards them: it asks a typed `yes`.
    public var asksConfirm: Bool { !comments.isEmpty }

    public var sendLabel: String { "send \(Self.count(comments.count)) to \(card.name)" }

    /// A branch ready for review is on the remote already: the ok approves it and pushes nothing.
    private var approves: Bool { card.state == "ready" }

    public var okLabel: String {
        if asksConfirm { return "discard \(Self.count(comments.count)) and \(approves ? "approve" : "push")" }
        return approves ? "approve" : "ok to push"
    }

    /// The line under the ok: what comes next, and what the agent does with it.
    public var okNote: String {
        approves ? "Face ID comes next. \(card.name) gets the review ok line." : "Face ID comes next. The agent pushes on the review ok line."
    }

    /// The push the acts name: the comments read's, unchanged, else the change shown.
    private var push: ReviewFor { pushFor ?? ReviewSession.named(shown) }

    /// Only a held push has a card to dismiss: one that waits.
    public var canDismiss: Bool { card.state == "waits" }

    public func send(via host: some ReviewHost, check: some OwnerCheck) async -> ReviewOutcome {
        guard !comments.isEmpty else { return .refused("no comments to send") }
        guard await check.check("Send \(Self.count(comments.count)) to \(card.name).") else { return .notChecked }
        let act = ReviewActs.send(pane: card.pane, head: shown.review.head, dir: shown.dir, for: push, session: card.session)
        return Self.outcome(await host.ask(act), card: card, host: host, done: "\(Self.count(comments.count)) sent to \(card.name)")
    }

    /// `typed` is what the owner typed to confirm a discard; it must be `yes` when comments are kept.
    public func ok(typed: String, via host: some ReviewHost, check: some OwnerCheck) async -> ReviewOutcome {
        let head = shown.review.head
        // The check names card.branch, so a push read for another branch is not approved under it.
        guard !head.isEmpty, !shown.dir.isEmpty, let pushFor, !approves || pushFor.branch == card.branch else {
            return .refused("\(card.name) changed · review it again")
        }
        if asksConfirm && typed != "yes" { return .needsYes }
        guard await check.check(approves ? "Approve \(card.branch)." : "Push \(card.name).") else { return .notChecked }
        if asksConfirm {
            let discarded = await host.ask(ReviewActs.discard(pane: card.pane, head: head, dir: shown.dir, typed: typed, for: pushFor, session: card.session))
            guard case .answered = discarded else { return Self.outcome(discarded, card: card, host: host, done: "") }
        }
        let act = ReviewActs.ok(pane: card.pane, head: head, dir: shown.dir, for: pushFor, session: card.session)
        let done = approves ? "\(card.branch) approved · \(card.name) gets the review ok line" : "ok to push sent to \(card.name)"
        return Self.outcome(await host.ask(act), card: card, host: host, done: done)
    }

    /// Drops the card of a held push for good, after the owner's check; the push still waits on
    /// the desk, which shows it.
    public func dismiss(via host: some ReviewHost, check: some OwnerCheck) async -> ReviewOutcome {
        guard canDismiss else { return .refused("only the card of a held push is dismissed") }
        let head = shown.review.head
        guard !head.isEmpty, !shown.dir.isEmpty else { return .refused("\(card.name) changed · review it again") }
        guard await check.check("Dismiss the review of \(card.name).") else { return .notChecked }
        let act = ReviewActs.dismiss(pane: card.pane, head: head, dir: shown.dir, for: push, session: card.session)
        return Self.outcome(await host.ask(act), card: card, host: host, done: "\(card.name)'s card is dismissed · the push still waits")
    }

    static func outcome(_ reply: ReviewReply, card: ReviewCard, host: some ReviewHost, done: String) -> ReviewOutcome {
        switch reply {
        case .answered: .done(done)
        case .refused(let why): .refused(why)
        case .unreached: .unreached(ReviewSession.unreached(host: host.name, card: card))
        }
    }

    static func count(_ n: Int) -> String { n == 1 ? "1 comment" : "\(n) comments" }
}

/// The reads and the comments of one review, over its host.
public enum ReviewSession {
    public enum Loaded: Equatable, Sendable {
        case ready(ReviewBody, ReviewComments)
        case failed(String)
        case unreached(String)
    }

    /// The line while the host cannot be reached: the review still waits, and the card stays
    /// where it is, in NEEDS YOU or, for a branch ready for review, under its session.
    public static func unreached(host: String, card: ReviewCard) -> String {
        card.state == "ready" ? "\(host) is not reached · \(card.branch) stays under \(card.name)"
            : "\(host) is not reached · the review stays in NEEDS YOU"
    }

    /// The push an act names before the comments read named one: the branch and base of the
    /// change shown.
    static func named(_ shown: ReviewBody) -> ReviewFor {
        ReviewFor(branch: shown.review.branch, base: shown.review.base)
    }

    /// Reads the change of the card's branch and head, then the comments kept at its head. A read
    /// the desk refuses ("fetch first: …", "update matchblox on …") fails in its own words.
    public static func load(_ card: ReviewCard, from host: some ReviewHost) async -> Loaded {
        switch await host.ask(ReviewActs.read(pane: card.pane, branch: card.branch, head: card.head, session: card.session)) {
        case .unreached:
            return .unreached(unreached(host: host.name, card: card))
        case .refused(let why):
            return .failed(why)
        case .answered(let data):
            guard let data, let shown = try? JSONDecoder().decode(ReviewBody.self, from: data) else {
                return .failed("the review from \(host.name) did not read")
            }
            return await comments(card, shown: shown, via: host)
        }
    }

    /// Reads the comments kept at the head shown, and the push an ok would be for.
    public static func comments(_ card: ReviewCard, shown: ReviewBody, via host: some ReviewHost) async -> Loaded {
        switch await host.ask(ReviewActs.comments(pane: card.pane, head: shown.review.head, dir: shown.dir, for: named(shown), session: card.session)) {
        case .unreached:
            return .unreached(unreached(host: host.name, card: card))
        case .refused(let why):
            return .failed(why)
        case .answered(let data):
            guard let comments = try? JSONDecoder().decode(ReviewComments.self, from: data ?? Data("{}".utf8)) else {
                return .failed("the comments from \(host.name) did not read")
            }
            return .ready(shown, comments)
        }
    }

    /// Keeps a comment on the host, at the head shown; one with no text takes the line's away.
    public static func keep(_ comment: ReviewComment, card: ReviewCard, shown: ReviewBody, via host: some ReviewHost) async -> ReviewOutcome {
        let act = ReviewActs.comment(comment, pane: card.pane, head: shown.review.head, dir: shown.dir, for: named(shown), session: card.session)
        let done = comment.text.isEmpty ? "comment removed from \(comment.place)" : "comment kept on \(comment.place)"
        return ReviewFinish.outcome(await host.ask(act), card: card, host: host, done: done)
    }
}
