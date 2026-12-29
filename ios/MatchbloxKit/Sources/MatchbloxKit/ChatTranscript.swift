import Foundation

public struct ChatReadError: LocalizedError, Sendable {
    public let errorDescription: String?
    public let requiresHostUpdate: Bool
    public let canRetry: Bool

    init(_ line: String, requiresHostUpdate: Bool = false, canRetry: Bool = false) {
        errorDescription = line
        self.requiresHostUpdate = requiresHostUpdate
        self.canRetry = canRetry
    }

    /// The words of a pick on a menu that changed (`proto.QuestionChanged`), and of a menu that
    /// gave this phone no ticket.
    static let questionChanged = "The question changed. Open the match to see it."
    static let answerInTerminal = "Answer this in the terminal."

    static func refused(_ reason: String) -> Self {
        if reason.hasPrefix("a phone answers questions") || reason == "unknown action" {
            return Self("Update the host to use this chat feature.", requiresHostUpdate: true)
        }
        return Self(reason, canRetry: reason.contains("not reachable") || reason == "The host could not read this transcript")
    }
}

/// One choice of a hand off: an agent on an account (`proto.ChatDestination`). Only a full
/// answer holds more than the two; an older host sends the two.
public struct ChatDestination: Codable, Hashable, Sendable {
    public let agent: String
    public let account: String
    /// The account's email and plan; empty for an agent whose login the host does not read.
    public let login: String
    public let meters: [PhoneMeter]
    /// When the meters were read; nil: they are live.
    public let asOf: Date?
    /// The conversation stays.
    public let keeps: Bool
    /// The most room in its week, of the choices that keep the conversation.
    public let most: Bool
    /// Why the row takes no pick, and what to do about it; both empty for a row that takes one.
    public let no: String
    public let fix: String

    public init(
        agent: String, account: String, login: String = "", meters: [PhoneMeter] = [], asOf: Date? = nil,
        keeps: Bool = false, most: Bool = false, no: String = "", fix: String = ""
    ) {
        self.agent = agent
        self.account = account
        self.login = login
        self.meters = meters
        self.asOf = asOf
        self.keeps = keeps
        self.most = most
        self.no = no
        self.fix = fix
    }

    enum CodingKeys: String, CodingKey {
        case agent, account, login, meters, keeps, most, no, fix
        case asOf = "as_of"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        agent = try c.decodeIfPresent(String.self, forKey: .agent) ?? ""
        account = try c.decodeIfPresent(String.self, forKey: .account) ?? ""
        login = try c.decodeIfPresent(String.self, forKey: .login) ?? ""
        meters = try c.decodeIfPresent([PhoneMeter].self, forKey: .meters) ?? []
        asOf = try RFC3339.decode(c, .asOf)
        keeps = try c.decodeIfPresent(Bool.self, forKey: .keeps) ?? false
        most = try c.decodeIfPresent(Bool.self, forKey: .most) ?? false
        no = try c.decodeIfPresent(String.self, forKey: .no) ?? ""
        fix = try c.decodeIfPresent(String.self, forKey: .fix) ?? ""
    }

    /// As the host writes it: an empty field is left out.
    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(agent, forKey: .agent)
        try c.encode(account, forKey: .account)
        if !login.isEmpty { try c.encode(login, forKey: .login) }
        if !meters.isEmpty { try c.encode(meters, forKey: .meters) }
        try RFC3339.encode(asOf, &c, .asOf)
        if keeps { try c.encode(keeps, forKey: .keeps) }
        if most { try c.encode(most, forKey: .most) }
        if !no.isEmpty { try c.encode(no, forKey: .no) }
        if !fix.isEmpty { try c.encode(fix, forKey: .fix) }
    }
}

/// The choices of a session's hand off (`proto.ChatDestinations`). `now` and `state` come only
/// in a full answer: an older host sends neither.
public struct ChatDestinations: Decodable, Sendable {
    public let pane: String
    public let choices: [ChatDestination]
    public let pullRequests: [ChatPullRequest]?
    /// What the session runs on.
    public let now: ChatDestination?
    /// `rests`, `works` or `asks`; empty from an older host.
    public let state: String
    /// What the session changed; nil from an older host, or with `changeError` when the host
    /// could not read it.
    public let change: ChatChange?
    public let changeError: String
    /// The session's place in SHIP; nil from a host with no merge queue.
    public let ship: ChatShip?

    /// The host named every account, its login and its limits.
    public var isFull: Bool { now != nil }

    public init(
        pane: String, choices: [ChatDestination], pullRequests: [ChatPullRequest]? = nil, now: ChatDestination? = nil,
        state: String = "", change: ChatChange? = nil, changeError: String = "", ship: ChatShip? = nil
    ) {
        self.pane = pane
        self.choices = choices
        self.pullRequests = pullRequests
        self.now = now
        self.state = state
        self.change = change
        self.changeError = changeError
        self.ship = ship
    }

    enum CodingKeys: String, CodingKey {
        case pane, choices, now, state, change, ship
        case pullRequests = "pull_requests"
        case changeError = "change_error"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        pane = try c.decode(String.self, forKey: .pane)
        choices = try c.decodeIfPresent([ChatDestination].self, forKey: .choices) ?? []
        pullRequests = try c.decodeIfPresent([ChatPullRequest].self, forKey: .pullRequests)
        now = try c.decodeIfPresent(ChatDestination.self, forKey: .now)
        state = try c.decodeIfPresent(String.self, forKey: .state) ?? ""
        change = try c.decodeIfPresent(ChatChange.self, forKey: .change)
        changeError = try c.decodeIfPresent(String.self, forKey: .changeError) ?? ""
        ship = try c.decodeIfPresent(ChatShip.self, forKey: .ship)
    }
}

/// Where a session stands in SHIP, and the pull request that merges next (`proto.ChatShip`).
public struct ChatShip: Decodable, Equatable, Sendable {
    /// It is in the queue; `canAdd`: it is not, and has a pull request that could be.
    public var isIn = false
    public var canAdd = false
    /// Its number from the top, 0 while the list draws it in another group; `why` is the rule.
    public var place = 0
    public var why = ""
    public var repo = ""
    public var number = 0
    public var title = ""
    public var base = ""
    public var head = ""
    public var word = ""
    /// What tested `head`, in words.
    public var checks = ""
    /// It can merge now. `first`: no other of its repository goes before, else `after` names it.
    public var can = false
    public var first = false
    public var after = ""
    /// An update of its branch is all it needs.
    public var behind = false
    /// When a session of the queue that stands in another group comes back to SHIP.
    public var back = ""
    /// The name of a check that failed on any pull request of the session.
    public var failed = ""
    /// When GitHub was read, set when that is too long ago to merge on.
    public var old: Date?

    public init() {}

    enum CodingKeys: String, CodingKey {
        case isIn = "in"
        case canAdd = "can_add"
        case place, why, repo, number, title, base, head, word, checks, can, first, after, behind, back, failed, old
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        func text(_ key: CodingKeys) throws -> String { try c.decodeIfPresent(String.self, forKey: key) ?? "" }
        func flag(_ key: CodingKeys) throws -> Bool { try c.decodeIfPresent(Bool.self, forKey: key) ?? false }
        isIn = try flag(.isIn)
        canAdd = try flag(.canAdd)
        place = try c.decodeIfPresent(Int.self, forKey: .place) ?? 0
        why = try text(.why)
        repo = try text(.repo)
        number = try c.decodeIfPresent(Int.self, forKey: .number) ?? 0
        title = try text(.title)
        base = try text(.base)
        head = try text(.head)
        word = try text(.word)
        checks = try text(.checks)
        can = try flag(.can)
        first = try flag(.first)
        after = try text(.after)
        behind = try flag(.behind)
        back = try text(.back)
        failed = try text(.failed)
        old = try RFC3339.decode(c, .old)
    }
}

/// A session's change (`proto.ChatChange`): its branch at `head` against `base`, and the
/// review comments kept for `head`.
public struct ChatChange: Decodable, Equatable, Sendable {
    public let branch: String
    public let base: String
    public let head: String
    public let files: Int
    public let added: Int
    public let removed: Int
    public let comments: Int

    public init(branch: String, base: String, head: String, files: Int, added: Int, removed: Int, comments: Int) {
        self.branch = branch
        self.base = base
        self.head = head
        self.files = files
        self.added = added
        self.removed = removed
        self.comments = comments
    }
}

/// The text of a `chat-handoff` act (`proto.ChatHandoff`). `note` is one line for the new agent,
/// after the handoff. `when` is `after` (this turn) or `now`. With neither it is the act of an
/// app from before the sheet, which an older host reads too.
public struct ChatHandoff: Codable, Equatable, Sendable {
    /// The times of `when`.
    public static let after = "after"
    public static let now = "now"
    /// The most characters of a note: the limit of `--extra` (`proto.ExtraLimit`).
    public static let noteLimit = 333

    public var agent: String
    public var account: String
    public var note: String
    public var when: String

    public init(to destination: ChatDestination, note: String = "", when: String = "") {
        agent = destination.agent
        account = destination.account
        self.note = note
        self.when = when
    }

    enum CodingKeys: String, CodingKey {
        case agent, account, note, when
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        agent = try c.decodeIfPresent(String.self, forKey: .agent) ?? ""
        account = try c.decodeIfPresent(String.self, forKey: .account) ?? ""
        note = try c.decodeIfPresent(String.self, forKey: .note) ?? ""
        when = try c.decodeIfPresent(String.self, forKey: .when) ?? ""
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(agent, forKey: .agent)
        try c.encode(account, forKey: .account)
        if !note.isEmpty { try c.encode(note, forKey: .note) }
        if !when.isEmpty { try c.encode(when, forKey: .when) }
    }
}

public struct ChatPullRequest: Decodable, Hashable, Sendable {
    public let repo: String
    public let number: Int
    public let title: String
    public let url: String
    public let status: String
    public let failed: String?

    public init(repo: String, number: Int, title: String, url: String, status: String, failed: String? = nil) {
        self.repo = repo
        self.number = number
        self.title = title
        self.url = url
        self.status = status
        self.failed = failed
    }

    public var webURL: URL? {
        guard let link = URL(string: url), link.scheme == "https", link.host == "github.com" else { return nil }
        return link
    }
}

extension HostLinkCore {
    /// What a `ChatFeed` of this session sends through.
    public nonisolated func chatLink(id: String, machine: String?) -> ChatLink {
        ChatLink(
            send: { line in try await self.sendChat(line, id: id, machine: machine) },
            older: { stream, before, n in _ = await self.olderChat(stream: stream, before: before, n: n) },
            answer: { answer in try await self.answerChat(answer, id: id, machine: machine) },
            mode: { mode, confirmed in try await self.switchChatMode(mode, confirmed: confirmed, id: id, machine: machine) }
        )
    }

    /// The session's hand off choices. The ask says `full`: a host that knows the word names
    /// every account, its login and its limits; an older host answers as before.
    public func chatDestinations(id: String, machine: String?) async throws -> ChatDestinations {
        let body = try await chatAsk("chat-destinations", id: id, machine: machine, text: "full")
        guard let body, let destinations = try? JSONDecoder().decode(ChatDestinations.self, from: body) else {
            throw ChatReadError("The host sent unreadable handoff options.")
        }
        return destinations
    }

    /// Keeps the session's chat or terminal view on its machine: the next open, here or on the
    /// Mac, shows it.
    public func keepChatView(_ view: String, id: String, machine: String?) async throws {
        _ = try await chatAsk("chat-view", id: id, machine: machine, text: view)
    }

    /// Switches the session's agent to `mode` in its pane: the service presses Shift+Tab until
    /// the agent shows it. `confirmed` is the person's yes to a mode that runs without asking;
    /// the service refuses such a switch without it.
    public func switchChatMode(_ mode: String, confirmed: Bool, id: String, machine: String?) async throws {
        guard let pane = chatSession(id: id)?.pane, !pane.isEmpty else {
            throw ChatReadError("This session is no longer open.")
        }
        _ = try await chatAsk("mode:" + pane, id: id, machine: machine, text: mode, confirmed: confirmed)
    }

    public func sendChat(_ line: String, id: String, machine: String?) async throws {
        _ = try await chatAsk("chat-send", id: id, machine: machine, text: line, confirmed: true)
    }

    /// The hand off of an app from before the sheet: the agent and the account only. The host
    /// answers when the switch is over.
    public func handoffChat(to destination: ChatDestination, id: String, machine: String?) async throws {
        let text = try String(decoding: JSONEncoder().encode(ChatHandoff(to: destination)), as: UTF8.self)
        _ = try await chatAsk("chat-handoff", id: id, machine: machine, text: text, confirmed: true)
    }

    /// Hands the session to `destination`, with one line for the new agent and `after` this turn
    /// or `now`. The host answers at once with the id of the hand off's record, which the
    /// session's row has while the hand off lives; nil from an older host, which sends none.
    public func handoffChat(
        to destination: ChatDestination, note: String, when: String, id: String, machine: String?
    ) async throws -> String? {
        let pick = ChatHandoff(to: destination, note: note, when: when)
        let text = try String(decoding: JSONEncoder().encode(pick), as: UTF8.self)
        let body = try await chatAsk("chat-handoff", id: id, machine: machine, text: text, confirmed: true)
        guard let body, let started = try? JSONDecoder().decode(HandoffStarted.self, from: body),
              let record = started.id, !record.isEmpty else { return nil }
        return record
    }

    /// Drops the hand off whose record has `id`: one that waits for the turn's end, or one that
    /// failed.
    public func cancelHandoff(id: String, machine: String?) async throws {
        _ = try await chatAsk("chat-handoff-cancel", id: id, machine: machine, confirmed: true)
    }

    /// Starts the old agent again, with its conversation, in the pane of the failed hand off
    /// whose record has `id`. The host refuses it while an agent runs in the pane.
    public func restartAgent(id: String, machine: String?) async throws {
        _ = try await chatAsk("chat-restart", id: id, machine: machine, confirmed: true)
    }

    /// Answers the session's prompt as the snapshot shows it now: a question with `pick:` and its
    /// call, a menu with `choose:` and the ticket and sign of this snapshot, never a card's old
    /// ones. A menu that changed under the card, or that gave this phone no ticket, sends nothing.
    public func answerChat(_ answer: ChatAnswer, id: String, machine: String?) async throws {
        guard let session = chatSession(id: id), !session.pane.isEmpty, let prompt = session.prompt else {
            throw ChatReadError("This question is no longer open.")
        }
        let act: PhoneAct
        switch answer {
        case .pick(let picked):
            guard prompt.kind == "question", !prompt.ask.isEmpty, prompt.ask == picked.id else {
                throw ChatReadError("This question is no longer open.")
            }
            let text = try String(decoding: JSONEncoder().encode(picked), as: UTF8.self)
            act = PhoneAct(recID: "pick:" + session.pane, text: text, confirm: "y", host: machine ?? "")
        case .choose(let option, let sign, let confirmed):
            guard prompt.kind != "question", prompt.sign == sign, prompt.options.contains(option) else {
                throw ChatReadError(ChatReadError.questionChanged)
            }
            guard prompt.answerable else {
                throw ChatReadError(ChatReadError.answerInTerminal)
            }
            guard !option.widens || confirmed else {
                throw ChatReadError("Runs without asking. Confirm to send.")
            }
            let pick = "\(option.n)\u{0}\(option.text)\u{0}\(prompt.sign)"
            act = PhoneAct(recID: "choose:" + session.pane, text: pick, confirm: option.widens ? "y" : "", host: machine ?? "",
                           ticket: prompt.ticket)
        }
        guard let reply = await ask(act, id: UUID().uuidString) else {
            throw ChatReadError("No confirmation from the host. Check the question before retrying.")
        }
        switch reply.outcome {
        case .sent: return
        case .gone(let reason), .failed(let reason): throw ChatReadError(reason)
        case nil: throw ChatReadError(reply.err ?? "The host did not confirm the answer.")
        }
    }

    private func chatAsk(_ action: String, id: String, machine: String?, text: String = "", confirmed: Bool = false) async throws -> Data? {
        let act = PhoneAct(recID: action, text: text, confirm: confirmed ? "y" : "", host: machine ?? "", id: id)
        let request = UUID().uuidString
        let reply: PhoneStream.Reply?
        if confirmed {
            reply = await ask(act, id: request)
        } else {
            reply = await withTaskGroup(of: PhoneStream.Reply?.self) { group in
                group.addTask { await self.ask(act, id: request) }
                group.addTask {
                    try? await Task.sleep(for: .seconds(8))
                    return nil
                }
                let first = await group.next() ?? nil
                group.cancelAll()
                return first
            }
        }
        guard let reply else {
            throw ChatReadError("No confirmation from the host. Check the session before retrying.", canRetry: !confirmed)
        }
        if let why = reply.err, !why.isEmpty {
            throw ChatReadError.refused(why)
        }
        return reply.body
    }
}

/// The host's answer to a hand off: its record's id.
private struct HandoffStarted: Decodable {
    let id: String?
}
