/// Where the review stands: one hunk of one file, and the line a comment goes on. The head's
/// roll moves one hunk a detent, across files; a file with no hunks (binary, too large) is
/// passed over. A tap chooses a line; until then it is the hunk's first changed line.
public struct ReviewCursor: Equatable, Sendable {
    private let review: Review
    /// Every hunk, as (file, hunk), in reading order.
    private let stops: [Stop]
    private var at = 0
    private var tapped: Int?

    private struct Stop: Equatable, Sendable {
        let file: Int
        let hunk: Int
    }

    public init(_ review: Review) {
        self.review = review
        stops = review.files.indices.flatMap { f in review.files[f].hunks.indices.map { Stop(file: f, hunk: $0) } }
    }

    public var isEmpty: Bool { stops.isEmpty }
    public var file: Int { stops.isEmpty ? 0 : stops[at].file }
    public var hunk: Int { stops.isEmpty ? 0 : stops[at].hunk }
    /// `2 of 7`: the hunk among all of the review's.
    public var place: (index: Int, count: Int) { (at + 1, stops.count) }

    public var current: (file: ReviewFile, hunk: ReviewHunk)? {
        guard !stops.isEmpty else { return nil }
        let file = review.files[stops[at].file]
        return (file, file.hunks[stops[at].hunk])
    }

    /// The line a comment goes on: the one tapped, else the hunk's first change.
    public var chosen: Int? {
        guard let lines = current?.hunk.lines, !lines.isEmpty else { return nil }
        return tapped ?? lines.firstIndex(where: \.isChange) ?? 0
    }

    /// Moves `notches` hunks (positive: on), stopping at the first and the last. `.end` when it
    /// could not move at all.
    @discardableResult
    public mutating func step(_ notches: Int) -> HeadRoute {
        guard !stops.isEmpty else { return .end }
        let to = min(max(at + notches, 0), stops.count - 1)
        guard to != at else { return .end }
        at = to
        tapped = nil
        return .scrollback
    }

    /// Goes to the first hunk of `file`; false, and stays, for a file with none.
    @discardableResult
    public mutating func open(file: Int) -> Bool {
        guard let i = stops.firstIndex(where: { $0.file == file }) else { return false }
        at = i
        tapped = nil
        return true
    }

    /// A tap on a line of the hunk shown; a tap off it changes nothing.
    public mutating func choose(line: Int) {
        guard let lines = current?.hunk.lines, lines.indices.contains(line) else { return }
        tapped = line
    }

    /// A comment on the chosen line, with `text`. A removed line is commented on its old side.
    public func anchor(text: String = "") -> ReviewComment? {
        guard let shown = current, let i = chosen else { return nil }
        let file = shown.file
        let line = shown.hunk.lines[i]
        let old = line.kind == "del"
        return ReviewComment(file: file.name, old: file.old != file.new && !file.new.isEmpty ? file.old : "",
                             line: old ? line.old : line.new, side: old ? "old" : "new", code: line.text, text: text,
                             head: review.head)
    }
}

/// The review's screens and what the belt's keys do on them. A card opens the files; a file
/// opens its first hunk. Back goes from a comment to its hunk, from a hunk or Finish to the
/// files, and from the files out of the review, which turns the belt back to the layout picked
/// before it.
public struct ReviewNav: Equatable, Sendable {
    public enum Screen: Equatable, Sendable {
        case files, hunks, comment, finish
    }

    public enum Exit: Equatable, Sendable {
        /// Out of the review: home shows again.
        case close
        /// The agent's session, by its phone id.
        case chat(id: String)
    }

    public let card: ReviewCard
    /// The belt's layout before the review.
    public let before: BeltLayout
    public private(set) var screen = Screen.files
    /// Set once the change is read.
    public private(set) var cursor: ReviewCursor?
    /// The line the comment being written is on.
    public private(set) var anchor: ReviewComment?

    public init(card: ReviewCard, before: BeltLayout) {
        self.card = card
        self.before = before
    }

    /// The belt shows Review while the review does.
    public var layout: BeltLayout { .review }

    /// The layout the belt turns back to when the review closes.
    public var leave: BeltLayout { before == .review ? .steer : before }

    public mutating func loaded(_ review: Review) {
        cursor = ReviewCursor(review)
    }

    /// A tap on a file in the list: its first hunk, if it has one.
    public mutating func open(file: Int) {
        guard cursor?.open(file: file) == true else { return }
        screen = .hunks
    }

    public mutating func choose(line: Int) {
        cursor?.choose(line: line)
    }

    /// The head rolled `notches` detents: a hunk shows, so it moves that many hunks.
    public mutating func roll(_ notches: Int) -> HeadRoute {
        guard screen == .hunks, cursor != nil else { return .nothing }
        return cursor?.step(notches) ?? .nothing
    }

    /// A belt key. Returns where the review goes when it leaves this screen for another.
    public mutating func press(_ key: ReviewBelt.Key) -> Exit? {
        switch key {
        case .chat:
            return .chat(id: card.id)
        case .finish:
            anchor = nil
            screen = .finish
        case .comment:
            guard screen == .hunks, let at = cursor?.anchor() else { return nil }
            anchor = at
            screen = .comment
        case .back:
            switch screen {
            case .files: return .close
            case .hunks, .finish: screen = .files
            case .comment: screen = .hunks
            }
            anchor = nil
        }
        return nil
    }

    /// The comment is kept: the next hunk shows.
    public mutating func commented() {
        anchor = nil
        screen = .hunks
        cursor?.step(1)
    }
}
