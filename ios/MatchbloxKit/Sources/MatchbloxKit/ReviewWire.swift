import Foundation

/// The review and rule cards of a phone snapshot (`proto.PhoneState.reviews`, `proposals`), read
/// from the same snapshot as `PhoneState` and kept apart from it. A host sends them only to a
/// phone whose hello reads `review`.
public struct ReviewSnapshot: Decodable, Equatable, Sendable {
    public var host: String
    public var reviews: [ReviewCard]
    public var proposals: [RuleCard]

    public init(host: String = "", reviews: [ReviewCard] = [], proposals: [RuleCard] = []) {
        self.host = host
        self.reviews = reviews
        self.proposals = proposals
    }

    enum CodingKeys: String, CodingKey { case host, reviews, proposals }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        host = try c.decodeIfPresent(String.self, forKey: .host) ?? ""
        reviews = try c.decodeIfPresent([ReviewCard].self, forKey: .reviews) ?? []
        proposals = try c.decodeIfPresent([RuleCard].self, forKey: .proposals) ?? []
    }

    public static func decode(_ data: Data) throws -> ReviewSnapshot {
        try JSONDecoder().decode(ReviewSnapshot.self, from: data)
    }

    /// The reviews home lists: one per session, in the desk's order. A desk sends a card for each
    /// branch pushed from a session's clone, under the session's one phone id; as on the desk, a
    /// head pushed with no review comes first, then a push that waits. A checkout that cannot be
    /// read has nothing to show.
    public var waiting: [ReviewCard] {
        var out: [ReviewCard] = []
        for card in reviews where card.state == "pushed-unreviewed" || card.state == "waits" {
            if let i = out.firstIndex(where: { $0.id == card.id }) {
                if out[i].state == "waits", card.state == "pushed-unreviewed" { out[i] = card }
            } else {
                out.append(card)
            }
        }
        return out
    }

    /// The branches ready for review: pushed, approved by no one, blocking nothing. One per
    /// session and branch, in the desk's order. Home lists them quietly; nothing counts them.
    public var ready: [ReviewCard] {
        var out: [ReviewCard] = []
        for card in reviews where card.state == "ready" && !out.contains(where: { $0.id == card.id && $0.branch == card.branch }) {
            out.append(card)
        }
        return out
    }

    /// The review that waits for the owner on the session with this phone id, as home lists it.
    public func waiting(session id: String) -> ReviewCard? {
        guard !id.isEmpty else { return nil }
        return waiting.first { $0.id == id }
    }
}

/// A session's review card (`proto.PhoneReview`). `state` is `waits`, `pushed-unreviewed`,
/// `cannot-read`, or `ready` for a branch pushed and not approved; `why` holds the gate's lower-case labels. `id` is the session's phone id,
/// which opens its chat.
public struct ReviewCard: Decodable, Equatable, Sendable {
    public var id: String
    public var number: Int?
    public var pane: String
    public var name: String
    public var branch: String
    public var head: String
    /// The commit the change is read from: the change is `base..head`. An older desk sends none.
    public var base: String
    public var state: String
    public var commits: Int
    public var files: Int
    public var added: Int
    public var removed: Int
    public var why: [String]
    /// Of a rewrite: the commits the push takes off the remote.
    public var drops: Int
    /// The phone id each act is bound to, for a review opened from a session's chat: the host
    /// refuses the acts once another session runs in the pane. Empty from a list.
    public var session = ""

    public init(id: String, number: Int? = nil, pane: String, name: String, branch: String = "", head: String = "",
                base: String = "", state: String = "waits", commits: Int = 0, files: Int = 0, added: Int = 0, removed: Int = 0,
                why: [String] = [], drops: Int = 0) {
        self.id = id
        self.number = number
        self.pane = pane
        self.name = name
        self.branch = branch
        self.head = head
        self.base = base
        self.drops = drops
        self.state = state
        self.commits = commits
        self.files = files
        self.added = added
        self.removed = removed
        self.why = why
    }

    /// The change the card is, as git names a range: `1a2b3c4..3f9a2c1`; "" with no base.
    public var range: String {
        base.isEmpty || head.isEmpty ? "" : "\(base.prefix(7))..\(head.prefix(7))"
    }

    /// The row's words: what the card is, then the size of the change.
    /// `Ready for review · 3 commits · 2 files · +14 −3`; a ready rewrite says what it drops first.
    public var line: String {
        let size = "\(Self.count(files, "file")) · +\(added) −\(removed)"
        switch state {
        case "ready" where drops > 0: return "Rewrites history · drops \(Self.count(drops, "commit")) · " + size
        case "ready": return "Ready for review · \(Self.count(commits, "commit")) · " + size
        default:
            let what = state == "pushed-unreviewed" ? "Pushed with no review" : "Waits for your review"
            return "\(what) · " + size + (drops == 0 ? "" : " · drops \(Self.count(drops, "commit"))")
        }
    }

    private static func count(_ n: Int, _ noun: String) -> String { n == 1 ? "1 \(noun)" : "\(n) \(noun)s" }

    enum CodingKeys: String, CodingKey { case id, number, pane, name, branch, head, base, state, commits, files, added, removed, why, drops }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        number = try c.decodeIfPresent(Int.self, forKey: .number)
        pane = try c.decodeIfPresent(String.self, forKey: .pane) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        branch = try c.decodeIfPresent(String.self, forKey: .branch) ?? ""
        head = try c.decodeIfPresent(String.self, forKey: .head) ?? ""
        base = try c.decodeIfPresent(String.self, forKey: .base) ?? ""
        state = try c.decodeIfPresent(String.self, forKey: .state) ?? ""
        commits = try c.decodeIfPresent(Int.self, forKey: .commits) ?? 0
        files = try c.decodeIfPresent(Int.self, forKey: .files) ?? 0
        added = try c.decodeIfPresent(Int.self, forKey: .added) ?? 0
        removed = try c.decodeIfPresent(Int.self, forKey: .removed) ?? 0
        why = try c.decodeIfPresent([String].self, forKey: .why) ?? []
        drops = try c.decodeIfPresent(Int.self, forKey: .drops) ?? 0
    }
}

/// A rule the owner's comments propose (`proto.PhoneProposal`): the rule and the words of the
/// comments it comes from.
public struct RuleCard: Decodable, Equatable, Sendable {
    public var id: String
    public var rule: String
    public var slug: String
    public var comments: [String]

    enum CodingKeys: String, CodingKey { case id, rule, slug, comments }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        rule = try c.decodeIfPresent(String.self, forKey: .rule) ?? ""
        slug = try c.decodeIfPresent(String.self, forKey: .slug) ?? ""
        comments = try c.decodeIfPresent([String].self, forKey: .comments) ?? []
    }
}

/// The body of a `review:` read (`proto.ReviewRead`). `dir` is a token for the folder the host
/// read, which every later act names back.
public struct ReviewBody: Decodable, Equatable, Sendable {
    public var dir: String
    public var against: String
    public var review: Review
    /// The host keeps a comment on a range of lines; false from an older host.
    public var ranges: Bool

    public init(dir: String, against: String, review: Review, ranges: Bool = false) {
        self.dir = dir
        self.against = against
        self.review = review
        self.ranges = ranges
    }

    enum CodingKeys: String, CodingKey { case dir, against, review, ranges }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        dir = try c.decodeIfPresent(String.self, forKey: .dir) ?? ""
        against = try c.decodeIfPresent(String.self, forKey: .against) ?? ""
        review = try c.decode(Review.self, forKey: .review)
        ranges = try c.decodeIfPresent(Bool.self, forKey: .ranges) ?? false
    }
}

/// One branch's change against its base (`review.Review`).
public struct Review: Decodable, Equatable, Sendable {
    public struct Commit: Decodable, Equatable, Sendable {
        public var hash: String
        public var subject: String
    }

    public var session: String
    public var repo: String
    public var branch: String
    public var base: String
    public var head: String
    public var upstream: String
    /// Set when the change was too large to send whole.
    public var note: String
    public var commits: [Commit]
    public var files: [ReviewFile]

    public init(session: String = "", repo: String = "", branch: String = "", base: String = "", head: String,
                upstream: String = "", note: String = "", commits: [Commit] = [], files: [ReviewFile]) {
        self.session = session
        self.repo = repo
        self.branch = branch
        self.base = base
        self.head = head
        self.upstream = upstream
        self.note = note
        self.commits = commits
        self.files = files
    }

    enum CodingKeys: String, CodingKey { case session, repo, branch, base, head, upstream, note, commits, files }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        session = try c.decodeIfPresent(String.self, forKey: .session) ?? ""
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        branch = try c.decodeIfPresent(String.self, forKey: .branch) ?? ""
        base = try c.decodeIfPresent(String.self, forKey: .base) ?? ""
        head = try c.decodeIfPresent(String.self, forKey: .head) ?? ""
        upstream = try c.decodeIfPresent(String.self, forKey: .upstream) ?? ""
        note = try c.decodeIfPresent(String.self, forKey: .note) ?? ""
        commits = try c.decodeIfPresent([Commit].self, forKey: .commits) ?? []
        files = try c.decodeIfPresent([ReviewFile].self, forKey: .files) ?? []
    }
}

/// One file's change. `status` is `added`, `deleted`, `renamed`, `copied` or `modified`; a
/// binary or too large file has no hunks.
public struct ReviewFile: Decodable, Equatable, Sendable {
    public var old: String
    public var new: String
    public var status: String
    public var binary: Bool
    public var tooLarge: Bool
    public var added: Int
    public var removed: Int
    public var hunks: [ReviewHunk]

    public init(old: String = "", new: String, status: String = "modified", binary: Bool = false, tooLarge: Bool = false,
                added: Int = 0, removed: Int = 0, hunks: [ReviewHunk] = []) {
        self.old = old
        self.new = new
        self.status = status
        self.binary = binary
        self.tooLarge = tooLarge
        self.added = added
        self.removed = removed
        self.hunks = hunks
    }

    /// The name the file has after the change, or before it for a deleted file.
    public var name: String { new.isEmpty ? old : new }

    enum CodingKeys: String, CodingKey { case old, new, status, binary, tooLarge, added, removed, hunks }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        old = try c.decodeIfPresent(String.self, forKey: .old) ?? ""
        new = try c.decodeIfPresent(String.self, forKey: .new) ?? ""
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
        binary = try c.decodeIfPresent(Bool.self, forKey: .binary) ?? false
        tooLarge = try c.decodeIfPresent(Bool.self, forKey: .tooLarge) ?? false
        added = try c.decodeIfPresent(Int.self, forKey: .added) ?? 0
        removed = try c.decodeIfPresent(Int.self, forKey: .removed) ?? 0
        hunks = try c.decodeIfPresent([ReviewHunk].self, forKey: .hunks) ?? []
    }
}

public struct ReviewHunk: Decodable, Equatable, Sendable {
    public var oldStart: Int
    public var newStart: Int
    /// The function the hunk is in, as git names it (`func` on the wire).
    public var function: String
    public var lines: [ReviewLine]

    public init(oldStart: Int = 1, newStart: Int = 1, function: String = "", lines: [ReviewLine]) {
        self.oldStart = oldStart
        self.newStart = newStart
        self.function = function
        self.lines = lines
    }

    enum CodingKeys: String, CodingKey {
        case oldStart, newStart, lines
        case function = "func"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        oldStart = try c.decodeIfPresent(Int.self, forKey: .oldStart) ?? 0
        newStart = try c.decodeIfPresent(Int.self, forKey: .newStart) ?? 0
        function = try c.decodeIfPresent(String.self, forKey: .function) ?? ""
        lines = try c.decodeIfPresent([ReviewLine].self, forKey: .lines) ?? []
    }
}

/// One line of a hunk. `kind` is `ctx`, `add` or `del`; `old` and `new` are its numbers on each
/// side, 0 where it has none. `marks` are the changed words, as UTF-8 byte offsets in `text`.
public struct ReviewLine: Decodable, Equatable, Sendable {
    public struct Span: Decodable, Equatable, Sendable {
        public var from: Int
        public var to: Int

        public init(from: Int, to: Int) {
            self.from = from
            self.to = to
        }
    }

    public var kind: String
    public var old: Int
    public var new: Int
    public var text: String
    public var noEOL: Bool
    public var marks: [Span]

    public init(kind: String, old: Int = 0, new: Int = 0, text: String, noEOL: Bool = false, marks: [Span] = []) {
        self.kind = kind
        self.old = old
        self.new = new
        self.text = text
        self.noEOL = noEOL
        self.marks = marks
    }

    public var isChange: Bool { kind == "add" || kind == "del" }

    enum CodingKeys: String, CodingKey { case kind, old, new, text, noEOL, marks }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        old = try c.decodeIfPresent(Int.self, forKey: .old) ?? 0
        new = try c.decodeIfPresent(Int.self, forKey: .new) ?? 0
        text = try c.decodeIfPresent(String.self, forKey: .text) ?? ""
        noEOL = try c.decodeIfPresent(Bool.self, forKey: .noEOL) ?? false
        marks = try c.decodeIfPresent([Span].self, forKey: .marks) ?? []
    }
}

/// One remark on one line (`review.Comment`). The host sets `head` and `at` itself, so a
/// comment Pocket sends carries neither.
public struct ReviewComment: Codable, Equatable, Sendable {
    public var file: String
    /// The file's name before a rename; empty for none.
    public var old: String
    public var line: Int
    /// The last line of a range on the same side; 0 for the one line.
    public var end: Int
    /// `old` or `new`: the side of the diff the line is on.
    public var side: String
    public var code: String
    public var text: String
    public var head: String

    public init(
        file: String, old: String = "", line: Int, end: Int = 0, side: String, code: String, text: String, head: String = ""
    ) {
        self.file = file
        self.old = old
        self.line = line
        self.end = end
        self.side = side
        self.code = code
        self.text = text
        self.head = head
    }

    /// The most lines one comment covers (`review.MaxRange`).
    public static let maxRange = 500

    /// `api/limits.go:42`, or `api/limits.go:42-45` for a range.
    public var place: String { "\(file):\(lines)" }

    /// `42`, or `42-45` for a range.
    public var lines: String { end > line ? "\(line)-\(end)" : "\(line)" }

    enum CodingKeys: String, CodingKey { case file, old, line, end, side, code, text, head }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        file = try c.decodeIfPresent(String.self, forKey: .file) ?? ""
        old = try c.decodeIfPresent(String.self, forKey: .old) ?? ""
        line = try c.decodeIfPresent(Int.self, forKey: .line) ?? 0
        end = try c.decodeIfPresent(Int.self, forKey: .end) ?? 0
        side = try c.decodeIfPresent(String.self, forKey: .side) ?? ""
        code = try c.decodeIfPresent(String.self, forKey: .code) ?? ""
        text = try c.decodeIfPresent(String.self, forKey: .text) ?? ""
        head = try c.decodeIfPresent(String.self, forKey: .head) ?? ""
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(file, forKey: .file)
        if !old.isEmpty { try c.encode(old, forKey: .old) }
        try c.encode(line, forKey: .line)
        if end > line { try c.encode(end, forKey: .end) }
        try c.encode(side, forKey: .side)
        try c.encode(code, forKey: .code)
        try c.encode(text, forKey: .text)
    }
}

/// The push an ok is for (`proto.ReviewFor`), exactly as the last comments read gave it: the
/// host approves only while it is still the push.
public struct ReviewFor: Codable, Equatable, Sendable {
    public var branch: String
    public var remote: String
    /// A token for the remote's url.
    public var url: String
    public var over: String
    /// The commit the read measured the change from.
    public var base: String
    /// The remote has the branch and the clone knows no head of it: fetch first.
    public var fetch: Bool

    public init(branch: String = "", remote: String = "", url: String = "", over: String = "", base: String = "", fetch: Bool = false) {
        self.branch = branch
        self.remote = remote
        self.url = url
        self.over = over
        self.base = base
        self.fetch = fetch
    }

    enum CodingKeys: String, CodingKey { case branch, remote, url, over, base, fetch }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        branch = try c.decodeIfPresent(String.self, forKey: .branch) ?? ""
        remote = try c.decodeIfPresent(String.self, forKey: .remote) ?? ""
        url = try c.decodeIfPresent(String.self, forKey: .url) ?? ""
        over = try c.decodeIfPresent(String.self, forKey: .over) ?? ""
        base = try c.decodeIfPresent(String.self, forKey: .base) ?? ""
        fetch = try c.decodeIfPresent(Bool.self, forKey: .fetch) ?? false
    }

    /// As Go writes it: an empty field is left out.
    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        if !branch.isEmpty { try c.encode(branch, forKey: .branch) }
        if !remote.isEmpty { try c.encode(remote, forKey: .remote) }
        if !url.isEmpty { try c.encode(url, forKey: .url) }
        if !over.isEmpty { try c.encode(over, forKey: .over) }
        if !base.isEmpty { try c.encode(base, forKey: .base) }
        if fetch { try c.encode(fetch, forKey: .fetch) }
    }
}

/// One send or one approval in a repository's history (`review.Entry`).
public struct ReviewEntryRecord: Decodable, Equatable, Sendable {
    public var head: String
    public var kind: String
    public var files: [String]
    public var comments: [ReviewComment]

    enum CodingKeys: String, CodingKey { case head, kind, files, comments }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        head = try c.decodeIfPresent(String.self, forKey: .head) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        files = try c.decodeIfPresent([String].self, forKey: .files) ?? []
        comments = try c.decodeIfPresent([ReviewComment].self, forKey: .comments) ?? []
    }
}

/// The body of a `review-comments:` read (`proto.ReviewComments`): the comments not sent at
/// this head and at older heads, the earlier sends, and the push an ok would be for.
public struct ReviewComments: Decodable, Equatable, Sendable {
    public var unsent: [ReviewComment]
    public var older: [ReviewComment]
    public var sent: [ReviewEntryRecord]
    public var pushFor: ReviewFor?

    public init(unsent: [ReviewComment] = [], older: [ReviewComment] = [], sent: [ReviewEntryRecord] = [], pushFor: ReviewFor? = nil) {
        self.unsent = unsent
        self.older = older
        self.sent = sent
        self.pushFor = pushFor
    }

    enum CodingKeys: String, CodingKey {
        case unsent, older, sent
        case pushFor = "for"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        unsent = try c.decodeIfPresent([ReviewComment].self, forKey: .unsent) ?? []
        older = try c.decodeIfPresent([ReviewComment].self, forKey: .older) ?? []
        sent = try c.decodeIfPresent([ReviewEntryRecord].self, forKey: .sent) ?? []
        pushFor = try c.decodeIfPresent(ReviewFor.self, forKey: .pushFor)
    }
}

/// The review acts (`proto.ReviewPrefix` and its kin), each on the session in `pane`. Their text
/// is a `proto.ReviewAct`: the head and folder token the review read, and the push the comments
/// read named, unchanged (before it, the card's branch and base): a session may have a card for
/// each branch it pushed, and the desk picks the one the act names.
public enum ReviewActs {
    private struct Text: Encodable {
        let head: String
        let dir: String
        var comment: ReviewComment?
        var typed: String?
        var session = ""
        var pushFor: ReviewFor?

        enum CodingKeys: String, CodingKey { case head, dir, comment, typed, session }

        func encode(to encoder: Encoder) throws {
            var c = encoder.container(keyedBy: CodingKeys.self)
            try c.encode(head, forKey: .head)
            try c.encode(dir, forKey: .dir)
            try c.encodeIfPresent(comment, forKey: .comment)
            try c.encodeIfPresent(typed, forKey: .typed)
            if !session.isEmpty { try c.encode(session, forKey: .session) }
            // ReviewFor is embedded in Go's ReviewAct: its fields sit beside head and dir.
            try pushFor?.encode(to: encoder)
        }
    }

    /// Reads the change of the card on `branch` at `head`; no folder is known yet.
    public static func read(pane: String, branch: String, head: String, session: String = "") -> PhoneAct {
        act("review:", pane, Text(head: head, dir: "", session: session, pushFor: ReviewFor(branch: branch)), confirm: "")
    }

    public static func comments(pane: String, head: String, dir: String, for push: ReviewFor, session: String = "") -> PhoneAct {
        act("review-comments:", pane, Text(head: head, dir: dir, session: session, pushFor: push), confirm: "")
    }

    /// Keeps `comment` on its line; an empty text takes the line's comment away.
    public static func comment(_ comment: ReviewComment, pane: String, head: String, dir: String, for push: ReviewFor, session: String = "") -> PhoneAct {
        act("review-comment:", pane, Text(head: head, dir: dir, comment: comment, session: session, pushFor: push), confirm: "")
    }

    public static func send(pane: String, head: String, dir: String, for push: ReviewFor, session: String = "") -> PhoneAct {
        act("review-send:", pane, Text(head: head, dir: dir, session: session, pushFor: push), confirm: "y")
    }

    public static func discard(pane: String, head: String, dir: String, typed: String, for push: ReviewFor, session: String = "") -> PhoneAct {
        act("review-discard:", pane, Text(head: head, dir: dir, typed: typed, session: session, pushFor: push), confirm: "y")
    }

    public static func ok(pane: String, head: String, dir: String, for push: ReviewFor, session: String = "") -> PhoneAct {
        act("review-ok:", pane, Text(head: head, dir: dir, session: session, pushFor: push), confirm: "y")
    }

    /// Drops the card of a held push for good; the push still waits on the desk.
    public static func dismiss(pane: String, head: String, dir: String, for push: ReviewFor, session: String = "") -> PhoneAct {
        act("review-dismiss:", pane, Text(head: head, dir: dir, session: session, pushFor: push), confirm: "y")
    }

    private static func act(_ prefix: String, _ pane: String, _ text: Text, confirm: String) -> PhoneAct {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        let data = (try? encoder.encode(text)) ?? Data()
        return PhoneAct(recID: prefix + pane, text: String(decoding: data, as: UTF8.self), confirm: confirm)
    }
}
