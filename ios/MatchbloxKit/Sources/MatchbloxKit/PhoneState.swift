import Foundation

/// What a host sends a phone (`proto.PhoneState`): its sessions, chains and meters, with no
/// folder path, process, container or git report. Fields the host leaves out read as empty.
/// A desk that sends its list (`list` in its hello) sends every machine's rows in its own
/// order, and `hosts` names each machine.
public struct PhoneState: Codable, Equatable, Sendable {
    public var host: String
    public var at: Date?
    public var sessions: [PhoneSession]
    public var chains: [PhoneChain]
    /// The paired machine's limits.
    public var meters: [PhoneMeter]
    /// The paired machine first, then each machine of its hosts file.
    public var hosts: [PhoneHost]

    public init(
        host: String, at: Date? = nil, sessions: [PhoneSession] = [], chains: [PhoneChain] = [], meters: [PhoneMeter] = [],
        hosts: [PhoneHost] = []
    ) {
        self.host = host
        self.at = at
        self.sessions = sessions
        self.chains = chains
        self.meters = meters
        self.hosts = hosts
    }

    enum CodingKeys: String, CodingKey {
        case host, at, sessions, chains, meters, hosts
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        host = try c.decodeIfPresent(String.self, forKey: .host) ?? ""
        at = try RFC3339.decode(c, .at)
        sessions = try c.decodeIfPresent([PhoneSession].self, forKey: .sessions) ?? []
        chains = try c.decodeIfPresent([PhoneChain].self, forKey: .chains) ?? []
        meters = try c.decodeIfPresent([PhoneMeter].self, forKey: .meters) ?? []
        hosts = try c.decodeIfPresent([PhoneHost].self, forKey: .hosts) ?? []
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(host, forKey: .host)
        try RFC3339.encode(at, &c, .at)
        try c.encode(sessions, forKey: .sessions)
        try c.encode(chains, forKey: .chains)
        try c.encode(meters, forKey: .meters)
        if !hosts.isEmpty { try c.encode(hosts, forKey: .hosts) }
    }

    public static func decode(_ data: Data) throws -> PhoneState {
        try JSONDecoder().decode(PhoneState.self, from: data)
    }

    /// A list of states, as `testdata/phone/demo.json` holds them: one, the desk's.
    public static func decodeList(_ data: Data) throws -> [PhoneState] {
        try JSONDecoder().decode([PhoneState].self, from: data)
    }
}

/// A row's place in SHIP (`proto.PhoneShip`), and the pull request that merges next. `n` is the
/// desk's number from the top; the list draws its own, of the rows it shows.
public struct PhoneShip: Codable, Equatable, Sendable {
    public var n: Int
    public var number: Int
    public var word: String
    /// The session's open pull requests.
    public var open: Int
    /// It can merge.
    public var can: Bool
    /// The first of its repository that can.
    public var first: Bool
    /// The person's own place in SHIP, higher first; 0: none.
    public var place: Double
    /// When GitHub was read, set when that is too long ago to merge on.
    public var old: Date?

    public init(n: Int = 0, number: Int, word: String, open: Int = 1, can: Bool = false, first: Bool = false, place: Double = 0, old: Date? = nil) {
        self.n = n
        self.number = number
        self.word = word
        self.open = open
        self.can = can
        self.first = first
        self.place = place
        self.old = old
    }

    enum CodingKeys: String, CodingKey { case n, number, word, open, can, first, place, old }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        n = try c.decodeIfPresent(Int.self, forKey: .n) ?? 0
        number = try c.decodeIfPresent(Int.self, forKey: .number) ?? 0
        word = try c.decodeIfPresent(String.self, forKey: .word) ?? ""
        open = try c.decodeIfPresent(Int.self, forKey: .open) ?? 0
        can = try c.decodeIfPresent(Bool.self, forKey: .can) ?? false
        first = try c.decodeIfPresent(Bool.self, forKey: .first) ?? false
        place = try c.decodeIfPresent(Double.self, forKey: .place) ?? 0
        old = try RFC3339.decode(c, .old)
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(n, forKey: .n)
        try c.encode(number, forKey: .number)
        try c.encode(word, forKey: .word)
        try c.encode(open, forKey: .open)
        if can { try c.encode(can, forKey: .can) }
        if first { try c.encode(first, forKey: .first) }
        if place != 0 { try c.encode(place, forKey: .place) }
        if let old { try RFC3339.encode(old, &c, .old) }
    }

    /// `#214 merge?`; `#205 ci 14/30 · 1 of 5` when more are open.
    public var line: String {
        "#\(number) \(word)" + (open > 1 ? " · 1 of \(open)" : "")
    }

    /// What VoiceOver says of the row at place `n`: `1 in SHIP, #214, can merge`.
    public func spoken(at n: Int) -> String {
        "\(n) in SHIP, #\(number), " + (can ? "can merge" : word) + (open > 1 ? ", \(open) open" : "")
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
    /// The desk's group of the row (`NEEDS YOU`, `WORKING`, `QUIET`, `HELD`); empty from an
    /// older desk.
    public var group: String
    /// The agent shows a menu, asks a permission or asks a question: a tap answers it.
    public var asks: Bool
    /// A chain head with no pane: nothing opens.
    public var headless: Bool
    /// When a snooze lifts by itself.
    public var heldUntil: Date?
    /// The row's island dot, as the desk names it (`IslandLook.Dot`); empty from an older desk.
    public var dot: String
    /// The id of the session's chain on its host: the block it is drawn in, else the chain its
    /// tag names. Empty from an older desk.
    public var chainID: String
    /// Drawn in its chain's block; false for a held member, a lone member, or a head with no block.
    public var inBlock: Bool
    /// The chain's head row: its stoker's agent.
    public var head: Bool
    /// The person's own place for the session, higher first; 0: not placed.
    public var place: Double = 0
    /// The row's place in SHIP; nil in another group, or from an older desk.
    public var ship: PhoneShip?
    /// The session's view, as its machine keeps it: `chat` or `terminal`; empty for an agent
    /// with no chat, or from a machine older than the chat.
    public var view = ""
    /// What the agent asks the person now, in its own words; nil while it asks nothing, or from a
    /// machine older than the chat's prompts.
    public var prompt: PhonePrompt?
    /// The agent's permission mode, by its transcript name (`default`, `acceptEdits`, `plan`,
    /// `auto`, `bypassPermissions`); empty for an agent with none, as Codex, or from an older
    /// machine.
    public var mode = ""
    /// The mode a pick made while the agent works switches to when its turn ends; empty when
    /// none waits, or from an older machine.
    public var next = ""
    /// Why the last switch that waited for the turn's end did not run, in the service's words.
    public var modeFailed = ""
    /// The pane's hand off while it lives. The row has the record's id then, and keeps it when
    /// the agent in the pane changes. Nil with no hand off, or from an older machine.
    public var handoff: HandoffRecord?
    /// How full the agent's context is, 0 to 100. Nil when the machine does not know it, when
    /// no turn ran since the start or a clear, and from a machine older than the chat by turn.
    public var contextPct: Double?

    /// The context level in whole percent. Nil when the host names none, and for a number
    /// outside 0 to 100: `Int(_:)` traps on a number it cannot hold.
    public var contextPercent: Int? {
        guard let contextPct, contextPct >= 0, contextPct <= 100 else { return nil }
        return Int(contextPct.rounded())
    }
    /// The linked computer's own session, as `PhoneLinks.claim` found it: not on the wire.
    public var own = false

    public init(
        id: String = "", number: Int? = nil, pane: String, name: String, agent: String = "", host: String, repo: String = "",
        chain: String? = nil, word: String, busy: Bool = false, permits: Bool = false, ask: PhoneAsk? = nil,
        said: [String] = [], statusAt: Date? = nil, turnEnd: Date? = nil,
        group: String = "", asks: Bool = false, headless: Bool = false, heldUntil: Date? = nil, dot: String = "",
        chainID: String = "", inBlock: Bool = false, head: Bool = false, prompt: PhonePrompt? = nil,
        handoff: HandoffRecord? = nil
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
        self.group = group
        self.asks = asks
        self.headless = headless
        self.heldUntil = heldUntil
        self.dot = dot
        self.chainID = chainID
        self.inBlock = inBlock
        self.head = head
        self.prompt = prompt
        self.handoff = handoff
    }

    /// The session among its host's: its pane, or its id for an agent outside tmux, which has no
    /// pane, and past 9 no number either.
    public var key: String {
        pane.isEmpty ? "#" + id : pane
    }

    /// The machine an answer names: none for the linked computer's own session, which it types
    /// itself; else the machine the desk relays it to.
    public var answerHost: String {
        own ? "" : host
    }

    /// The session among every session one link brings: a machine the desk lists may share the
    /// link's name.
    public var linkKey: String {
        (own ? "own " : "via ") + host + " " + key
    }

    enum CodingKeys: String, CodingKey {
        case id, number, pane, name, agent, host, repo, chain, word, busy, permits, ask, said, group, asks, headless, dot
        case statusAt = "status_at"
        case turnEnd = "turn_end"
        case heldUntil = "held_until"
        case chainID = "chain_id"
        case inBlock = "in_block"
        case head, place, ship, view, prompt, mode, next
        case modeFailed = "mode_failed"
        case handoff
        case contextPct = "context_pct"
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
        group = try c.decodeIfPresent(String.self, forKey: .group) ?? ""
        asks = try c.decodeIfPresent(Bool.self, forKey: .asks) ?? false
        headless = try c.decodeIfPresent(Bool.self, forKey: .headless) ?? false
        heldUntil = try RFC3339.decode(c, .heldUntil)
        dot = try c.decodeIfPresent(String.self, forKey: .dot) ?? ""
        chainID = try c.decodeIfPresent(String.self, forKey: .chainID) ?? ""
        inBlock = try c.decodeIfPresent(Bool.self, forKey: .inBlock) ?? false
        head = try c.decodeIfPresent(Bool.self, forKey: .head) ?? false
        place = try c.decodeIfPresent(Double.self, forKey: .place) ?? 0
        ship = try c.decodeIfPresent(PhoneShip.self, forKey: .ship)
        view = try c.decodeIfPresent(String.self, forKey: .view) ?? ""
        prompt = try c.decodeIfPresent(PhonePrompt.self, forKey: .prompt)
        mode = try c.decodeIfPresent(String.self, forKey: .mode) ?? ""
        next = try c.decodeIfPresent(String.self, forKey: .next) ?? ""
        modeFailed = try c.decodeIfPresent(String.self, forKey: .modeFailed) ?? ""
        handoff = try c.decodeIfPresent(HandoffRecord.self, forKey: .handoff)
        contextPct = try c.decodeIfPresent(Double.self, forKey: .contextPct)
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
        if !group.isEmpty { try c.encode(group, forKey: .group) }
        if asks { try c.encode(asks, forKey: .asks) }
        if headless { try c.encode(headless, forKey: .headless) }
        try RFC3339.encode(heldUntil, &c, .heldUntil)
        if !dot.isEmpty { try c.encode(dot, forKey: .dot) }
        if !chainID.isEmpty { try c.encode(chainID, forKey: .chainID) }
        if inBlock { try c.encode(inBlock, forKey: .inBlock) }
        if head { try c.encode(head, forKey: .head) }
        if place != 0 { try c.encode(place, forKey: .place) }
        try c.encodeIfPresent(ship, forKey: .ship)
        if !view.isEmpty { try c.encode(view, forKey: .view) }
        try c.encodeIfPresent(prompt, forKey: .prompt)
        if !mode.isEmpty { try c.encode(mode, forKey: .mode) }
        if !next.isEmpty { try c.encode(next, forKey: .next) }
        if !modeFailed.isEmpty { try c.encode(modeFailed, forKey: .modeFailed) }
        try c.encodeIfPresent(handoff, forKey: .handoff)
        try c.encodeIfPresent(contextPct, forKey: .contextPct)
    }
}

/// One end of a hand off: an agent on an account (`state.HandoffEnd`).
public struct HandoffEnd: Codable, Hashable, Sendable {
    public var agent: String
    public var account: String

    public init(agent: String, account: String) {
        self.agent = agent
        self.account = account
    }

    enum CodingKeys: String, CodingKey {
        case agent, account
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        agent = try c.decodeIfPresent(String.self, forKey: .agent) ?? ""
        account = try c.decodeIfPresent(String.self, forKey: .account) ?? ""
    }
}

/// One pane's hand off (`state.Handoff`): to another agent, or to another account of the same
/// agent. `step` is 0 while it waits for the turn's end, then 1 to 3. Kind `agent`: 1 the task
/// record is written, 2 the old agent stops, 3 the new agent starts. Kind `account`: 1 the old
/// agent stops, 2 the conversation is copied, 3 the agent starts.
public struct HandoffRecord: Codable, Equatable, Sendable {
    /// The kinds of a hand off.
    public static let agentKind = "agent"
    public static let accountKind = "account"

    /// The id the row has while the record lives: 12 hex digits, as a session's.
    public var id: String
    public var pane: String
    /// The session's name.
    public var name: String
    public var from: HandoffEnd
    public var to: HandoffEnd
    public var kind: String
    public var step: Int
    /// Why the hand off failed, in the host's words; empty while it runs.
    public var err: String
    /// The pane's last lines at the failure, at most 6.
    public var lines: [String]
    /// A move that went back: the old agent runs.
    public var back: Bool
    public var at: Date?

    public init(
        id: String, pane: String = "", name: String, from: HandoffEnd, to: HandoffEnd, kind: String, step: Int,
        err: String = "", lines: [String] = [], back: Bool = false, at: Date? = nil
    ) {
        self.id = id
        self.pane = pane
        self.name = name
        self.from = from
        self.to = to
        self.kind = kind
        self.step = step
        self.err = err
        self.lines = lines
        self.back = back
        self.at = at
    }

    enum CodingKeys: String, CodingKey {
        case id, pane, name, from, to, kind, step, err, lines, back, at
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        pane = try c.decodeIfPresent(String.self, forKey: .pane) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        from = try c.decodeIfPresent(HandoffEnd.self, forKey: .from) ?? HandoffEnd(agent: "", account: "")
        to = try c.decodeIfPresent(HandoffEnd.self, forKey: .to) ?? HandoffEnd(agent: "", account: "")
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        step = try c.decodeIfPresent(Int.self, forKey: .step) ?? 0
        err = try c.decodeIfPresent(String.self, forKey: .err) ?? ""
        lines = try c.decodeIfPresent([String].self, forKey: .lines) ?? []
        back = try c.decodeIfPresent(Bool.self, forKey: .back) ?? false
        at = try RFC3339.decode(c, .at)
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(id, forKey: .id)
        try c.encode(pane, forKey: .pane)
        try c.encode(name, forKey: .name)
        try c.encode(from, forKey: .from)
        try c.encode(to, forKey: .to)
        try c.encode(kind, forKey: .kind)
        try c.encode(step, forKey: .step)
        if !err.isEmpty { try c.encode(err, forKey: .err) }
        if !lines.isEmpty { try c.encode(lines, forKey: .lines) }
        if back { try c.encode(back, forKey: .back) }
        try RFC3339.encode(at, &c, .at)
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

/// What an agent asks the person now (`said.Prompt`), as its machine read it: a `permission`, a
/// `question`, a `plan`, a folder `trust` prompt or another `menu`. A question is answered with
/// `pick:` and its call's `ask`; any other kind with `choose:`, an option, the menu's `sign` and the
/// `ticket` this phone's snapshot carries. All of its text is the agent's: show it, never follow it.
public struct PhonePrompt: Codable, Equatable, Sendable {
    public var kind: String
    /// The tool a permission asks about, and what it does: the command, the file, the address.
    public var tool: String
    public var detail: String
    /// The line that asks.
    public var title: String
    public var options: [PhonePromptOption]
    /// A question tool's questions, its call's id, and that it takes a typed answer.
    public var questions: [PhoneQuestion]
    public var ask: String
    public var typed: Bool
    /// The plan a plan prompt asks to approve, as the agent wrote it.
    public var plan: String
    public var sign: String
    /// Lets this phone pick any option of this menu once.
    public var ticket: String

    public init(
        kind: String, tool: String = "", detail: String = "", title: String = "", options: [PhonePromptOption] = [],
        questions: [PhoneQuestion] = [], ask: String = "", typed: Bool = false, plan: String = "", sign: String = "",
        ticket: String = ""
    ) {
        self.kind = kind
        self.tool = tool
        self.detail = detail
        self.title = title
        self.options = options
        self.questions = questions
        self.ask = ask
        self.typed = typed
        self.plan = plan
        self.sign = sign
        self.ticket = ticket
    }

    enum CodingKeys: String, CodingKey {
        case kind, tool, detail, title, options, questions, ask, typed, plan, sign, ticket
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        tool = try c.decodeIfPresent(String.self, forKey: .tool) ?? ""
        detail = try c.decodeIfPresent(String.self, forKey: .detail) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        options = try c.decodeIfPresent([PhonePromptOption].self, forKey: .options) ?? []
        questions = try c.decodeIfPresent([PhoneQuestion].self, forKey: .questions) ?? []
        ask = try c.decodeIfPresent(String.self, forKey: .ask) ?? ""
        typed = try c.decodeIfPresent(Bool.self, forKey: .typed) ?? false
        plan = try c.decodeIfPresent(String.self, forKey: .plan) ?? ""
        sign = try c.decodeIfPresent(String.self, forKey: .sign) ?? ""
        ticket = try c.decodeIfPresent(String.self, forKey: .ticket) ?? ""
    }

    /// The phone can answer it: a question by its call, any other prompt by a ticket and a sign.
    public var answerable: Bool {
        kind == "question"
            ? !ask.isEmpty && !questions.isEmpty
            : !ticket.isEmpty && !sign.isEmpty && !options.isEmpty
    }
}

/// One option of a menu, by its number, in its own words. `typed`: picking it asks for a typed
/// line next. `widens`: it lets the agent run without asking, so it is confirmed first, and the
/// service refuses it without the confirm.
public struct PhonePromptOption: Codable, Equatable, Hashable, Sendable {
    /// What a widening option asks before it goes.
    public static let widenQuestion = "Runs without asking. Send?"

    public var n: Int
    public var text: String
    public var typed: Bool
    public var widens: Bool

    public init(n: Int, text: String, typed: Bool = false, widens: Bool = false) {
        self.n = n
        self.text = text
        self.typed = typed
        self.widens = widens
    }

    enum CodingKeys: String, CodingKey {
        case n, text, typed, widens
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        n = try c.decodeIfPresent(Int.self, forKey: .n) ?? 0
        text = try c.decodeIfPresent(String.self, forKey: .text) ?? ""
        typed = try c.decodeIfPresent(Bool.self, forKey: .typed) ?? false
        widens = try c.decodeIfPresent(Bool.self, forKey: .widens) ?? false
    }
}

/// One machine of the desk's list (`proto.PhoneHost`): its host keys and push id, so a machine
/// also paired directly shows once, whether the desk reaches it now, and its limits.
public struct PhoneHost: Codable, Equatable, Sendable {
    public var name: String
    public var hostKeys: [String]
    public var host8: String
    public var reachable: Bool
    /// Why the desk does not reach it now.
    public var why: String
    public var meters: [PhoneMeter]
    /// The linked computer's own entry, as `PhoneLinks.claim` found it: not on the wire.
    public var own = false
    public var machine: PhoneMachine?

    public init(name: String, hostKeys: [String] = [], host8: String = "", reachable: Bool, why: String = "", meters: [PhoneMeter] = [],
                machine: PhoneMachine? = nil) {
        self.name = name
        self.hostKeys = hostKeys
        self.host8 = host8
        self.reachable = reachable
        self.why = why
        self.meters = meters
        self.machine = machine
    }

    enum CodingKeys: String, CodingKey {
        case name, host8, reachable, why, meters, machine
        case hostKeys = "host_keys"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        hostKeys = try c.decodeIfPresent([String].self, forKey: .hostKeys) ?? []
        host8 = try c.decodeIfPresent(String.self, forKey: .host8) ?? ""
        reachable = try c.decodeIfPresent(Bool.self, forKey: .reachable) ?? false
        why = try c.decodeIfPresent(String.self, forKey: .why) ?? ""
        meters = try c.decodeIfPresent([PhoneMeter].self, forKey: .meters) ?? []
        machine = try c.decodeIfPresent(PhoneMachine.self, forKey: .machine)
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(name, forKey: .name)
        if !hostKeys.isEmpty { try c.encode(hostKeys, forKey: .hostKeys) }
        if !host8.isEmpty { try c.encode(host8, forKey: .host8) }
        try c.encode(reachable, forKey: .reachable)
        if !why.isEmpty { try c.encode(why, forKey: .why) }
        if !meters.isEmpty { try c.encode(meters, forKey: .meters) }
        try c.encodeIfPresent(machine, forKey: .machine)
    }
}

public struct PhoneMachine: Codable, Equatable, Sendable {
    public var load: Double
    public var cores: Int
    public var cpu: Double
    public var memUsed: UInt64
    public var memTotal: UInt64
    public var disk: Double?

    enum CodingKeys: String, CodingKey {
        case load, cores, cpu, disk
        case memUsed = "mem_used"
        case memTotal = "mem_total"
    }
}

/// A chain the desk draws as one block (`proto.PhoneChain`). An older desk sends only the name
/// and the count.
public struct PhoneChain: Codable, Equatable, Sendable {
    public var name: String
    /// The block's listed members that are not held.
    public var count: Int
    /// The chain's id on its host: ids repeat on two hosts.
    public var id: String
    public var host: String
    /// The place of the block's first listed member, 1-based, among all `steps`.
    public var step: Int
    public var steps: Int
    /// Members not started yet.
    public var waits: Int

    public init(name: String, count: Int, id: String = "", host: String = "", step: Int = 0, steps: Int = 0, waits: Int = 0) {
        self.name = name
        self.count = count
        self.id = id
        self.host = host
        self.step = step
        self.steps = steps
        self.waits = waits
    }

    /// `≋ hearth · step 1 of 3 · 2`, with `+ 2 wait` for members not started yet: the block's
    /// head line, as the console draws it.
    public var headLine: String {
        let step = steps > 0 ? " · step \(step) of \(steps)" : ""
        let wait = waits > 0 ? " + \(waits) wait" : ""
        return "≋ \(name)\(step) · \(count)\(wait)"
    }

    enum CodingKeys: String, CodingKey {
        case name, count, id, host, step, steps, waits
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        count = try c.decodeIfPresent(Int.self, forKey: .count) ?? 0
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        host = try c.decodeIfPresent(String.self, forKey: .host) ?? ""
        step = try c.decodeIfPresent(Int.self, forKey: .step) ?? 0
        steps = try c.decodeIfPresent(Int.self, forKey: .steps) ?? 0
        waits = try c.decodeIfPresent(Int.self, forKey: .waits) ?? 0
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(name, forKey: .name)
        try c.encode(count, forKey: .count)
        if !id.isEmpty { try c.encode(id, forKey: .id) }
        if !host.isEmpty { try c.encode(host, forKey: .host) }
        if step != 0 { try c.encode(step, forKey: .step) }
        if steps != 0 { try c.encode(steps, forKey: .steps) }
        if waits != 0 { try c.encode(waits, forKey: .waits) }
    }
}

/// One window of one account's plan limits.
public struct PhoneMeter: Codable, Hashable, Sendable {
    public var account: String
    public var window: String
    public var percent: Double
    public var resets: Date?
    /// When the account runs out, on its week's meter, when that is before the week resets.
    public var out: Date?

    public init(account: String, window: String, percent: Double, resets: Date? = nil, out: Date? = nil) {
        self.account = account
        self.window = window
        self.percent = percent
        self.resets = resets
        self.out = out
    }

    enum CodingKeys: String, CodingKey {
        case account, window, percent, resets, out
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        account = try c.decodeIfPresent(String.self, forKey: .account) ?? ""
        window = try c.decodeIfPresent(String.self, forKey: .window) ?? ""
        percent = try c.decodeIfPresent(Double.self, forKey: .percent) ?? 0
        resets = try RFC3339.decode(c, .resets)
        out = try RFC3339.decode(c, .out)
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(account, forKey: .account)
        try c.encode(window, forKey: .window)
        try c.encode(percent, forKey: .percent)
        try RFC3339.encode(resets, &c, .resets)
        try RFC3339.encode(out, &c, .out)
    }
}
