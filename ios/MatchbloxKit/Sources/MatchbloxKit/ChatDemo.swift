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
        /// The person's answer to a prompt, in one line.
        case chose(String)
        /// The plan the agent put up, as the transcript keeps it.
        case plan(String)
        /// A review the app sent, as the host's review entry carries it.
        case review(extra: [String: String], text: String)
        /// A turn as a machine's chat gives it: the message, the work and the answer.
        case turn(ChatTurn)
    }

    /// The demo's first turn: the message, nine steps over 2m 14s that change three files, and
    /// the answer.
    public static let firstTurn: ChatTurn = {
        // 2026-12-27T10:00:00Z.
        let start = Date(timeIntervalSince1970: 1_798_365_600)
        var entries: [ChatEntry] = []
        func add(_ kind: String, _ text: String, after: TimeInterval, extra: [String: String] = [:]) {
            entries.append(ChatEntry(
                id: "demo-turn-\(entries.count)", at: "", kind: kind, text: text, extra: extra, segment: 0,
                time: start.addingTimeInterval(after)
            ))
        }
        func read(_ path: String, after: TimeInterval) {
            let call = "demo-call-\(entries.count)"
            add("tool", "", after: after, extra: ["name": "Read", "call": call, "path": path])
            add("result", "package retry", after: after, extra: ["call": call])
        }
        func run(_ command: String, says output: String, after: TimeInterval) {
            let call = "demo-call-\(entries.count)"
            add("tool", command, after: after, extra: ["name": "Bash", "call": call, "command": command])
            add("result", output, after: after + 4, extra: ["call": call])
        }
        func edit(_ path: String, _ patch: String, after: TimeInterval) {
            let call = "demo-call-\(entries.count)"
            add("diff", patch, after: after, extra: ["name": "Edit", "call": call, "path": path])
            add("result", "Updated " + path, after: after, extra: ["call": call])
        }
        add("user", "Fix the retry loop. Retry timeouts only, and keep the three-attempt limit.", after: 0)
        add("thinking", "The loop retries every error. Only a timeout is worth a second try.", after: 3)
        read("internal/retry/backoff.go", after: 6)
        read("internal/retry/retry.go", after: 11)
        run("go test ./internal/retry/...", says: "--- FAIL: TestRetry/timeout", after: 20)
        edit("internal/retry/retry.go", "-if err != nil {\n+if errors.Is(err, context.DeadlineExceeded) {", after: 41)
        edit("internal/retry/retry_test.go", "+t.Run(\"timeout\", func(t *testing.T) {", after: 63)
        run("go test ./internal/retry/...", says: "ok  \thearth/internal/retry\t0.412s", after: 78)
        edit("internal/retry/client.go", "-for {\n+for attempt := 1; attempt <= 3; attempt++ {", after: 96)
        run("go vet ./...", says: "", after: 112)
        run("go test ./...", says: "ok  \thearth/...", after: 124)
        add(
            "assistant", "The client now retries timeouts only. It stops after three attempts. The timeout test passes.",
            after: 134
        )
        return ChatTurn.turns(entries, working: false)[0]
    }()

    /// The demo agent's todo list, worked through one item at a time.
    public static let todoSteps = [
        "Read the retry loop",
        "Retry timeouts only",
        "Add the HTTP 401 test",
        "Run the tests",
    ]

    /// One prompt of each kind, as a machine sends them: a permission, two questions, a plan, the
    /// folder trust prompt and another menu.
    public static let prompts: [PhonePrompt] = [
        PhonePrompt(
            kind: "permission", tool: "Bash", detail: "go test ./internal/retry/...", title: "Do you want to proceed?",
            options: [
                PhonePromptOption(n: 1, text: "Yes"),
                PhonePromptOption(n: 2, text: "Yes, and don't ask again for go test commands in this folder", widens: true),
                PhonePromptOption(n: 3, text: "No, and tell Claude what to do differently", typed: true),
            ],
            sign: "demo-permission", ticket: "demo"
        ),
        PhonePrompt(
            kind: "question",
            questions: [
                PhoneQuestion(question: "Which cases should the retry test cover?", header: "Cases", options: [
                    PhoneOption(label: "HTTP 401", description: "One request, no retry"),
                    PhoneOption(label: "Timeout", description: "Three attempts, then the error"),
                    PhoneOption(label: "Connection reset"),
                ], multiSelect: true),
                PhoneQuestion(question: "Where should the test live?", header: "File", options: [
                    PhoneOption(label: "retry_test.go"),
                    PhoneOption(label: "client_test.go"),
                ]),
            ],
            ask: "demo-ask", typed: true
        ),
        PhonePrompt(
            kind: "plan", title: "Would you like to proceed?",
            options: [
                PhonePromptOption(n: 1, text: "Yes, and auto-accept edits", widens: true),
                PhonePromptOption(n: 2, text: "Yes, and manually approve edits"),
                PhonePromptOption(n: 3, text: "No, keep planning"),
            ],
            plan: """
            **Retry timeouts only**

            1. Retry a request only when it times out.
            2. Keep the limit of three attempts.
            3. Add a test for HTTP 401: one request, no retry.
            """,
            sign: "demo-plan", ticket: "demo"
        ),
        PhonePrompt(
            kind: "trust", detail: "projects/api", title: "Do you trust the files in this folder?",
            options: [PhonePromptOption(n: 1, text: "Yes, proceed"), PhonePromptOption(n: 2, text: "No, exit")],
            sign: "demo-trust", ticket: "demo"
        ),
        PhonePrompt(
            kind: "menu", title: "Pick a branch to compare",
            options: [
                PhonePromptOption(n: 1, text: "main"),
                PhonePromptOption(n: 2, text: "release-1.2"),
                PhonePromptOption(n: 3, text: "api-fix-retry"),
            ],
            sign: "demo-menu", ticket: "demo"
        ),
    ]

    public static let followUp = "What still needs a test?"

    public var draft = Self.followUp
    public private(set) var harness: Harness = .claude
    public private(set) var account = "Work"
    public private(set) var selectedAccounts: [Harness: String] = [:]
    public private(set) var limitedAccounts: [Harness: Set<String>] = [:]
    public private(set) var files: [String] = []
    public var skill: String?
    public var autoResume = true
    public private(set) var atLimit = false
    public private(set) var needsAnswer = false
    /// What the agent asks now, as a card.
    public private(set) var prompt: PhonePrompt?
    /// The agent's permission mode: Claude's, from manual; nil for an agent with none.
    public private(set) var mode: ChatMode? = .default
    /// The agent works on its turn: a mode picked now waits for the turn's end.
    public private(set) var working = false
    /// The number of the agent's latest turn: only its end ends the work.
    public private(set) var turn = 0
    /// The mode picked while the agent works, which it switches to when its turn ends.
    public private(set) var next: ChatMode?
    /// The agent's todo list, and the Progress line its replies end on.
    public private(set) var todo: ChatTodo?
    public private(set) var progress: ChatProgress?

    public var handoffTargets: [Harness] {
        Harness.allCases.filter { $0 != harness }
    }
    public private(set) var entries: [Entry] = [
        .turn(ChatDemo.firstTurn),
        .review(
            extra: [
                "against": "main", "comments": "2",
                "time": "2026-12-27T10:12:00Z",
            ],
            text: """
            Review of api-fix against main: 2 comments.

            1. internal/retry/retry.go:42-45
               if attempt == 3 {
                   return err
               }
               Name the limit, and say why three.

            2. internal/retry/retry_test.go:18
               t.Run("timeout", func(t *testing.T) {
               Add the HTTP 401 case.
            """
        ),
        .message(.claude, "Both comments are in. The limit is maxAttempts, with the reason above it, and the HTTP 401 case has a test."),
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
        mode = next == .claude ? ChatMode.default : nil
        self.next = nil
        atLimit = false
        if resume { entries.append(.resumed(next, nextAccount)) }
    }

    /// The same agent goes on, on another of its accounts: the conversation stays as it is.
    public mutating func move(to nextAccount: String) {
        guard !needsAnswer, nextAccount != account, eligibleAccounts(for: harness).contains(nextAccount) else { return }
        account = nextAccount
        atLimit = false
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

    /// Switches the agent's mode, as a machine does: a mode that runs without asking only with
    /// the person's confirm. While the agent works, the mode waits for its turn to end, and
    /// the running mode cancels a waiting one.
    @discardableResult
    public mutating func switchMode(to next: ChatMode, confirmed: Bool = false) -> Bool {
        guard mode != nil, !next.widens || confirmed || working && next == mode else { return false }
        if working {
            self.next = next == mode ? nil : next
        } else {
            mode = next
        }
        return true
    }

    /// The agent's turn `number` ends, and a mode picked during it switches. The end of an
    /// earlier turn changes nothing.
    public mutating func endTurn(_ number: Int) {
        guard working, number == turn else { return }
        working = false
        if let next {
            mode = next
            self.next = nil
        }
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

    /// The agent puts a prompt to the person. A plan goes into the chat first, as the transcript
    /// keeps it.
    public mutating func ask(_ prompt: PhonePrompt) {
        guard !needsAnswer, !atLimit else { return }
        needsAnswer = true
        if prompt.kind == "plan" { entries.append(.plan(prompt.plan)) }
        self.prompt = prompt
    }

    /// The agent writes its todo list and starts on the first item.
    public mutating func startTodo() {
        let items = Self.todoSteps.enumerated().map { index, text in
            ChatTodo.Item(id: text, text: text, state: index == 0 ? .working : .pending)
        }
        setTodo(ChatTodo(items: items))
    }

    /// The agent finishes the item it works on and starts the next. False when none was left.
    @discardableResult
    public mutating func tickTodo() -> Bool {
        guard var list = todo, let at = list.items.firstIndex(where: { $0.state == .working }) else { return false }
        list.items[at].state = .done
        if list.items.indices.contains(at + 1) { list.items[at + 1].state = .working }
        setTodo(list)
        return true
    }

    private mutating func setTodo(_ list: ChatTodo) {
        todo = list
        progress = ChatProgress(done: list.done, total: list.items.count, step: list.current?.text)
    }

    /// The person chose an option of the prompt, as a machine takes it: one that lets the agent
    /// run without asking only `confirmed`. False, and the prompt still waits, without it.
    @discardableResult
    public mutating func choose(_ option: PhonePromptOption, typed: String = "", confirmed: Bool = false) -> Bool {
        guard prompt?.options.contains(option) == true, !option.widens || confirmed else { return false }
        answerPrompt(option.text, typed: typed)
        return true
    }

    /// The person answered the prompt: the line of what they chose, the line they typed, and
    /// the agent goes on.
    public mutating func answerPrompt(_ chosen: String, typed: String = "") {
        guard prompt != nil else { return }
        prompt = nil
        needsAnswer = false
        entries.append(.chose(chosen))
        let line = typed.trimmingCharacters(in: .whitespacesAndNewlines)
        if !line.isEmpty { entries.append(.message(nil, line)) }
        entries.append(.message(harness, line.isEmpty ? "Thanks. I’ll go on." : "Understood. I’ll do that instead."))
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
        working = true
        turn += 1
        draft = ""
        files = []
        skill = nil
        return true
    }
}
