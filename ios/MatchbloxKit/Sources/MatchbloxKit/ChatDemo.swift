import Foundation

/// A local conversation for the native chat demo.
public struct ChatDemo {
    public enum Harness: String, CaseIterable {
        case claude, codex, opencode
        case grok = "cursor-agent"

        public var name: String { AgentMark.name(rawValue) ?? rawValue }
    }

    public enum Entry: Equatable {
        case message(Harness?, String)
        case switched(from: Harness, to: Harness)
    }

    public static let followUp = "What still needs a test?"

    public var draft = Self.followUp
    public private(set) var harness: Harness = .claude

    public var handoffTargets: [Harness] {
        Harness.allCases.filter { $0 != harness }
    }
    public private(set) var entries: [Entry] = [
        .message(nil, "Fix the retry loop. Retry timeouts only, and keep the three-attempt limit."),
        .message(.claude, "The client now retries timeouts only. It stops after three attempts. The timeout test passes.")
    ]

    public init() {}

    public mutating func handoff(to next: Harness) {
        guard harness != next else { return }
        entries.append(.switched(from: harness, to: next))
        harness = next
    }

    @discardableResult
    public mutating func send() -> Bool {
        let prompt = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !prompt.isEmpty else { return false }
        entries.append(.message(nil, prompt))
        let reply = prompt == Self.followUp
            ? "Add a test for HTTP 401. It should make one request, because the earlier change retries only timeouts. The three-attempt cap still applies to timeouts."
            : "Try asking “\(Self.followUp)” to see how this demo carries the earlier change forward."
        entries.append(.message(harness, reply))
        draft = ""
        return true
    }
}
