import Foundation

/// JSON as Go writes it: RFC 3339 times with `Z` (with or without a fraction).
/// The island's types read and write their dates as RFC 3339 themselves, so any decoder
/// works, ActivityKit's plain one included; these stay for the other types and tests.
public enum IslandJSON {
    public static var decoder: JSONDecoder {
        let d = JSONDecoder()
        d.dateDecodingStrategy = .custom { decoder in
            let s = try decoder.singleValueContainer().decode(String.self)
            if let date = RFC3339.date(s) { return date }
            throw DecodingError.dataCorrupted(.init(codingPath: decoder.codingPath, debugDescription: "not RFC 3339: \(s)"))
        }
        return d
    }

    public static var encoder: JSONEncoder {
        let e = JSONEncoder()
        e.dateEncodingStrategy = .custom { date, encoder in
            var c = encoder.singleValueContainer()
            try c.encode(RFC3339.string(date))
        }
        e.outputFormatting = [.sortedKeys]
        return e
    }
}

/// RFC 3339 dates read and written by hand, whatever date strategy a coder has.
enum RFC3339 {
    static func date(_ s: String) -> Date? {
        let plain = ISO8601DateFormatter()
        let frac = ISO8601DateFormatter()
        frac.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return plain.date(from: s) ?? frac.date(from: s)
    }

    /// As Go writes a time: whole seconds without a fraction, else with one.
    static func string(_ d: Date) -> String {
        let f = ISO8601DateFormatter()
        if d.timeIntervalSince1970.rounded(.down) != d.timeIntervalSince1970 {
            f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        }
        return f.string(from: d)
    }

    /// An RFC 3339 string, or a number of seconds since 1970.
    static func decode<K: CodingKey>(_ c: KeyedDecodingContainer<K>, _ key: K) throws -> Date? {
        guard c.contains(key), try !c.decodeNil(forKey: key) else { return nil }
        if let s = try? c.decode(String.self, forKey: key) {
            guard let d = date(s) else {
                throw DecodingError.dataCorruptedError(forKey: key, in: c, debugDescription: "not RFC 3339: \(s)")
            }
            return d
        }
        return Date(timeIntervalSince1970: try c.decode(Double.self, forKey: key))
    }

    static func encode<K: CodingKey>(_ d: Date?, _ c: inout KeyedEncodingContainer<K>, _ key: K) throws {
        guard let d else { return }
        try c.encode(string(d), forKey: key)
    }
}

/// What the Live Activity shows; mirrors Go push.ContentState.
public struct IslandState: Codable, Hashable, Sendable {
    public struct Top: Codable, Hashable, Sendable {
        public var n: Int
        public var state: String  // burns, waits, done, out or quiet
        public var pct: Int
        public var out: Date?
        /// The session's phone id; an older host sends none.
        public var id: String?
        /// The tag of the machine the desk lists it on (`IslandNames.machine`); "" for the desk's
        /// own, and from an older desk.
        public var host = ""
        /// It asks (a drawn menu, a permit or a question): a tap opens its answer sheet.
        public var asks = false

        public init(n: Int, state: String, pct: Int, out: Date? = nil, id: String? = nil, host: String = "", asks: Bool = false) {
            self.n = n; self.state = state; self.pct = pct; self.out = out; self.id = id
            self.host = host; self.asks = asks
        }

        enum CodingKeys: String, CodingKey { case n, state, pct, out, id, host, asks }

        public init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            n = try c.decode(Int.self, forKey: .n)
            state = try c.decode(String.self, forKey: .state)
            pct = try c.decode(Int.self, forKey: .pct)
            out = try RFC3339.decode(c, .out)
            id = try c.decodeIfPresent(String.self, forKey: .id)
            host = try c.decodeIfPresent(String.self, forKey: .host) ?? ""
            asks = try c.decodeIfPresent(Bool.self, forKey: .asks) ?? false
        }

        public func encode(to encoder: Encoder) throws {
            var c = encoder.container(keyedBy: CodingKeys.self)
            try c.encode(n, forKey: .n)
            try c.encode(state, forKey: .state)
            try c.encode(pct, forKey: .pct)
            try RFC3339.encode(out, &c, .out)
            try c.encodeIfPresent(id, forKey: .id)
            if !host.isEmpty { try c.encode(host, forKey: .host) }
            if asks { try c.encode(asks, forKey: .asks) }
        }
    }

    /// A session that waits for the person: `command`, `question` or `done`.
    public struct Need: Codable, Hashable, Sendable {
        public var n: Int
        public var kind: String
        public var id: String?
        /// The tag of the machine the desk lists it on (`IslandNames.machine`); "" for the desk's
        /// own, and from an older desk.
        public var host = ""

        public init(n: Int, kind: String, id: String? = nil, host: String = "") {
            self.n = n; self.kind = kind; self.id = id; self.host = host
        }

        enum CodingKeys: String, CodingKey { case n, kind, id, host }

        public init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            n = try c.decode(Int.self, forKey: .n)
            kind = try c.decode(String.self, forKey: .kind)
            id = try c.decodeIfPresent(String.self, forKey: .id)
            host = try c.decodeIfPresent(String.self, forKey: .host) ?? ""
        }

        public func encode(to encoder: Encoder) throws {
            var c = encoder.container(keyedBy: CodingKeys.self)
            try c.encode(n, forKey: .n)
            try c.encode(kind, forKey: .kind)
            try c.encodeIfPresent(id, forKey: .id)
            if !host.isEmpty { try c.encode(host, forKey: .host) }
        }
    }

    public var host: String
    public var burn: Int
    public var wait: Int
    public var waitAt: Date?  // when the newest wait began
    public var top: Top?
    public var accounts: [AccountUse]
    public var moreAccounts = 0
    public var stoker: Bool
    /// The sessions that need the person, at most 3, and how many there are in all.
    public var needs: [Need] = []
    public var need = 0
    /// Every session of the desk's list in its order, one letter each (`IslandLook.Dot`), at
    /// most 24 with every wait among them; `more` counts the rest. An older desk sends none.
    public var dots = ""
    public var more = 0
    /// When the first session a limit stopped comes back.
    public var back: Date?

    enum CodingKeys: String, CodingKey {
        case host, burn, wait, top, accounts, stoker, needs, need, dots, more, back
        case moreAccounts = "more_accounts"
        case waitAt = "wait_at"
    }

    public init(host: String, burn: Int, wait: Int, waitAt: Date? = nil, top: Top?, accounts: [AccountUse], stoker: Bool) {
        self.host = host; self.burn = burn; self.wait = wait; self.waitAt = waitAt
        self.top = top; self.accounts = accounts; self.stoker = stoker
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        host = try c.decode(String.self, forKey: .host)
        burn = try c.decode(Int.self, forKey: .burn)
        wait = try c.decode(Int.self, forKey: .wait)
        waitAt = try RFC3339.decode(c, .waitAt)
        top = try c.decodeIfPresent(Top.self, forKey: .top)
        accounts = try c.decodeIfPresent([AccountUse].self, forKey: .accounts) ?? []
        moreAccounts = try c.decodeIfPresent(Int.self, forKey: .moreAccounts) ?? 0
        stoker = try c.decode(Bool.self, forKey: .stoker)
        needs = try c.decodeIfPresent([Need].self, forKey: .needs) ?? []
        need = try c.decodeIfPresent(Int.self, forKey: .need) ?? 0
        dots = try c.decodeIfPresent(String.self, forKey: .dots) ?? ""
        more = try c.decodeIfPresent(Int.self, forKey: .more) ?? 0
        back = try RFC3339.decode(c, .back)
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(host, forKey: .host)
        try c.encode(burn, forKey: .burn)
        try c.encode(wait, forKey: .wait)
        try RFC3339.encode(waitAt, &c, .waitAt)
        try c.encodeIfPresent(top, forKey: .top)
        try c.encode(accounts, forKey: .accounts)
        if moreAccounts > 0 { try c.encode(moreAccounts, forKey: .moreAccounts) }
        try c.encode(stoker, forKey: .stoker)
        if !needs.isEmpty { try c.encode(needs, forKey: .needs) }
        if need > 0 { try c.encode(need, forKey: .need) }
        if !dots.isEmpty { try c.encode(dots, forKey: .dots) }
        if more > 0 { try c.encode(more, forKey: .more) }
        try RFC3339.encode(back, &c, .back)
    }
}

public struct AccountUse: Codable, Hashable, Sendable {
    public var n: Int
    public var windows: [WindowUse]
    public var lasts: Bool
    public var runsOut: Date?
    /// No session works for this account now: it does not lead the glance.
    public var idle: Bool

    public init(n: Int, windows: [WindowUse], lasts: Bool, runsOut: Date? = nil, idle: Bool = false) {
        self.n = n; self.windows = windows; self.lasts = lasts; self.runsOut = runsOut; self.idle = idle
    }

    enum CodingKeys: String, CodingKey {
        case n, windows, lasts, idle
        case runsOut = "runs_out"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        n = try c.decode(Int.self, forKey: .n)
        windows = try c.decodeIfPresent([WindowUse].self, forKey: .windows) ?? []
        lasts = try c.decode(Bool.self, forKey: .lasts)
        runsOut = try RFC3339.decode(c, .runsOut)
        idle = try c.decodeIfPresent(Bool.self, forKey: .idle) ?? false
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(n, forKey: .n)
        try c.encode(windows, forKey: .windows)
        try c.encode(lasts, forKey: .lasts)
        try RFC3339.encode(runsOut, &c, .runsOut)
        if idle { try c.encode(idle, forKey: .idle) }
    }
}

public struct WindowUse: Codable, Hashable, Sendable {
    public var name: String  // a short window duration such as 5h, wk or mo
    public var pct: Int
    public var resets: Date?
    /// At 100 % while a session of the account still works: it stops nothing.
    public var spent = false

    public init(name: String, pct: Int, resets: Date? = nil) {
        self.name = name; self.pct = pct; self.resets = resets
    }

    enum CodingKeys: String, CodingKey { case name, pct, resets, spent }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decode(String.self, forKey: .name)
        pct = try c.decode(Int.self, forKey: .pct)
        resets = try RFC3339.decode(c, .resets)
        spent = try c.decodeIfPresent(Bool.self, forKey: .spent) ?? false
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(name, forKey: .name)
        try c.encode(pct, forKey: .pct)
        try RFC3339.encode(resets, &c, .resets)
        if spent { try c.encode(spent, forKey: .spent) }
    }
}

/// The buzz event; mirrors Go push.Buzz. `sealed` is enc (32) followed by the ciphertext; the
/// machine of a wait a desk relays is named only in there.
public struct BuzzEvent: Codable, Hashable, Sendable {
    public var host: String
    public var n: Int
    public var id: String?
    public var sealed: Data
    /// The Host8 of the desk that relays the wait; nil for the machine's own.
    public var via: String?

    public init(host: String, n: Int, id: String? = nil, sealed: Data, via: String? = nil) {
        self.host = host; self.n = n; self.id = id; self.sealed = sealed; self.via = via
    }

    /// A desk relays this wait.
    public var relayed: Bool { !(via ?? "").isEmpty }

    /// The Host8 of the paired computer an answer and a tap go to: the desk that relays the
    /// wait, else the machine itself.
    public var target: String { relayed ? via ?? host : host }
}

public struct IslandReg: Codable, Hashable, Sendable {
    public var startToken: String
    public var channel: String
    /// At this open the phone has no island of this host: the host starts one at once.
    public var ended = false

    public init(startToken: String, channel: String) {
        self.startToken = startToken; self.channel = channel
    }

    enum CodingKeys: String, CodingKey {
        case startToken = "start_token"
        case channel
        case ended
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        startToken = try c.decode(String.self, forKey: .startToken)
        channel = try c.decode(String.self, forKey: .channel)
        ended = try c.decodeIfPresent(Bool.self, forKey: .ended) ?? false
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(startToken, forKey: .startToken)
        try c.encode(channel, forKey: .channel)
        if ended { try c.encode(ended, forKey: .ended) }
    }
}

public struct RegisterRequest: Codable, Hashable, Sendable {
    public var deviceToken: String
    public var grants: [String: String]
    public var notifyKey: Data
    public var buzz: Bool
    /// The app answers a menu from the notification, so an approval's buzz seals the answer too.
    public var answers: Bool
    public var island: IslandReg?
    /// What the app shows beyond a wait, as its hello says: `review` gets a review's buzz.
    public var reads: [String]

    public init(
        deviceToken: String, grants: [String: String], notifyKey: Data, buzz: Bool, answers: Bool = false,
        island: IslandReg? = nil, reads: [String] = ["review", "preview"]
    ) {
        self.deviceToken = deviceToken; self.grants = grants; self.notifyKey = notifyKey
        self.buzz = buzz; self.answers = answers; self.island = island; self.reads = reads
    }

    enum CodingKeys: String, CodingKey {
        case deviceToken = "device_token"
        case grants
        case notifyKey = "notify_key"
        case buzz, answers, island, reads
    }

    /// A request with no `answers` is from an app that cannot answer.
    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        deviceToken = try c.decode(String.self, forKey: .deviceToken)
        grants = try c.decode([String: String].self, forKey: .grants)
        notifyKey = try c.decode(Data.self, forKey: .notifyKey)
        buzz = try c.decode(Bool.self, forKey: .buzz)
        answers = try c.decodeIfPresent(Bool.self, forKey: .answers) ?? false
        island = try c.decodeIfPresent(IslandReg.self, forKey: .island)
        reads = try c.decodeIfPresent([String].self, forKey: .reads) ?? []
    }
}

/// Go marshals `map[int]string` with string keys; Swift would write an array.
func decodeIntKeyed<K: CodingKey>(_ c: KeyedDecodingContainer<K>, _ key: K) throws -> [Int: String] {
    guard let raw = try c.decodeIfPresent([String: String].self, forKey: key) else { return [:] }
    var out: [Int: String] = [:]
    for (k, v) in raw {
        guard let n = Int(k) else {
            throw DecodingError.dataCorruptedError(forKey: key, in: c, debugDescription: "key \(k) is not a number")
        }
        out[n] = v
    }
    return out
}

func stringKeyed(_ m: [Int: String]) -> [String: String] {
    Dictionary(uniqueKeysWithValues: m.map { (String($0.key), $0.value) })
}

public struct RegisterReply: Codable, Hashable, Sendable {
    public var ok: Bool
    public var error: String?
    public var sessions: [Int: String]
    public var accounts: [Int: String]
    /// Each other machine of the desk by the tag the island and a buzz name it by; an older desk
    /// sends none.
    public var machines: [String: String]

    public init(ok: Bool, error: String? = nil, sessions: [Int: String] = [:], accounts: [Int: String] = [:], machines: [String: String] = [:]) {
        self.ok = ok; self.error = error; self.sessions = sessions; self.accounts = accounts; self.machines = machines
    }

    enum CodingKeys: String, CodingKey { case ok, error, sessions, accounts, machines }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        ok = try c.decode(Bool.self, forKey: .ok)
        error = try c.decodeIfPresent(String.self, forKey: .error)
        sessions = try decodeIntKeyed(c, CodingKeys.sessions)
        accounts = try decodeIntKeyed(c, CodingKeys.accounts)
        machines = try c.decodeIfPresent([String: String].self, forKey: .machines) ?? [:]
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(ok, forKey: .ok)
        try c.encodeIfPresent(error, forKey: .error)
        try c.encode(stringKeyed(sessions), forKey: .sessions)
        try c.encode(stringKeyed(accounts), forKey: .accounts)
        if !machines.isEmpty { try c.encode(machines, forKey: .machines) }
    }
}

/// The first 8 hex characters of the SHA-256 in "SHA256:<base64>", lowercase; "" if it is not one.
public func host8(_ fingerprint: String) -> String {
    guard fingerprint.hasPrefix("SHA256:") else { return "" }
    var b64 = String(fingerprint.dropFirst("SHA256:".count))
    while b64.hasSuffix("=") { b64.removeLast() }
    while b64.count % 4 != 0 { b64 += "=" }
    guard let sum = Data(base64Encoded: b64), sum.count >= 4 else { return "" }
    return sum.prefix(4).map { String(format: "%02x", $0) }.joined()
}
