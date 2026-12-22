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

struct ChatDemoView: View {
    @Binding var chat: ChatDemo
    var contextVisibility: Binding<Bool>? = nil
    @FocusState private var composing: Bool
    @State private var choosingHarness = false
    @State private var destination: ChatDemo.Harness?
    @State private var account: String?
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
                            row(chat.entries[index], last: index == chat.entries.count - 1)
                        }
                        if let prompt = chat.prompt {
                            ChatPromptCard(prompt: prompt, phase: promptPhase) { option, line, confirmed in
                                choose(option, typed: line, confirmed: confirmed)
                            } onPick: { choices in
                                answerPrompt(PhoneAnswer(id: prompt.ask, choices: choices).words(prompt.questions))
                            }
                            .transition(.asymmetric(insertion: arrival, removal: .opacity))
                        }
                        if choosingHarness { handoff }
                        Color.clear.frame(height: 1).id("composer-edge")
                    }
                    .frame(maxWidth: 620, alignment: .leading)
                    .padding(16)
                    .frame(maxWidth: .infinity)
                }
                .defaultScrollAnchor(.bottom)
                .animation(motion, value: chat.prompt)
                .animation(motion, value: chat.entries.count)
                .onChange(of: chat.entries.count) { _, _ in reader.scrollTo("composer-edge", anchor: .bottom) }
                .onChange(of: chat.prompt) { _, prompt in
                    if prompt != nil { reader.scrollTo("composer-edge", anchor: .bottom) }
                }
                .onChange(of: choosingHarness) { _, open in
                    if open { reader.scrollTo("composer-edge", anchor: .bottom) }
                }
                .onChange(of: destination) { _, _ in
                    if choosingHarness { reader.scrollTo("composer-edge", anchor: .bottom) }
                }
            }
            if chat.atLimit {
                HStack {
                    Text("Account limit reached").foregroundStyle(Theme.muted)
                    if let next = chat.preferredAccount(for: chat.harness) {
                        Button("Resume with \(next)") { chat.resumeAfterLimit() }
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
            Label("Resumed with \(harness.name) · \(account)", systemImage: "arrow.clockwise")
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
            TextField(chat.mode?.placeholder ?? "Message or type / for skills", text: $chat.draft, axis: .vertical)
                .textFieldStyle(.plain)
                .lineLimit(1...4)
                .focused($composing)
                .padding(.horizontal, 8)
                .accessibilityLabel(chat.mode?.placeholder ?? "Message")
                .accessibilityIdentifier("chat-draft")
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
                Button {
                    if choosingHarness { closeHandoff() } else { openHandoff() }
                } label: {
                    HStack(spacing: 5) {
                        ChatAgentMark(agent: chat.harness.rawValue)
                        Text(chat.harness.name).lineLimit(1)
                        Text(chat.account).lineLimit(1).foregroundStyle(Theme.muted)
                        Image(systemName: "arrow.left.arrow.right").imageScale(.small)
                    }
                    .font(.caption)
                    .padding(.horizontal, 6)
                    .frame(minHeight: 44)
                    .background(Theme.wash, in: RoundedRectangle(cornerRadius: 6))
                }
                .accessibilityLabel("Hand off, current agent \(chat.harness.name), \(chat.account)")
                .accessibilityIdentifier("chat-harness")
                Button {
                    if chat.send() {
                        command = false
                        let turn = chat.turn
                        Task {
                            try? await Task.sleep(for: .seconds(2))
                            chat.endTurn(turn)
                        }
                    }
                } label: {
                    Image(systemName: "arrow.up")
                        .font(.body.weight(.semibold))
                        .frame(width: 44, height: 44)
                        .background(Theme.wash, in: RoundedRectangle(cornerRadius: 6))
                }
                .foregroundStyle(Theme.accent)
                .disabled(!chat.canSend || choosingHarness || commandPrefix != nil)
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

    private var handoff: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text("Hand off this conversation").font(.headline)
            ForEach(chat.handoffTargets, id: \.self) { agent in
                pick(agent.name, selected: destination == agent, agent: agent) {
                    destination = agent
                    account = chat.preferredAccount(for: agent)
                }
                .disabled(chat.eligibleAccounts(for: agent).isEmpty)
                .accessibilityIdentifier("chat-target-\(agent.rawValue)")
            }
            if let destination {
                Text("Account").font(.footnote).foregroundStyle(Theme.muted)
                ForEach(chat.eligibleAccounts(for: destination), id: \.self) { candidate in
                    pick(candidate, selected: account == candidate) { account = candidate }
                }
            }
            HStack {
                Button("Cancel") { closeHandoff() }
                    .keyboardShortcut(.cancelAction)
                Spacer(minLength: 4)
                Button(destination.map { "Continue with \($0.name) · \(account ?? "")" } ?? "Choose an agent") {
                    guard let destination, let account else { return }
                    chat.handoff(to: destination, account: account)
                    closeHandoff()
                }
                .buttonStyle(.borderedProminent)
                .tint(Theme.accent)
                .disabled(account == nil)
                .accessibilityIdentifier("chat-confirm-handoff")
            }
        }
        .padding(12)
        .overlay { RoundedRectangle(cornerRadius: 8).strokeBorder(Theme.hair).allowsHitTesting(false) }
    }

    private func openHandoff() {
        composing = false
        choosingHarness = true
    }

    private func closeHandoff() {
        choosingHarness = false
        destination = nil
        account = nil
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

    private var context: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                Text("Current agent").font(.headline)
                ForEach(ChatDemo.Harness.allCases, id: \.self) { agent in
                    let account = agent == chat.harness ? chat.account : chat.preferredAccount(for: agent)
                    pick(agent.name + (account.map { " · " + $0 } ?? ""), selected: agent == chat.harness, agent: agent) {
                        closeHandoff()
                        chat.handoff(to: agent, resume: true)
                    }
                    .disabled(chat.needsAnswer || account == nil)
                }
                Divider()
                Text("Pull requests").font(.headline)
                DisclosureGroup("#24 Retry timeouts only") {
                    Text("fix/retry-policy → main").foregroundStyle(Theme.muted)
                    Text("Checks passed · Review requested")
                }
                Divider()
                Toggle("Resume automatically", isOn: $chat.autoResume)
                Menu("Preview a session state") {
                    ForEach(ChatDemo.prompts, id: \.kind) { prompt in
                        Button(Self.preview(prompt.kind)) {
                            closeHandoff()
                            promptPhase = .open
                            chat.ask(prompt)
                            #if os(iOS)
                            contextOpen.wrappedValue = false
                            #endif
                        }
                    }
                    Button("Agent works through its todo list") {
                        closeHandoff()
                        workTodo()
                        #if os(iOS)
                        contextOpen.wrappedValue = false
                        #endif
                    }
                    Button("Agent asks a question") {
                        closeHandoff()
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
