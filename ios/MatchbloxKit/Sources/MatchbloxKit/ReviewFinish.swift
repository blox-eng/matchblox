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
/// to the agent. An ok approves that head for a push; with comments kept it first discards
/// them, which takes a typed `yes`. Both take Face ID first. The ok names the head and folder of
/// the change shown and the push the comments read named, never a newer snapshot's.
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

    public var okLabel: String { asksConfirm ? "discard \(Self.count(comments.count)) and push" : "ok to push" }

    public func send(via host: some ReviewHost, check: some OwnerCheck) async -> ReviewOutcome {
        guard !comments.isEmpty else { return .refused("no comments to send") }
        guard await check.check("Send \(Self.count(comments.count)) to \(card.name).") else { return .notChecked }
        let act = ReviewActs.send(pane: card.pane, head: shown.review.head, dir: shown.dir)
        return Self.outcome(await host.ask(act), host: host, done: "\(Self.count(comments.count)) sent to \(card.name)")
    }

    /// `typed` is what the owner typed to confirm a discard; it must be `yes` when comments are kept.
    public func ok(typed: String, via host: some ReviewHost, check: some OwnerCheck) async -> ReviewOutcome {
        let head = shown.review.head
        guard !head.isEmpty, !shown.dir.isEmpty, let pushFor else { return .refused("\(card.name) changed · review it again") }
        if asksConfirm && typed != "yes" { return .needsYes }
        guard await check.check("Push \(card.name).") else { return .notChecked }
        if asksConfirm {
            let discarded = await host.ask(ReviewActs.discard(pane: card.pane, head: head, dir: shown.dir, typed: typed))
            guard case .answered = discarded else { return Self.outcome(discarded, host: host, done: "") }
        }
        let act = ReviewActs.ok(pane: card.pane, head: head, dir: shown.dir, for: pushFor)
        return Self.outcome(await host.ask(act), host: host, done: "ok to push sent to \(card.name)")
    }

    static func outcome(_ reply: ReviewReply, host: some ReviewHost, done: String) -> ReviewOutcome {
        switch reply {
        case .answered: .done(done)
        case .refused(let why): .refused(why)
        case .unreached: .unreached(ReviewSession.unreached(host: host.name))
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

    /// The line while the host cannot be reached: the review still waits, and the card stays.
    public static func unreached(host: String) -> String {
        "\(host) is not reached · the review stays in NEEDS YOU"
    }

    /// Reads the change, then the comments kept at its head.
    public static func load(_ card: ReviewCard, from host: some ReviewHost) async -> Loaded {
        switch await host.ask(ReviewActs.read(pane: card.pane)) {
        case .unreached:
            return .unreached(unreached(host: host.name))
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
        switch await host.ask(ReviewActs.comments(pane: card.pane, head: shown.review.head, dir: shown.dir)) {
        case .unreached:
            return .unreached(unreached(host: host.name))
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
        let act = ReviewActs.comment(comment, pane: card.pane, head: shown.review.head, dir: shown.dir)
        let done = comment.text.isEmpty ? "comment removed from \(comment.place)" : "comment kept on \(comment.place)"
        return ReviewFinish.outcome(await host.ask(act), host: host, done: done)
    }
}
