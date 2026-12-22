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

public struct ChatDestination: Codable, Hashable, Sendable {
    public let agent: String
    public let account: String
}

public struct ChatDestinations: Decodable, Sendable {
    public let pane: String
    public let choices: [ChatDestination]
    public let pullRequests: [ChatPullRequest]?

    enum CodingKeys: String, CodingKey {
        case pane, choices
        case pullRequests = "pull_requests"
    }
}

public struct ChatPullRequest: Decodable, Hashable, Sendable {
    public let repo: String
    public let number: Int
    public let title: String
    public let url: String
    public let status: String
    public let failed: String?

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

    public func chatDestinations(id: String, machine: String?) async throws -> ChatDestinations {
        let body = try await chatAsk("chat-destinations", id: id, machine: machine)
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

    public func handoffChat(to destination: ChatDestination, id: String, machine: String?) async throws {
        let text = try String(decoding: JSONEncoder().encode(destination), as: UTF8.self)
        _ = try await chatAsk("chat-handoff", id: id, machine: machine, text: text, confirmed: true)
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
