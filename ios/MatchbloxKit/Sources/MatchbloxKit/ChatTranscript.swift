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

    init(_ line: String) { errorDescription = line }
}

extension HostLinkCore {
    public func chatTranscript(id: String, machine: String?) async throws -> ChatTranscript {
        let act = PhoneAct(recID: "chat-read", text: "", confirm: "", host: machine ?? "", id: id)
        guard let reply = await ask(act, id: UUID().uuidString) else {
            throw ChatReadError("Can't reach the host. Try again.")
        }
        if let why = reply.err, !why.isEmpty {
            let update = why.hasPrefix("a phone answers questions") || why == "unknown action"
            throw ChatReadError(update ? "Update the host to open its transcript." : why)
        }
        guard let body = reply.body, let transcript = try? JSONDecoder().decode(ChatTranscript.self, from: body) else {
            throw ChatReadError("The host sent an unreadable transcript.")
        }
        return transcript
    }
}
