import Foundation

/// The latest visible messages of the selected session, as its host read them.
public struct ChatTranscript: Decodable, Equatable, Sendable {
    public struct Message: Decodable, Equatable, Sendable {
        public let role: String
        public let text: String
    }

    public let agent: String
    public let messages: [Message]
    public let truncated: Bool?

    public static func supports(agent: String) -> Bool {
        agent == "claude" || agent == "codex"
    }
}

public struct ChatReadError: LocalizedError, Sendable {
    public let errorDescription: String?
    public let requiresHostUpdate: Bool
    public let canRetry: Bool

    init(_ line: String, requiresHostUpdate: Bool = false, canRetry: Bool = false) {
        errorDescription = line
        self.requiresHostUpdate = requiresHostUpdate
        self.canRetry = canRetry
    }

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
    public func chatTranscript(id: String, machine: String?) async throws -> ChatTranscript {
        let body = try await chatAsk("chat-read", id: id, machine: machine)
        guard let body, let transcript = try? JSONDecoder().decode(ChatTranscript.self, from: body) else {
            throw ChatReadError("The host sent an unreadable transcript.", canRetry: true)
        }
        return transcript
    }

    public func chatDestinations(id: String, machine: String?) async throws -> ChatDestinations {
        let body = try await chatAsk("chat-destinations", id: id, machine: machine)
        guard let body, let destinations = try? JSONDecoder().decode(ChatDestinations.self, from: body) else {
            throw ChatReadError("The host sent unreadable handoff options.")
        }
        return destinations
    }

    public func sendChat(_ line: String, id: String, machine: String?) async throws {
        _ = try await chatAsk("chat-send", id: id, machine: machine, text: line, confirmed: true)
    }

    public func handoffChat(to destination: ChatDestination, id: String, machine: String?) async throws {
        let text = try String(decoding: JSONEncoder().encode(destination), as: UTF8.self)
        _ = try await chatAsk("chat-handoff", id: id, machine: machine, text: text, confirmed: true)
    }

    public func answerChat(_ answer: PhoneAnswer, id: String, machine: String?) async throws {
        guard let session = chatSession(id: id), session.ask?.id == answer.id, !session.pane.isEmpty else {
            throw ChatReadError("This question is no longer open.")
        }
        let text = try String(decoding: JSONEncoder().encode(answer), as: UTF8.self)
        let act = PhoneAct(recID: "pick:" + session.pane, text: text, confirm: "y", host: machine ?? "")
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
