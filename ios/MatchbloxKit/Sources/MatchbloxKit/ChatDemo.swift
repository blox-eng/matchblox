import Foundation

/// A local conversation for the native chat demo.
public struct ChatDemo {
    public enum Harness: String, CaseIterable {
        case claude, codex, opencode
        case grok = "cursor-agent"

        public var name: String { AgentMark.name(rawValue) ?? rawValue }
        public var accounts: [String] {
            switch self {
            case .claude: ["Personal", "Work"]
            case .codex: ["Work", "Personal"]
            case .opencode: ["Host credentials"]
            case .grok: ["Personal", "Team"]
            }
        }

        public var skills: [String] {
            switch self {
            case .claude: ["review", "compact"]
            case .codex, .grok: ["review", "test-plan"]
            case .opencode: ["plan", "review"]
            }
        }
    }

    public enum Entry: Equatable {
        case message(Harness?, String)
        case switched(from: Harness, to: Harness)
        case resumed(Harness, String)
        case files([String])
        case skill(String)
        case question(Harness, String, [String])
    }

    public static let followUp = "What still needs a test?"

    public var draft = Self.followUp
    public private(set) var harness: Harness = .claude
    public private(set) var account = "Personal"
    public private(set) var selectedAccounts: [Harness: String] = [:]
    public private(set) var limitedAccounts: [Harness: Set<String>] = [:]
    public private(set) var files: [String] = []
    public var skill: String?
    public var autoResume = true
    public private(set) var atLimit = false
    public private(set) var needsAnswer = false

    public var handoffTargets: [Harness] {
        Harness.allCases.filter { $0 != harness }
    }
    public private(set) var entries: [Entry] = [
        .message(nil, "Fix the retry loop. Retry timeouts only, and keep the three-attempt limit."),
        .message(.claude, "The client now retries timeouts only. It stops after three attempts. The timeout test passes.")
    ]

    public init() {}

    public func eligibleAccounts(for agent: Harness) -> [String] {
        agent.accounts.filter { !(limitedAccounts[agent]?.contains($0) ?? false) }
    }

    public func preferredAccount(for agent: Harness) -> String? {
        let eligible = eligibleAccounts(for: agent)
        if let previous = selectedAccounts[agent], eligible.contains(previous) { return previous }
        return eligible.first
    }

    public mutating func handoff(to next: Harness, account nextAccount: String? = nil, resume: Bool = false) {
        guard !needsAnswer, harness != next,
              let nextAccount = nextAccount ?? preferredAccount(for: next),
              eligibleAccounts(for: next).contains(nextAccount) else { return }
        entries.append(.switched(from: harness, to: next))
        selectedAccounts[harness] = account
        harness = next
        account = nextAccount
        atLimit = false
        if resume { entries.append(.resumed(next, nextAccount)) }
    }

    public mutating func reachLimit() {
        guard !needsAnswer, !atLimit else { return }
        limitedAccounts[harness, default: []].insert(account)
        atLimit = true
        if autoResume { resumeAfterLimit() }
    }

    public mutating func resumeAfterLimit() {
        guard atLimit, let next = preferredAccount(for: harness) else { return }
        account = next
        atLimit = false
        entries.append(.resumed(harness, next))
    }

    public mutating func attach(_ names: [String]) {
        for name in names where !files.contains(name) { files.append(name) }
    }

    public mutating func removeFile(_ name: String) {
        files.removeAll { $0 == name }
    }

    public mutating func askQuestion() {
        guard !needsAnswer, !atLimit else { return }
        needsAnswer = true
        entries.append(.question(harness, "Which case should I verify first?", ["HTTP 401", "Timeout", "Both"]))
    }

    public mutating func answerQuestion(_ answer: String) {
        let text = answer.trimmingCharacters(in: .whitespacesAndNewlines)
        guard needsAnswer, !text.isEmpty else { return }
        needsAnswer = false
        entries.append(.message(nil, text))
        entries.append(.message(harness, "I’ll use that answer for the next test."))
    }

    public var canSend: Bool {
        !needsAnswer && !atLimit && (skill.map(harness.skills.contains) ?? true) &&
            (!draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || !files.isEmpty || skill != nil)
    }

    @discardableResult
    public mutating func send() -> Bool {
        let prompt = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard canSend else { return false }
        if !prompt.isEmpty { entries.append(.message(nil, prompt)) }
        if !files.isEmpty { entries.append(.files(files)) }
        if let skill { entries.append(.skill(skill)) }
        let reply = prompt == Self.followUp
            ? "Add a test for HTTP 401. It should make one request, because the earlier change retries only timeouts. The three-attempt cap still applies to timeouts."
            : "Try asking “\(Self.followUp)” to see how this demo carries the earlier change forward."
        entries.append(.message(harness, reply))
        draft = ""
        files = []
        skill = nil
        return true
    }
}
