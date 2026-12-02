import Foundation

/// What a host sends a phone (`proto.PhoneState`): its sessions, chains and meters, with no
/// folder path, process, container or git report. Fields the host leaves out read as empty.
public struct PhoneState: Codable, Equatable, Sendable {
    /// The host's gate opens a session by its id (`matchblox console --open <id>`). A host from
    /// before it opens only numbers.
    public var opensByID: Bool
    public var host: String
    public var at: Date?
    public var sessions: [PhoneSession]
    public var chains: [PhoneChain]
    public var meters: [PhoneMeter]

    public init(
        opensByID: Bool = false, host: String, at: Date? = nil, sessions: [PhoneSession] = [], chains: [PhoneChain] = [],
        meters: [PhoneMeter] = []
    ) {
        self.opensByID = opensByID
        self.host = host
        self.at = at
        self.sessions = sessions
        self.chains = chains
        self.meters = meters
    }

    enum CodingKeys: String, CodingKey {
        case opensByID = "opens_by_id", host, at, sessions, chains, meters
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        opensByID = try c.decodeIfPresent(Bool.self, forKey: .opensByID) ?? false
        host = try c.decodeIfPresent(String.self, forKey: .host) ?? ""
        at = try RFC3339.decode(c, .at)
        sessions = try c.decodeIfPresent([PhoneSession].self, forKey: .sessions) ?? []
        chains = try c.decodeIfPresent([PhoneChain].self, forKey: .chains) ?? []
        meters = try c.decodeIfPresent([PhoneMeter].self, forKey: .meters) ?? []
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(opensByID, forKey: .opensByID)
        try c.encode(host, forKey: .host)
        try RFC3339.encode(at, &c, .at)
        try c.encode(sessions, forKey: .sessions)
        try c.encode(chains, forKey: .chains)
        try c.encode(meters, forKey: .meters)
    }

    public static func decode(_ data: Data) throws -> PhoneState {
        try JSONDecoder().decode(PhoneState.self, from: data)
    }

    /// Several hosts' states, as `testdata/phone/demo.json` holds them.
    public static func decodeList(_ data: Data) throws -> [PhoneState] {
        try JSONDecoder().decode([PhoneState].self, from: data)
    }
}

/// One session: a card, or a line of Other sessions. `word` is the console's state word
/// (`busy`, `idle`, `held`, `out`, `failed`, `retry`); `turnEnd` is set when it is not busy.
public struct PhoneSession: Codable, Equatable, Sendable {
    /// The host's name for the agent's process, for as long as it runs.
    public var id: String
    public var number: Int?
    public var pane: String
    public var name: String
    public var agent: String
    public var host: String
    public var repo: String
    public var chain: String?
    public var word: String
    public var busy: Bool
    public var permits: Bool
    public var ask: PhoneAsk?
    public var said: [String]
    public var statusAt: Date?
    public var turnEnd: Date?

    public init(
        id: String = "", number: Int? = nil, pane: String, name: String, agent: String = "", host: String, repo: String = "",
        chain: String? = nil, word: String, busy: Bool = false, permits: Bool = false, ask: PhoneAsk? = nil,
        said: [String] = [], statusAt: Date? = nil, turnEnd: Date? = nil
    ) {
        self.id = id
        self.number = number
        self.pane = pane
        self.name = name
        self.agent = agent
        self.host = host
        self.repo = repo
        self.chain = chain
        self.word = word
        self.busy = busy
        self.permits = permits
        self.ask = ask
        self.said = said
        self.statusAt = statusAt
        self.turnEnd = turnEnd
    }

    /// The session among its host's: its pane, or its id for an agent outside tmux, which has no
    /// pane, and past 9 no number either.
    public var key: String {
        pane.isEmpty ? "#" + id : pane
    }

    enum CodingKeys: String, CodingKey {
        case id, number, pane, name, agent, host, repo, chain, word, busy, permits, ask, said
        case statusAt = "status_at"
        case turnEnd = "turn_end"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        number = try c.decodeIfPresent(Int.self, forKey: .number)
        pane = try c.decodeIfPresent(String.self, forKey: .pane) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        agent = try c.decodeIfPresent(String.self, forKey: .agent) ?? ""
        host = try c.decodeIfPresent(String.self, forKey: .host) ?? ""
        repo = try c.decodeIfPresent(String.self, forKey: .repo) ?? ""
        let chain = try c.decodeIfPresent(String.self, forKey: .chain) ?? ""
        self.chain = chain.isEmpty ? nil : chain
        word = try c.decodeIfPresent(String.self, forKey: .word) ?? ""
        busy = try c.decodeIfPresent(Bool.self, forKey: .busy) ?? false
        permits = try c.decodeIfPresent(Bool.self, forKey: .permits) ?? false
        ask = try c.decodeIfPresent(PhoneAsk.self, forKey: .ask)
        said = try c.decodeIfPresent([String].self, forKey: .said) ?? []
        statusAt = try RFC3339.decode(c, .statusAt)
        turnEnd = try RFC3339.decode(c, .turnEnd)
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(id, forKey: .id)
        try c.encodeIfPresent(number, forKey: .number)
        try c.encode(pane, forKey: .pane)
        try c.encode(name, forKey: .name)
        try c.encode(agent, forKey: .agent)
        try c.encode(host, forKey: .host)
        try c.encode(repo, forKey: .repo)
        try c.encodeIfPresent(chain, forKey: .chain)
        try c.encode(word, forKey: .word)
        try c.encode(busy, forKey: .busy)
        if permits { try c.encode(permits, forKey: .permits) }
        try c.encodeIfPresent(ask, forKey: .ask)
        if !said.isEmpty { try c.encode(said, forKey: .said) }
        try RFC3339.encode(statusAt, &c, .statusAt)
        try RFC3339.encode(turnEnd, &c, .turnEnd)
    }
}

/// A call of the question tool that waits for its answer (`said.Ask`).
public struct PhoneAsk: Codable, Equatable, Sendable {
    public var id: String
    public var questions: [PhoneQuestion]

    public init(id: String, questions: [PhoneQuestion]) {
        self.id = id
        self.questions = questions
    }

    enum CodingKeys: String, CodingKey {
        case id, questions
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        questions = try c.decodeIfPresent([PhoneQuestion].self, forKey: .questions) ?? []
    }
}

public struct PhoneQuestion: Codable, Equatable, Sendable {
    public var question: String
    public var header: String?
    public var options: [PhoneOption]
    public var multiSelect: Bool

    public init(question: String, header: String? = nil, options: [PhoneOption], multiSelect: Bool = false) {
        self.question = question
        self.header = header
        self.options = options
        self.multiSelect = multiSelect
    }

    enum CodingKeys: String, CodingKey {
        case question, header, options, multiSelect
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        question = try c.decodeIfPresent(String.self, forKey: .question) ?? ""
        header = try c.decodeIfPresent(String.self, forKey: .header)
        options = try c.decodeIfPresent([PhoneOption].self, forKey: .options) ?? []
        multiSelect = try c.decodeIfPresent(Bool.self, forKey: .multiSelect) ?? false
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(question, forKey: .question)
        try c.encodeIfPresent(header, forKey: .header)
        try c.encode(options, forKey: .options)
        if multiSelect { try c.encode(multiSelect, forKey: .multiSelect) }
    }
}

public struct PhoneOption: Codable, Equatable, Sendable {
    public var label: String
    public var description: String?

    public init(label: String, description: String? = nil) {
        self.label = label
        self.description = description
    }
}

public struct PhoneChain: Codable, Equatable, Sendable {
    public var name: String
    public var count: Int

    public init(name: String, count: Int) {
        self.name = name
        self.count = count
    }
}

/// One window of one account's plan limits.
public struct PhoneMeter: Codable, Equatable, Sendable {
    public var account: String
    public var window: String
    public var percent: Double
    public var resets: Date?

    public init(account: String, window: String, percent: Double, resets: Date? = nil) {
        self.account = account
        self.window = window
        self.percent = percent
        self.resets = resets
    }

    enum CodingKeys: String, CodingKey {
        case account, window, percent, resets
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        account = try c.decodeIfPresent(String.self, forKey: .account) ?? ""
        window = try c.decodeIfPresent(String.self, forKey: .window) ?? ""
        percent = try c.decodeIfPresent(Double.self, forKey: .percent) ?? 0
        resets = try RFC3339.decode(c, .resets)
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(account, forKey: .account)
        try c.encode(window, forKey: .window)
        try c.encode(percent, forKey: .percent)
        try RFC3339.encode(resets, &c, .resets)
    }
}
