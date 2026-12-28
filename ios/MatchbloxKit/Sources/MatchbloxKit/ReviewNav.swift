import Foundation

/// Where the review stands: one hunk of one file, and the line a comment goes on. The head's
/// roll moves one hunk a detent, across files; a file with no hunks (binary, too large) is
/// passed over. A tap chooses a line; until then it is the hunk's first changed line.
public struct ReviewCursor: Equatable, Sendable {
    private let review: Review
    /// Every hunk, as (file, hunk), in reading order.
    private let stops: [Stop]
    private var at = 0
    private var tapped: Int?
    /// The other end of a range from the chosen line, a row of the hunk shown.
    private var through: Int?

    private struct Stop: Equatable, Sendable {
        let file: Int
        let hunk: Int
    }

    public init(_ review: Review) {
        self.review = review
        stops = review.files.indices.flatMap { f in review.files[f].hunks.indices.map { Stop(file: f, hunk: $0) } }
    }

    public var isEmpty: Bool { stops.isEmpty }
    /// The head the change was read at.
    public var head: String { review.head }

    /// File `i` of the review, or nil.
    public func changedFile(_ i: Int) -> ReviewFile? {
        review.files.indices.contains(i) ? review.files[i] : nil
    }
    public var file: Int { stops.isEmpty ? 0 : stops[at].file }
    public var hunk: Int { stops.isEmpty ? 0 : stops[at].hunk }
    /// `2 of 7`: the hunk among all of the review's.
    public var place: (index: Int, count: Int) { (at + 1, stops.count) }

    /// The hunk among all of the review's, from 0.
    public var stop: Int { at }

    /// Goes to hunk `stop` of all; false, and stays, for one the review does not have.
    @discardableResult
    public mutating func go(stop: Int) -> Bool {
        guard stops.indices.contains(stop) else { return false }
        at = stop
        (tapped, through) = (nil, nil)
        return true
    }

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
        (tapped, through) = (nil, nil)
        return .scrollback
    }

    /// Goes to the first hunk of `file`; false, and stays, for a file with none.
    @discardableResult
    public mutating func open(file: Int) -> Bool {
        guard let i = stops.firstIndex(where: { $0.file == file }) else { return false }
        at = i
        (tapped, through) = (nil, nil)
        return true
    }

    /// A tap on a line of the hunk shown; a tap off it changes nothing.
    public mutating func choose(line: Int) {
        guard let lines = current?.hunk.lines, lines.indices.contains(line) else { return }
        (tapped, through) = (line, nil)
    }

    /// The rows a comment goes on: the chosen line, or the range from it.
    public var span: ClosedRange<Int>? {
        guard let i = chosen else { return nil }
        return min(i, through ?? i)...max(i, through ?? i)
    }

    /// A second tap in the hunk shown, at row `line`: with the chosen line it makes a range on
    /// the chosen line's side; a tap on the chosen line ends the range. False, and nothing
    /// changes, for a row on the other side.
    public mutating func extend(to line: Int) -> Bool {
        guard let lines = current?.hunk.lines, lines.indices.contains(line), let from = chosen,
              (lines[line].kind == "del") == (lines[from].kind == "del") else { return false }
        (tapped, through) = (from, line == from ? nil : line)
        return true
    }

    /// A comment on the chosen line, or on the range from it, with `text`. A removed line is
    /// commented on its old side.
    public func anchor(text: String = "") -> ReviewComment? {
        guard let shown = current, let span else { return nil }
        let file = shown.file
        let lines = shown.hunk.lines
        let old = lines[span.lowerBound].kind == "del"
        let number = { (line: ReviewLine) in old ? line.old : line.new }
        let code = lines[span].filter { $0.kind != (old ? "add" : "del") }.map(\.text).joined(separator: "\n")
        return ReviewComment(file: file.name, old: file.old != file.new && !file.new.isEmpty ? file.old : "",
                             line: number(lines[span.lowerBound]),
                             end: span.count > 1 ? number(lines[span.upperBound]) : 0,
                             side: old ? "old" : "new", code: code, text: text, head: review.head)
    }
}

/// Where a review was when the owner left it for the box: back, it opens there again. Only for
/// the head it was read at.
public struct ReviewPlace: Equatable, Sendable {
    public let head: String
    public let screen: ReviewNav.Screen
    /// The hunk among all of the review's.
    public let stop: Int
    /// The chosen line of that hunk.
    public let line: Int

    public init(head: String, screen: ReviewNav.Screen, stop: Int, line: Int) {
        self.head = head
        self.screen = screen
        self.stop = stop
        self.line = line
    }
}

/// Where each review was left for the box, by session and branch: a session can hold several
/// branches ready for review, and each keeps its own place. A place opens once.
public struct ReviewPlaces: Sendable {
    private var kept: [String: ReviewPlace] = [:]

    public init() {}

    public mutating func keep(_ place: ReviewPlace, for card: ReviewCard) {
        kept[Self.key(card)] = place
    }

    public mutating func take(for card: ReviewCard) -> ReviewPlace? {
        kept.removeValue(forKey: Self.key(card))
    }

    private static func key(_ card: ReviewCard) -> String { "\(card.id) \(card.branch)" }
}

/// A comment open for writing, in place under its line: the line's comment when it has one,
/// else a new one with no text.
public struct ReviewEdit: Equatable, Sendable {
    /// The line's index in the hunk shown.
    public let line: Int
    public let comment: ReviewComment
    /// The line had no comment.
    public let isNew: Bool
}

extension ReviewComment {
    /// The same first line: one comment each, a line or a range from it, as the host keeps them.
    public func sameLine(_ other: ReviewComment) -> Bool {
        file == other.file && line == other.line && side == other.side
    }

    /// The comment covers `other`'s line, on its side.
    func covers(_ other: ReviewComment) -> Bool {
        file == other.file && side == other.side && (line...max(line, end)).contains(other.line)
    }
}

/// The review's screens and what the belt's keys do on them. A card opens the files; a file
/// opens its first hunk. A press of the head opens the chosen line's comment in place, its text
/// ready to edit; back cancels it. Back goes from a hunk or Finish to the files, and from the
/// files out of the review, which turns the belt back to the layout picked before it.
public struct ReviewNav: Equatable, Sendable {
    public enum Screen: Equatable, Sendable {
        case files, hunks, finish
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
    /// The comments kept at the head shown, one a line.
    public private(set) var comments: [ReviewComment] = []
    /// The comment being written, under its line.
    public private(set) var editing: ReviewEdit?
    /// The host keeps a comment on a range of lines.
    public private(set) var ranges = false

    public init(card: ReviewCard, before: BeltLayout) {
        self.card = card
        self.before = before
    }

    /// The belt shows Review while the review does.
    public var layout: BeltLayout { .review }

    /// The layout the belt turns back to when the review closes.
    public var leave: BeltLayout { before == .review ? .steer : before }

    public mutating func loaded(_ review: Review, comments: [ReviewComment] = [], ranges: Bool = false) {
        cursor = ReviewCursor(review)
        self.comments = comments
        self.ranges = ranges
    }

    /// The comments as the host has them now.
    public mutating func refreshed(comments: [ReviewComment]) {
        self.comments = comments
    }

    /// The comment that starts on line `i` of the hunk shown: the text under it.
    public func comment(atLine i: Int) -> ReviewComment? {
        guard let at = single(i) else { return nil }
        return comments.last { $0.file == at.file && $0.side == at.side && $0.line == at.line }
    }

    /// The comments drawn under row `i`, those that end there: a range's text stands below all
    /// of its code. The one open in its field is not drawn.
    public func comments(under i: Int) -> [ReviewComment] {
        guard let at = single(i) else { return [] }
        return comments.filter { c in
            c.file == at.file && c.side == at.side && max(c.line, c.end) == at.line
                && !(editing.map { !$0.isNew && $0.comment.sameLine(c) } ?? false)
        }
    }

    /// The first and the last row of the hunk shown that `comment` covers.
    private func rows(of comment: ReviewComment) -> (first: Int, last: Int)? {
        let covered = (cursor?.current?.hunk.lines ?? []).indices.filter { i in single(i).map(comment.covers) ?? false }
        guard let first = covered.first, let last = covered.last else { return nil }
        return (first, last)
    }

    /// The comment a tap on row `i` opens: the one that starts there, else a range over it.
    private func kept(at i: Int) -> ReviewComment? {
        guard let at = single(i) else { return nil }
        return comment(atLine: i) ?? comments.last { $0.covers(at) }
    }

    /// Line `i` of the hunk shown has a comment, on it or on a range over it.
    public func isMarked(line i: Int) -> Bool {
        guard let at = single(i) else { return false }
        return comments.contains { $0.covers(at) }
    }

    private func single(_ i: Int) -> ReviewComment? {
        guard var cursor, let lines = cursor.current?.hunk.lines, lines.indices.contains(i) else { return nil }
        cursor.choose(line: i)
        return cursor.anchor()
    }

    /// A tap on a file in the list: its first hunk, if it has one.
    public mutating func open(file: Int) {
        guard cursor?.open(file: file) == true else { return }
        editing = nil
        screen = .hunks
    }

    /// A line chosen without opening its comment, and a comment being written left unsaved.
    public mutating func choose(line: Int) {
        editing = nil
        cursor?.choose(line: line)
    }

    /// A tap on a line of the hunk shown: it is chosen, and its comment opens under it, its
    /// text ready to edit, or a new one; a tap on any row of a kept range opens the range. A tap
    /// on what is already open keeps it open. While a new comment's field is open and empty
    /// (`draft`), a tap on a line of its side with no comment makes a range to that line, and the
    /// field moves under the range's last row.
    public mutating func tap(line: Int, draft: String = "") {
        guard screen == .hunks, let lines = cursor?.current?.hunk.lines, lines.indices.contains(line) else { return }
        if let kept = kept(at: line) {
            if let editing, !editing.isNew, editing.comment.sameLine(kept) { return }
            choose(line: rows(of: kept)?.first ?? line)
            _ = press(.comment)
            return
        }
        if ranges, let open = editing, open.isNew, draft.isEmpty, var ranged = cursor, ranged.extend(to: line),
           let span = ranged.span, let at = ranged.anchor(), at.end - at.line < ReviewComment.maxRange,
           !comments.contains(where: { $0.sameLine(at) }) {
            cursor = ranged
            editing = ReviewEdit(line: span.upperBound, comment: at, isNew: true)
            return
        }
        guard editing?.line != line else { return }
        choose(line: line)
        _ = press(.comment)
    }

    /// The field closes without saving; the hunk and line stay.
    public mutating func dismiss() {
        editing = nil
    }

    /// The comments kept on file `i`, for its row in the files list.
    public func commentCount(file i: Int) -> Int {
        guard let file = cursor?.changedFile(i) else { return 0 }
        return comments.filter { $0.file == file.name }.count
    }

    /// `2 comments`, or nil for none.
    public static func commentWords(_ n: Int) -> String? {
        switch n {
        case ...0: nil
        case 1: "1 comment"
        default: "\(n) comments"
        }
    }

    /// Where the review is now: its screen, hunk and chosen line.
    public var place: ReviewPlace {
        ReviewPlace(head: cursor?.head ?? "", screen: screen, stop: cursor?.stop ?? 0, line: cursor?.chosen ?? 0)
    }

    /// Back from the box: the review opens where it was, if `place` is of the head shown.
    public mutating func restore(_ place: ReviewPlace) {
        guard var cursor, !place.head.isEmpty, place.head == cursor.head else { return }
        if place.screen == .hunks {
            guard cursor.go(stop: place.stop) else { return }
            cursor.choose(line: place.line)
        }
        self.cursor = cursor
        editing = nil
        screen = place.screen
    }

    /// The head rolled `notches` detents: a hunk shows, so it moves that many hunks.
    public mutating func roll(_ notches: Int) -> HeadRoute {
        guard screen == .hunks, cursor != nil else { return .nothing }
        editing = nil
        return cursor?.step(notches) ?? .nothing
    }

    /// A belt key. Returns where the review goes when it leaves this screen for another.
    public mutating func press(_ key: ReviewBelt.Key) -> Exit? {
        switch key {
        case .chat:
            editing = nil
            return .chat(id: card.id)
        case .finish:
            editing = nil
            screen = .finish
        case .comment:
            guard screen == .hunks, editing == nil, let span = cursor?.span, let at = cursor?.anchor() else { return nil }
            guard let kept = comments.last(where: { $0.sameLine(at) }) else {
                editing = ReviewEdit(line: span.upperBound, comment: at, isNew: true)
                return nil
            }
            let last = rows(of: kept)?.last ?? span.upperBound
            _ = cursor?.extend(to: last)
            editing = ReviewEdit(line: last, comment: kept, isNew: false)
        case .back:
            if editing != nil {
                editing = nil
                return nil
            }
            switch screen {
            case .files: return .close
            case .hunks, .finish: screen = .files
            }
        }
        return nil
    }

    /// The comment to send for `text`: the line's comment with this text, or with none to take
    /// it away. Nil, and the field closes, for a new comment with no text: nothing to send.
    public mutating func save(_ text: String) -> ReviewComment? {
        guard let editing else { return nil }
        var comment = editing.comment
        comment.text = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if comment.text.isEmpty && editing.isNew {
            self.editing = nil
            return nil
        }
        return comment
    }

    /// The host kept `comment` (or took it away, for no text). A new comment moves on to the
    /// next hunk; an edit stays.
    public mutating func saved(_ comment: ReviewComment) {
        let wasNew = editing?.isNew ?? false
        comments.removeAll { $0.sameLine(comment) }
        if !comment.text.isEmpty { comments.append(comment) }
        editing = nil
        if wasNew { cursor?.step(1) }
    }
}
