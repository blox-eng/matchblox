import Foundation

extension PaneCode {
    /// The machine's matchblox streams no chat.
    public static let old = "old"
}

/// `proto.ChatOpen`: the newest `n` entries of a listed session's chat.
public struct ChatOpen: Codable, Equatable, Sendable {
    public var id: String
    /// The machine the desk relays the open to; nil for the desk itself.
    public var host: String?
    public var n: Int
    /// True: the app draws a line another agent sent as a "message" entry. Nil: the desk sends
    /// it as the "user" entry it was before.
    public var messages: Bool?
    /// True: the app draws a review it sent as a "review" entry. Nil: the desk sends it as the
    /// "user" entry it was before.
    public var reviews: Bool?

    public init(id: String, host: String? = nil, n: Int, messages: Bool? = nil, reviews: Bool? = nil) {
        self.id = id
        self.host = host
        self.n = n
        self.messages = messages
        self.reviews = reviews
    }
}

/// `proto.ChatResume`: the open after a reconnect, after the entry `<At>|<ID>`.
public struct ChatResume: Codable, Equatable, Sendable {
    public var id: String
    public var host: String?
    public var n: Int
    public var after: String
    /// ChatOpen's.
    public var messages: Bool?
    public var reviews: Bool?

    public init(id: String, host: String? = nil, n: Int, after: String, messages: Bool? = nil, reviews: Bool? = nil) {
        self.id = id
        self.host = host
        self.n = n
        self.after = after
        self.messages = messages
        self.reviews = reviews
    }
}

/// `proto.ChatOlder`: `n` entries before the entry whose `at` is `before`.
public struct ChatOlder: Codable, Equatable, Sendable {
    public var stream: String
    public var before: String
    public var n: Int

    public init(stream: String, before: String, n: Int) {
        self.stream = stream
        self.before = before
        self.n = n
    }
}

public struct ChatClose: Codable, Equatable, Sendable {
    public var stream: String

    public init(stream: String) {
        self.stream = stream
    }
}

/// `proto.ChatEntry`: one row of the chat. `at` is opaque: Pocket only sends it back.
public struct ChatEntry: Codable, Equatable, Sendable, Identifiable {
    public var id: String
    public var at: String
    /// A `chat.Kind`: user, assistant, thinking, tool, result, diff, question, todo, plan,
    /// divider, unknown or cut.
    public var kind: String
    public var text: String
    public var extra: [String: String]
    public var segment: Int
    /// When the agent wrote the entry; nil when its record does not say, or from a machine
    /// older than the chat by turn.
    public var time: Date?

    public init(
        id: String, at: String, kind: String, text: String, extra: [String: String] = [:], segment: Int, time: Date? = nil
    ) {
        self.id = id
        self.at = at
        self.kind = kind
        self.text = text
        self.extra = extra
        self.segment = segment
        self.time = time
    }

    enum CodingKeys: String, CodingKey {
        case id, at, kind, text, extra, segment, time
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        at = try c.decodeIfPresent(String.self, forKey: .at) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        text = try c.decodeIfPresent(String.self, forKey: .text) ?? ""
        extra = try c.decodeIfPresent([String: String].self, forKey: .extra) ?? [:]
        segment = try c.decodeIfPresent(Int.self, forKey: .segment) ?? 0
        // A time the app cannot read is no time: it never costs the chat an entry.
        time = try? RFC3339.decode(c, .time)
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(id, forKey: .id)
        try c.encode(at, forKey: .at)
        try c.encode(kind, forKey: .kind)
        try c.encode(text, forKey: .text)
        try c.encode(extra, forKey: .extra)
        try c.encode(segment, forKey: .segment)
        try RFC3339.encode(time, &c, .time)
    }
}

/// `proto.ChatEntries`: the answer to an open, a resume or an older page, and each batch that
/// follows. `replace`: the entries take the window's place. `older`: they go before it. `more`:
/// older entries exist. A `code` ends the chat.
public struct ChatEntries: Codable, Equatable, Sendable {
    public var stream: String
    public var entries: [ChatEntry]
    public var more: Bool
    public var replace: Bool
    public var older: Bool
    public var code: String
    public var err: String

    public init(
        stream: String = "", entries: [ChatEntry] = [], more: Bool = false, replace: Bool = false,
        older: Bool = false, code: String = "", err: String = ""
    ) {
        self.stream = stream
        self.entries = entries
        self.more = more
        self.replace = replace
        self.older = older
        self.code = code
        self.err = err
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        stream = try c.decodeIfPresent(String.self, forKey: .stream) ?? ""
        entries = try c.decodeIfPresent([ChatEntry].self, forKey: .entries) ?? []
        more = try c.decodeIfPresent(Bool.self, forKey: .more) ?? false
        replace = try c.decodeIfPresent(Bool.self, forKey: .replace) ?? false
        older = try c.decodeIfPresent(Bool.self, forKey: .older) ?? false
        code = try c.decodeIfPresent(String.self, forKey: .code) ?? ""
        err = try c.decodeIfPresent(String.self, forKey: .err) ?? ""
    }
}
