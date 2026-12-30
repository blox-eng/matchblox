import MatchbloxKit
import SwiftUI
import UniformTypeIdentifiers

struct ChatDemoSheet: View {
    @Environment(\.dismiss) private var dismiss
    @State private var chat = ChatDemo()

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Text("api-fix").font(.headline)
                Spacer()
                Button("Done") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }
            .padding(16)
            ChatDemoView(chat: $chat)
        }
        .foregroundStyle(Theme.fg)
        .background(Theme.bg)
        #if os(macOS)
        .frame(width: 620, height: 470)
        #endif
    }
}

/// The demo merges nothing: it has no link to a computer, and no face to ask in the UI tests.
/// Only the demo's own view makes these two.
private struct DemoShipHost: ReviewHost {
    let name = "desk"
    func ask(_ act: PhoneAct) async -> ReviewReply { .answered(nil) }
}

private struct DemoOwnerCheck: OwnerCheck {
    func check(_ reason: String) async -> Bool { true }
}

struct ChatDemoView: View {
    @Binding var chat: ChatDemo
    var contextVisibility: Binding<Bool>? = nil
    /// Opens the review of the demo session's change; nil where the app has no review.
    var openReview: ((ReviewCard, ReviewPlace?) -> Void)? = nil
    @FocusState private var composing: Bool
    /// The hand off's sheet: its model stays while the sheet closes.
    @State private var sheet: HandoffSheetModel?
    @State private var sheetShown = false
    /// The merge that the sheet asks for, and the demo session's place in SHIP.
    @State private var merge: ShipMerge?
    @State private var ship = ChatDemoView.demoShip
    @State private var shipNote: String?
    /// The demo's hand off while it lives, as a host's list would carry it.
    @State private var record: HandoffRecord?
    @State private var handoffPlay: Task<Void, Never>?
    /// The line of each hand off that arrived, by the entry it is drawn at.
    @State private var arrivals: [Int: String] = [:]
    @State private var droppingHandoff = false
    @State private var localContext = false
    @State private var importing = false
    @State private var fileIssue: String?
    @State private var command = false
    @State private var answer = ""
    /// The demo's prompt card turns into its answer at once, and the agent takes it a moment later.
    @State private var promptPhase: ChatFeed.PromptCard.Phase = .open
    /// The demo's agent working through its todo list.
    @State private var todoWork: Task<Void, Never>?
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private var contextOpen: Binding<Bool> { contextVisibility ?? $localContext }

    var body: some View {
        // The body reads the sheet's state. Without this read, setting the state redraws
        // nothing while the agent rests, and the sheet does not open: found on the simulator,
        // where it opened only while a working agent's motion redrew the view.
        let _ = sheetShown
        let _ = sheet == nil
        let _ = merge == nil
        VStack(spacing: 0) {
            if contextVisibility == nil {
                HStack {
                    Text("Chat demo").font(.footnote.weight(.semibold))
                    Spacer()
                    ChatContextButton(isOpen: contextOpen)
                }
                .padding(.leading, 16)
                Divider()
            }
            ChatContextLayout(isOpen: contextOpen) {
                conversation
            } context: {
                context
            }
        }
        .background(Theme.bg)
        .foregroundStyle(Theme.fg)
        .sheet(isPresented: $sheetShown) { handoffSheet }
        .sheet(isPresented: Binding(get: { merge != nil }, set: { if !$0 { merge = nil } })) {
            if let merge {
                ShipMergeSheet(merge: merge, host: DemoShipHost(), check: DemoOwnerCheck()) { self.merge = nil }
            }
        }
        .fileImporter(isPresented: $importing, allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
            switch result {
            case .success(let urls):
                chat.attach(urls.map(\.lastPathComponent))
                fileIssue = nil
            case .failure(let issue):
                fileIssue = issue.localizedDescription
            }
        }
    }

    private var conversation: some View {
        VStack(spacing: 0) {
            if let progress = chat.progress {
                ChatProgressBar(progress: progress)
                    .transition(reduceMotion ? AnyTransition.opacity : .move(edge: .top).combined(with: .opacity))
            }
            ScrollViewReader { reader in
                ScrollView {
                    VStack(alignment: .leading, spacing: 20) {
                        ForEach(chat.entries.indices, id: \.self) { index in
                            if case .switched = chat.entries[index], let line = arrivals[index] {
                                HandoffArrivalLine(text: line)
                            } else {
                                row(chat.entries[index], last: index == chat.entries.count - 1)
                                if let line = arrivals[index] {
                                    HandoffArrivalLine(text: line)
                                }
                            }
                        }
                        if let prompt = chat.prompt {
                            ChatPromptCard(prompt: prompt, phase: promptPhase) { option, line, confirmed in
                                choose(option, typed: line, confirmed: confirmed)
                            } onPick: { choices in
                                answerPrompt(PhoneAnswer(id: prompt.ask, choices: choices).words(prompt.questions))
                            }
                            .transition(.asymmetric(insertion: arrival, removal: .opacity))
                        }
                        if let card = handoffCard {
                            HandoffCard(model: card, offersTerminal: false) { act($0) }
                                .transition(arrival)
                        }
                        Color.clear.frame(height: 1).id("composer-edge")
                    }
                    .frame(maxWidth: 620, alignment: .leading)
                    .padding(16)
                    .frame(maxWidth: .infinity)
                }
                .defaultScrollAnchor(.bottom)
                .animation(motion, value: chat.prompt)
                .animation(motion, value: chat.entries.count)
                .animation(motion, value: record)
                .animation(motion, value: arrivals)
                .onChange(of: chat.entries.count) { _, _ in reader.scrollTo("composer-edge", anchor: .bottom) }
                .onChange(of: chat.prompt) { _, prompt in
                    if prompt != nil { reader.scrollTo("composer-edge", anchor: .bottom) }
                }
                .onChange(of: record) { _, next in
                    if next != nil { reader.scrollTo("composer-edge", anchor: .bottom) }
                }
                .onChange(of: arrivals) { _, _ in reader.scrollTo("composer-edge", anchor: .bottom) }
            }
            if chat.atLimit {
                HStack {
                    Text("Account limit reached").foregroundStyle(Theme.muted)
                    if let next = chat.preferredAccount(for: chat.harness) {
                        Button("Resume with \(next.lowercased())") { chat.resumeAfterLimit() }
                    } else {
                        Text("No eligible account").foregroundStyle(Theme.muted)
                    }
                }
                .font(.footnote)
                .padding(8)
            }
            if let todo = chat.todo {
                ChatTodoCard(todo: todo)
                    .frame(maxWidth: 620)
                    .padding(.horizontal, 12)
                    .frame(maxWidth: .infinity)
                    .transition(arrival)
            }
            if !chat.needsAnswer { composer }
        }
        .animation(motion, value: chat.progress == nil)
        .animation(motion, value: chat.todo == nil)
    }

    @ViewBuilder
    private func row(_ entry: ChatDemo.Entry, last: Bool) -> some View {
        switch entry {
        case let .message(harness, text):
            ChatMessageView(author: harness?.name ?? "You", agent: harness?.rawValue, isUser: harness == nil, text: text)
        case let .switched(from, to):
            HStack(spacing: 8) {
                Rectangle().fill(Theme.hair).frame(height: 1)
                ChatAgentMark(agent: from.rawValue)
                Text(from.name)
                Image(systemName: "arrow.right")
                ChatAgentMark(agent: to.rawValue)
                Text(to.name)
                Rectangle().fill(Theme.hair).frame(height: 1)
            }
            .font(.footnote)
            .foregroundStyle(Theme.muted)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel("Switched from \(from.name) to \(to.name)")
            .accessibilityIdentifier("chat-switch")
        case let .resumed(harness, account):
            Label("Resumed with \(harness.name) · \(account.lowercased())", systemImage: "arrow.clockwise")
                .font(.footnote)
                .foregroundStyle(Theme.muted)
        case let .files(names):
            ForEach(names, id: \.self) { Label($0, systemImage: "paperclip").font(.footnote) }
        case let .skill(name):
            Text("/" + name).font(.footnote.monospaced())
        case let .chose(text):
            ChatChoiceRow(text: text, settled: true)
                .transition(.opacity)
        case let .plan(text):
            ChatPlanCard(text: text, waits: chat.prompt?.kind == "plan")
        case let .review(extra, text):
            ChatMessageCard(entry: ChatEntry(id: "demo-review", at: "", kind: "review", text: text, extra: extra, segment: 0))
        case let .turn(turn):
            // The demo's first turn runs on Claude, whatever agent the chat was handed to since.
            ChatTurnView(
                turn: turn, agent: ChatDemo.Harness.claude.rawValue,
                onChanged: openReview == nil ? nil : { openDemoReview(.review(files: Self.change.files)) }
            )
        case let .question(harness, prompt, choices):
            VStack(alignment: .leading, spacing: 8) {
                ChatMessageView(author: harness.name, agent: harness.rawValue, isUser: false, text: prompt)
                if last && chat.needsAnswer {
                    ForEach(Array(choices.enumerated()), id: \.offset) { index, choice in
                        pick(choice, selected: answer == choice) { answer = choice }
                            .keyboardShortcut(KeyEquivalent(Character(String(index + 1))), modifiers: [])
                    }
                    TextField("Or write an answer", text: $answer)
                    Button("Send answer") { submitAnswer() }
                        .buttonStyle(.borderedProminent)
                        .tint(Theme.accent)
                        .keyboardShortcut(.defaultAction)
                        .disabled(answer.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
            }
            .padding(12)
            .background(Theme.wash, in: RoundedRectangle(cornerRadius: 8))
        }
    }

    private var motion: Animation {
        reduceMotion ? .easeInOut(duration: 0.2) : .spring(response: 0.35, dampingFraction: 0.85)
    }

    private var arrival: AnyTransition {
        reduceMotion ? .opacity : .move(edge: .bottom).combined(with: .opacity)
    }

    /// Shows the chosen option at once; the demo's agent takes it as a machine would, a moment
    /// later, and one that widens only confirmed.
    private func choose(_ option: PhonePromptOption, typed: String, confirmed: Bool) {
        guard !option.widens || confirmed else { return }
        promptPhase = .answering(option.text)
        Task {
            try? await Task.sleep(for: .milliseconds(600))
            chat.choose(option, typed: typed, confirmed: confirmed)
            promptPhase = .open
        }
    }

    /// Shows the questions' answer at once; the demo's agent takes it a moment later.
    private func answerPrompt(_ chosen: String) {
        promptPhase = .answering(chosen)
        Task {
            try? await Task.sleep(for: .milliseconds(600))
            chat.answerPrompt(chosen)
            promptPhase = .open
        }
    }

    /// The demo's agent writes its todo list, then finishes an item every second and a half.
    private func workTodo() {
        todoWork?.cancel()
        chat.startTodo()
        todoWork = Task {
            repeat {
                try? await Task.sleep(for: .seconds(1.5))
                if Task.isCancelled { return }
            } while chat.tickTodo()
        }
    }

    private func submitAnswer() {
        chat.answerQuestion(answer)
        answer = ""
    }

    private var composer: some View {
        VStack(alignment: .leading, spacing: 6) {
            if let fileIssue { Text(fileIssue).font(.footnote).foregroundStyle(Theme.muted) }
            ForEach(chat.files, id: \.self) { name in
                chip(name, symbol: "paperclip") { chat.removeFile(name) }
            }
            if let skill = chat.skill {
                chip((chat.harness == .codex ? "$" : "/") + skill, symbol: "terminal") { chat.skill = nil }
            }
            if command || commandPrefix != nil {
                commandMenu
            }
            if let note = chat.next?.queuedNote ?? chat.mode?.note {
                Text(note)
                    .font(.caption)
                    .foregroundStyle(chat.next == nil ? Theme.warn : Theme.muted)
                    .padding(.horizontal, 8)
                    .transition(.opacity)
            }
            if let line = handoffCard?.inputLine {
                // The input is off while no agent can read it. The draft is kept.
                Text(line)
                    .foregroundStyle(Theme.muted)
                    .padding(.horizontal, 8)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .accessibilityIdentifier("chat-input-off")
            } else {
                TextField(chat.mode?.placeholder ?? "Message or type / for skills", text: $chat.draft, axis: .vertical)
                    .textFieldStyle(.plain)
                    .lineLimit(1...4)
                    .focused($composing)
                    .padding(.horizontal, 8)
                    .accessibilityLabel(chat.mode?.placeholder ?? "Message")
                    .accessibilityIdentifier("chat-draft")
            }
            HStack(spacing: 4) {
                Button { importing = true } label: {
                    Image(systemName: "paperclip").frame(width: 44, height: 44)
                }
                .accessibilityLabel("Attach files")
                Button { command.toggle() } label: {
                    Text("/").font(.body.monospaced()).frame(width: 44, height: 44)
                }
                .accessibilityLabel("Commands and skills")
                if let mode = chat.mode {
                    ChatModeChip(mode: mode, next: chat.next) { next, confirmed in
                        _ = chat.switchMode(to: next, confirmed: confirmed)
                    }
                }
                Spacer(minLength: 2)
                agentChip
                Button {
                    if chat.send() {
                        command = false
                        let turn = chat.turn
                        Task {
                            try? await Task.sleep(for: Self.turnTime)
                            chat.endTurn(turn)
                            // A hand off that waited for this turn's end runs now.
                            if let waiting = record, waiting.step == 0 { play(waiting, from: 1) }
                        }
                    }
                } label: {
                    Image(systemName: "arrow.up")
                        .font(.body.weight(.semibold))
                        .frame(width: 44, height: 44)
                        .background(Theme.wash, in: RoundedRectangle(cornerRadius: 6))
                }
                .foregroundStyle(Theme.accent)
                .disabled(!chat.canSend || handoffCard?.inputLine != nil || commandPrefix != nil)
                .accessibilityLabel("Send message")
                .accessibilityIdentifier("chat-send")
            }
            .buttonStyle(.plain)
        }
        .padding(8)
        .modifier(ChatModeTint(color: chat.mode?.color))
        .background(Theme.bg, in: RoundedRectangle(cornerRadius: 10))
        .overlay {
            RoundedRectangle(cornerRadius: 10).strokeBorder(chat.mode?.color?.opacity(0.5) ?? Theme.hair).allowsHitTesting(false)
        }
        .animation(motion, value: chat.mode)
        .animation(motion, value: chat.next)
        .frame(maxWidth: 620)
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
        .frame(maxWidth: .infinity)
    }

    private var commandPrefix: String? {
        guard let first = chat.draft.first, first == "/" || first == "$" else { return nil }
        let prefix = chat.draft.dropFirst()
        return prefix.allSatisfy { $0.isLetter || $0 == "-" } ? String(prefix).lowercased() : nil
    }

    private var commandMenu: some View {
        let options = (["attach", "handoff"] + chat.harness.skills)
            .filter { name in commandPrefix.map { name.hasPrefix($0) } ?? true }
        return VStack(alignment: .leading, spacing: 0) {
            ForEach(options, id: \.self) { name in
                Button("/" + name) {
                    if commandPrefix != nil { chat.draft = "" }
                    command = false
                    switch name {
                    case "attach": importing = true
                    case "handoff": openHandoff()
                    default: chat.skill = name
                    }
                }
                .buttonStyle(.borderless)
                .frame(minHeight: 32, alignment: .leading)
            }
        }
        .padding(.horizontal, 8)
    }

    private func chip(_ title: String, symbol: String, remove: @escaping () -> Void) -> some View {
        HStack(spacing: 6) {
            Label(title, systemImage: symbol).lineLimit(1)
            Button(action: remove) { Image(systemName: "xmark.circle") }
                .buttonStyle(.plain)
                .accessibilityLabel("Remove \(title)")
        }
        .font(.footnote)
        .padding(5)
        .background(Theme.wash, in: RoundedRectangle(cornerRadius: 5))
    }

    // MARK: The hand off

    /// `-demoHandoffFails`: the new agent does not start, and the pane holds no agent.
    private static let failsStart = ProcessInfo.processInfo.arguments.contains("-demoHandoffFails")
    /// `-demoSlowTurn`: the demo's agent works for a minute after a message, so a hand off can
    /// wait for the turn's end.
    private static let turnTime: Duration =
        ProcessInfo.processInfo.arguments.contains("-demoSlowTurn") ? .seconds(60) : .seconds(2)
    private static let stepTime: Duration = .milliseconds(1200)

    private var handoffCard: HandoffCardModel? {
        record.map { HandoffCardModel($0, agentRuns: $0.err.isEmpty) }
    }

    /// The demo's choices, as a host names them: the running account with its week near the
    /// end, the agent's other accounts, one account of the same login, and the other agents.
    private var destinations: ChatDestinations {
        let now = Date()
        let day: TimeInterval = 86_400
        func meters(_ account: String, week: Double, out: Date? = nil) -> [PhoneMeter] {
            [
                PhoneMeter(account: account, window: "5h", percent: (week / 3).rounded(), resets: now.addingTimeInterval(3 * 3600)),
                PhoneMeter(account: account, window: "wk", percent: week, resets: now.addingTimeInterval(4 * day), out: out),
            ]
        }
        func login(_ account: String) -> String {
            account.contains(" ") ? "" : "alice@\(account).example · Max"
        }
        let running = chat.harness
        let account = chat.account.lowercased()
        var choices: [ChatDestination] = []
        let others = chat.eligibleAccounts(for: running).map { $0.lowercased() }.filter { $0 != account }
        for (index, other) in others.enumerated() {
            choices.append(ChatDestination(
                agent: running.rawValue, account: other, login: login(other),
                meters: meters(other, week: 11), keeps: running == .claude, most: running == .claude && index == 0
            ))
        }
        if running == .claude {
            choices.append(ChatDestination(
                agent: running.rawValue, account: "spare", no: "Same login as \(account).", fix: "The limits are the same."
            ))
        }
        for agent in chat.handoffTargets {
            guard let first = chat.preferredAccount(for: agent) else { continue }
            choices.append(ChatDestination(
                agent: agent.rawValue, account: first.lowercased(), login: "alice@work.example",
                meters: agent == .codex ? [PhoneMeter(account: first.lowercased(), window: "wk", percent: 0)] : []
            ))
        }
        let state = chat.needsAnswer ? "asks" : (chat.working ? "works" : "rests")
        return ChatDestinations(
            pane: "demo", choices: choices,
            now: ChatDestination(
                agent: running.rawValue, account: account, login: login(account),
                meters: meters(account, week: 84, out: now.addingTimeInterval(2 * day))
            ),
            state: state
        )
    }

    /// The agent and the account that carry the demo's session. A tap opens the hand off's
    /// sheet; while a hand off waits for the turn's end, a tap offers to drop it.
    private var agentChip: some View {
        let card = handoffCard
        let waits = card?.waits == true
        return ChatAgentChip(
            agent: chat.harness.rawValue, title: chat.account.lowercased(),
            waits: waits ? HandoffCardModel.waitLine : nil
        ) {
            if waits {
                droppingHandoff = true
            } else {
                openHandoff()
            }
        }
        .disabled(card.map { !$0.waits && !$0.failed } ?? false)
        .confirmationDialog(card?.title ?? "", isPresented: $droppingHandoff, titleVisibility: .visible) {
            if let drop = card?.buttons.first(where: { $0.act == .drop }) {
                Button(drop.title) { act(.drop) }
            }
            Button("Cancel", role: .cancel) {}
        }
    }

    @ViewBuilder private var handoffSheet: some View {
        if let model = sheet {
            HandoffSheet(
                model: Binding(get: { sheet ?? model }, set: { sheet = $0 }),
                onStart: { start in
                    sheetShown = false
                    begin(start)
                },
                onShowQuestion: { sheetShown = false },
                onCancel: { sheetShown = false }
            )
        }
    }

    /// Opens the sheet on the demo's choices, with `pick` picked when it takes a pick.
    private func openHandoff(to pick: HandoffEnd? = nil) {
        composing = false
        var model = HandoffSheetModel(destinations, session: "api-fix", host: "desk", now: Date())
        if let end = pick, let row = model.choices.first(where: {
            $0.destination.agent == end.agent && $0.destination.account == end.account
        }) {
            model.pick(row)
        }
        sheet = model
        sheetShown = true
    }

    /// The sheet's button: the hand off gets its record. It waits at step 0 for the end of a
    /// turn that runs, else it plays from step 1.
    private func begin(_ start: HandoffSheetModel.Start) {
        let from = HandoffEnd(agent: chat.harness.rawValue, account: chat.account.lowercased())
        let to = HandoffEnd(agent: start.destination.agent, account: start.destination.account)
        let next = HandoffRecord(
            id: "demo-handoff", pane: "demo", name: "api-fix", from: from, to: to,
            kind: from.agent == to.agent ? HandoffRecord.accountKind : HandoffRecord.agentKind,
            step: 0, at: Date()
        )
        if chat.working, start.when == ChatHandoff.after {
            handoffPlay?.cancel()
            record = next
        } else {
            play(next, from: 1)
        }
    }

    /// Plays the record's steps, each for a moment, as a host's list would show them. Then the
    /// new agent is up; with `-demoHandoffFails` its start fails instead.
    private func play(_ start: HandoffRecord, from first: Int) {
        handoffPlay?.cancel()
        handoffPlay = Task {
            var next = start
            next.err = ""
            next.lines = []
            for step in first...3 {
                next.step = step
                record = next
                try? await Task.sleep(for: Self.stepTime)
                if Task.isCancelled { return }
            }
            if Self.failsStart {
                next.err = "the pane's command ended"
                next.lines = ["$ \(next.to.agent)", "\(next.to.agent): not signed in. Run \(next.to.agent) login."]
                record = next
            } else {
                arrive(next)
            }
        }
    }

    /// The new agent is up: the record ends, and the chat says who carries the session on.
    private func arrive(_ ended: HandoffRecord) {
        record = nil
        let line = HandoffCardModel.arrival(ended, at: Date())
        if ended.kind == HandoffRecord.accountKind {
            guard let next = chat.harness.accounts.first(where: { $0.lowercased() == ended.to.account }) else { return }
            chat.move(to: next)
        } else {
            guard let agent = ChatDemo.Harness(rawValue: ended.to.agent) else { return }
            chat.handoff(to: agent, account: agent.accounts.first { $0.lowercased() == ended.to.account })
        }
        arrivals[chat.entries.count - 1] = line
    }

    /// A button of the hand off's card.
    private func act(_ act: HandoffCardModel.Act) {
        guard let live = record else { return }
        switch act {
        case .drop, .restart:
            handoffPlay?.cancel()
            record = nil
        case .now:
            play(live, from: 2)
        case .retry:
            openHandoff(to: live.to)
        case .terminal:
            break
        }
    }

    private func pick(_ title: String, selected: Bool, agent: ChatDemo.Harness? = nil, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 8) {
                if let agent { ChatAgentMark(agent: agent.rawValue) }
                Text(title)
                Spacer()
                if selected { Image(systemName: "checkmark").accessibilityHidden(true) }
            }
            .padding(.horizontal, 8)
            .frame(minHeight: 39)
            .background(selected ? Theme.wash : Color.clear, in: RoundedRectangle(cornerRadius: 6))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    private static func preview(_ kind: String) -> String {
        switch kind {
        case "permission": "Agent asks a permission"
        case "question": "Agent asks two questions"
        case "plan": "Agent shows its plan"
        case "trust": "Agent asks to trust the folder"
        default: "Agent shows a menu"
        }
    }

    /// The demo session, its change and its pull request, as a host's full destinations name them.
    private static let session = "api-fix"
    private static let change = ChatChange(
        branch: "fix/retry-policy", base: "main", head: "3f9a2c1d", files: 3, added: 14, removed: 3, comments: 0
    )

    private var sidebar: SessionSidebarModel {
        let running = ChatDestination(
            agent: chat.harness.rawValue, account: chat.account.lowercased(), login: "alice@work.example · Max",
            meters: [PhoneMeter(account: chat.account, window: "5h", percent: 25), PhoneMeter(account: chat.account, window: "wk", percent: 84)]
        )
        let pull = ChatPullRequest(
            repo: "acme/hearth", number: 24, title: "Retry timeouts only", url: "", status: "Checks passed · Review requested", failed: nil
        )
        return SessionSidebarModel(
            name: Self.session, agent: chat.harness.rawValue,
            destinations: ChatDestinations(pane: "%1", choices: [], pullRequests: [pull], now: running, state: "rests", change: Self.change, ship: ship),
            reviewer: openReview != nil ? .here : .elsewhere("Review on the iPhone · or the console")
        )
    }

    /// The demo session's place in SHIP, for the UI tests: `-demoShip` is the first of its
    /// repository, `-demoShipSecond` waits for another. Nil without them.
    private static var demoShip: ChatShip? {
        #if DEBUG
        let arguments = ProcessInfo.processInfo.arguments
        let second = arguments.contains("-demoShipSecond")
        guard second || arguments.contains("-demoShip") else { return nil }
        var s = ChatShip()
        (s.isIn, s.place, s.why, s.can, s.first) = (true, second ? 2 : 1, "it can merge now", true, !second)
        (s.repo, s.number, s.title, s.base, s.head) = ("acme/hearth", 24, "Retry timeouts only", "main", "3f9a2c1d7788")
        s.word = "merge?"
        s.checks = "30 checks passed"
        s.after = second ? "docs" : ""
        return s
        #else
        return nil
        #endif
    }

    private func take(_ next: SessionSidebarModel.NextAct) {
        switch next {
        case .review, .send: openDemoReview(next)
        case .merge: merge = ship.flatMap { ShipMerge(session: Self.session, id: "a3c65041dd67", pane: "%1", ship: $0) }
        case .sendFailure: shipNote = "The failure went to " + Self.session
        }
    }

    /// Opens the review of api-fix, the demo session (its phone id in the demo's list).
    private func openDemoReview(_ act: SessionSidebarModel.NextAct) {
        openReview?(
            ReviewCard.session(id: "a3c65041dd67", pane: "%1", name: Self.session, branch: Self.change.branch),
            act.place(head: Self.change.head)
        )
        #if os(iOS)
        contextOpen.wrappedValue = false
        #endif
    }

    private var context: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                SessionSidebarSections(
                    model: sidebar, agentMark: chat.harness.rawValue,
                    onNext: { take($0) },
                    onQueue: { on in
                        ship?.isIn = on
                        ship?.canAdd = !on
                        ship?.can = on
                        ship?.place = on ? 1 : 0
                        shipNote = on ? "Added to SHIP" : "Taken out of SHIP"
                    },
                    note: shipNote
                ) {
                    Button {
                        openHandoff()
                        #if os(iOS)
                        contextOpen.wrappedValue = false
                        #endif
                    } label: {
                        Text("Hand off")
                            .frame(minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.borderless)
                    .disabled(chat.needsAnswer || record != nil)
                    .accessibilityIdentifier("chat-context-handoff")
                }
                Divider()
                Toggle("Resume automatically", isOn: $chat.autoResume)
                Menu("Preview a session state") {
                    ForEach(ChatDemo.prompts, id: \.kind) { prompt in
                        Button(Self.preview(prompt.kind)) {
                            promptPhase = .open
                            chat.ask(prompt)
                            #if os(iOS)
                            contextOpen.wrappedValue = false
                            #endif
                        }
                    }
                    Button("Agent works through its todo list") {
                        workTodo()
                        #if os(iOS)
                        contextOpen.wrappedValue = false
                        #endif
                    }
                    Button("Agent asks a question") {
                        chat.askQuestion()
                        #if os(iOS)
                        contextOpen.wrappedValue = false
                        #endif
                    }
                    Button("Account reaches its limit") {
                        chat.reachLimit()
                        #if os(iOS)
                        contextOpen.wrappedValue = false
                        #endif
                    }
                }
                .disabled(chat.needsAnswer || chat.atLimit)
            }
            .padding(16)
        }
        .background(Theme.bg)
    }
}
