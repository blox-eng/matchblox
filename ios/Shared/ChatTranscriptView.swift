import MatchbloxKit
import SwiftUI

struct ChatTranscriptView: View {
    let core: HostLinkCore
    let session: String
    let machine: String?
    var agent: String? = nil
    var visible = true
    var contextVisibility: Binding<Bool>? = nil
    var refreshRequest = 0
    var onReloadAvailability: (Bool) -> Void = { _ in }
    var onOpenTerminal: (() -> Void)? = nil
    var onHandoff: (String, String) -> Void = { _, _ in }

    @State private var transcript: ChatTranscript?
    @State private var issue: String?
    @State private var loading = true
    @State private var revision = 0
    @State private var localContext = false
    @State private var readError: ChatReadError?
    @State private var operationNeedsUpdate = false
    @State private var reviews: ReviewSnapshot?
    @State private var currentID: String?
    @State private var currentAgent: String?
    @State private var prior: [ChatTranscript] = []
    @State private var draft = ""
    @State private var operationIssue: String?
    @State private var operationInProgress = false
    @State private var choosingDestination = false
    @State private var destinations: ChatDestinations?
    @State private var destination: ChatDestination?
    @State private var waitingFor: ChatDestination?
    @State private var handoffSourceID: String?
    @State private var pendingSelectedSession: String?
    @State private var asked: PhoneAsk?
    @State private var followsLatest = true
    @State private var hasNewMessages = false
    @State private var jumpToLatest = 0
    @State private var needsPermission = false
    @State private var answers: [Int: PhoneChoice] = [:]
    @State private var answeredID: String?

    private var activeID: String { handoffSourceID ?? currentID ?? session }
    private var needsAnswer: Bool { asked != nil || needsPermission }

    private var contextOpen: Binding<Bool> { contextVisibility ?? $localContext }
    private var canReload: Bool { visible && readError?.canRetry == true }

    var body: some View {
        VStack(spacing: 0) {
            if contextVisibility == nil {
                HStack {
                    Spacer()
                    if canReload {
                        Button { revision += 1 } label: {
                            Image(systemName: "arrow.clockwise").frame(width: 44, height: 44)
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel("Reload chat")
                    }
                    ChatContextButton(isOpen: contextOpen)
                }
                Divider()
            }
            ChatContextLayout(isOpen: contextOpen) {
                transcriptPane
            } context: {
                context
            }
        }
        .onChange(of: refreshRequest) { _, _ in
            if canReload { revision += 1 }
        }
        .onChange(of: session) { _, next in
            if handoffSourceID == nil {
                followSelectedSession(next)
            } else {
                pendingSelectedSession = next
            }
        }
        .onChange(of: canReload, initial: true) { _, available in onReloadAvailability(available) }
        .background(Theme.bg)
        .foregroundStyle(Theme.fg)
        .task(id: visible ? revision : nil) {
            guard visible else { return }
            while !Task.isCancelled {
                if waitingFor != nil { await followHandoff() }
                if Task.isCancelled { break }
                if waitingFor == nil { await read() }
                try? await Task.sleep(for: readError?.requiresHostUpdate == true ? .seconds(30) : .seconds(2))
            }
        }
        .task(id: session) {
            reviews = nil
            for await snapshot in core.reviewFeed() {
                if Task.isCancelled { break }
                reviews = snapshot
                await readQuestion()
            }
        }
        .task(id: visible && contextOpen.wrappedValue ? activeID : nil) {
            guard visible, contextOpen.wrappedValue else { return }
            let id = activeID
            while !Task.isCancelled {
                if !operationInProgress && waitingFor == nil {
                    do {
                        let next = try await core.chatDestinations(id: id, machine: machine)
                        if !Task.isCancelled, id == activeID {
                            destinations = next
                            if operationNeedsUpdate {
                                operationIssue = nil
                                operationNeedsUpdate = false
                            }
                        }
                    } catch {
                        if !Task.isCancelled, id == activeID, destinations == nil { showOperationError(error) }
                    }
                }
                try? await Task.sleep(for: .seconds(30))
            }
        }
    }

    private var transcriptPane: some View {
        VStack(spacing: 0) {
            if let issue {
                chatNotice(issue, terminalFallback: readError?.requiresHostUpdate == true)
            }
            if !prior.isEmpty || transcript?.messages.isEmpty == false || choosingDestination || needsAnswer {
                messages
            } else if loading && transcript == nil {
                ProgressView()
                    .accessibilityLabel("Reading transcript")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if issue == nil {
                Text("There are no messages yet.")
                    .foregroundStyle(Theme.muted)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                Spacer()
            }
            if let operationIssue {
                chatNotice(operationIssue, terminalFallback: operationNeedsUpdate)
            }
            if waitingFor != nil {
                Text("Waiting for the next agent…")
                    .font(.footnote)
                    .foregroundStyle(Theme.muted)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 12)
            }
            if !needsAnswer && readError?.requiresHostUpdate != true {
                composer.fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    private func chatNotice(_ message: String, terminalFallback: Bool) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(message).foregroundStyle(Theme.muted)
            if terminalFallback, let onOpenTerminal {
                Button("Open Terminal", action: onOpenTerminal)
                    .frame(minHeight: 44)
                    .accessibilityIdentifier("chat-terminal-fallback")
            }
        }
        .font(.footnote)
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, 16)
        .padding(.vertical, 8)
    }

    private func showOperationError(_ error: Error) {
        operationIssue = error.localizedDescription
        operationNeedsUpdate = (error as? ChatReadError)?.requiresHostUpdate == true
        if operationNeedsUpdate { contextOpen.wrappedValue = false }
    }

    private var context: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                if let agent = currentAgent ?? transcript?.agent ?? agent {
                    Text("Current agent").font(.headline)
                    HStack {
                        ChatAgentMark(agent: agent)
                        Text(AgentMark.name(agent) ?? agent)
                    }
                }
                if let destinations {
                    ForEach(destinations.choices, id: \.self) { choice in
                        Button(destinationTitle(choice)) { Task { await handoff(choice) } }
                            .buttonStyle(.borderless)
                            .disabled(operationInProgress || waitingFor != nil || needsAnswer)
                    }
                } else {
                    Button("Load handoff destinations") { Task { await loadDestinations() } }
                        .disabled(operationInProgress)
                }
                Text("Pull requests").font(.headline)
                if let pulls = destinations?.pullRequests {
                    ForEach(pulls, id: \.self) { pr in
                        VStack(alignment: .leading, spacing: 4) {
                            let title = "#\(pr.number) · \(pr.title)"
                            if let url = pr.webURL { Link(title, destination: url) }
                            else { Text(title) }
                            Text(pr.repo).foregroundStyle(Theme.muted)
                            Text(pr.status).foregroundStyle(Theme.muted)
                            if let failed = pr.failed { Text(failed).foregroundStyle(Theme.neg) }
                        }
                        .font(.footnote)
                    }
                }
                if let reviews {
                    let cards = reviews.reviews.filter { $0.id == activeID }
                    if cards.isEmpty, destinations?.pullRequests?.isEmpty != false {
                        Text("No review activity for this session.")
                            .foregroundStyle(Theme.muted)
                    }
                    ForEach(Array(cards.enumerated()), id: \.offset) { _, card in
                        DisclosureGroup(card.number.map { "#\($0) · \(card.branch)" } ?? card.branch) {
                            Text(card.line).frame(maxWidth: .infinity, alignment: .leading)
                            ForEach(card.why, id: \.self) { Text($0).foregroundStyle(Theme.muted) }
                        }
                        .font(.footnote)
                    }
                } else {
                    ProgressView().accessibilityLabel("Reading review activity")
                }
            }
            .padding(16)
        }
        .background(Theme.bg)
    }

    private var messages: some View {
        ScrollViewReader { reader in
            ScrollView {
                VStack(alignment: .leading, spacing: 22) {
                    ForEach(Array(prior.enumerated()), id: \.offset) { _, snapshot in
                        transcriptRows(snapshot)
                        Divider()
                    }
                    if let transcript { transcriptRows(transcript) }
                    if let asked { questionCard(asked) }
                    if needsPermission {
                        Text("Open Terminal to see the command and answer its permission prompt.")
                            .foregroundStyle(Theme.muted)
                    }
                    if choosingDestination && !needsAnswer { handoffChoices }
                    Color.clear.frame(height: 1).id("live-chat-end")
                }
                .frame(maxWidth: 620, alignment: .leading)
                .padding(22)
                .frame(maxWidth: .infinity)
            }
            .defaultScrollAnchor(.bottom)
            .onScrollPhaseChange { _, phase, context in
                if phase == .idle {
                    followsLatest = context.geometry.visibleRect.maxY >= context.geometry.contentSize.height - 44
                    if followsLatest { hasNewMessages = false }
                } else if phase == .interacting {
                    followsLatest = false
                }
            }
            .onChange(of: transcript) {
                guard transcript?.messages.isEmpty == false else { return }
                if followsLatest {
                    reader.scrollTo("live-chat-end", anchor: .bottom)
                } else {
                    hasNewMessages = true
                }
            }
            .onChange(of: jumpToLatest) {
                reader.scrollTo("live-chat-end", anchor: .bottom)
                followsLatest = true
                hasNewMessages = false
            }
            .overlay(alignment: .bottomTrailing) {
                if hasNewMessages {
                    Button("Jump to latest") { jumpToLatest += 1 }
                        .buttonStyle(.borderedProminent)
                        .tint(Theme.accent)
                        .padding(12)
                }
            }
            .onChange(of: choosingDestination) { _, open in
                if open { reader.scrollTo("live-chat-end", anchor: .bottom) }
            }
            .onChange(of: asked?.id) { _, id in
                if id != nil { reader.scrollTo("live-chat-end", anchor: .bottom) }
            }
        }
    }

    private func questionCard(_ ask: PhoneAsk) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            ForEach(Array(ask.questions.enumerated()), id: \.offset) { index, question in
                Text(question.question).font(.headline)
                ForEach(Array(question.options.enumerated()), id: \.offset) { optionIndex, option in
                    let number = optionIndex + 1
                    let selected = answers[index]?.picks.contains(number) == true
                    Button {
                        let picks = answers[index]?.picks ?? []
                        if question.multiSelect {
                            let next = selected ? picks.filter { $0 != number } : (picks + [number]).sorted()
                            answers[index] = PhoneChoice(picks: next, text: answers[index]?.text)
                        } else {
                            answers[index] = PhoneChoice(picks: [number])
                        }
                    } label: {
                        HStack(alignment: .top) {
                            Image(systemName: selected ? "checkmark.circle.fill" : "circle")
                            VStack(alignment: .leading, spacing: 2) {
                                Text(option.label)
                                if let description = option.description {
                                    Text(description).font(.footnote).foregroundStyle(Theme.muted)
                                }
                            }
                            Spacer(minLength: 0)
                        }
                        .padding(.vertical, 6)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityAddTraits(selected ? .isSelected : [])
                }
                TextField("Write an answer", text: Binding {
                    answers[index]?.text ?? ""
                } set: { text in
                    let line = text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? nil : text
                    answers[index] = PhoneChoice(picks: question.multiSelect ? answers[index]?.picks ?? [] : [], text: line)
                })
                .textFieldStyle(.roundedBorder)
            }
            Button("Send answer") { Task { await sendAnswer(ask) } }
                .buttonStyle(.borderedProminent)
                .tint(Theme.accent)
                .keyboardShortcut(.defaultAction)
                .disabled(operationInProgress || answeredID == ask.id || !ask.questions.indices.allSatisfy {
                    guard let answer = answers[$0] else { return false }
                    return !answer.picks.isEmpty || answer.text != nil
                })
        }
        .padding(12)
        .background(Theme.wash, in: RoundedRectangle(cornerRadius: 8))
    }

    private func readQuestion() async {
        let id = activeID
        let row = await core.chatSession(id: id)
        guard id == activeID, !Task.isCancelled else { return }
        let next = row?.ask.flatMap { $0.questions.isEmpty ? nil : $0 }
        if next?.id != asked?.id {
            answers = [:]
            answeredID = nil
        }
        asked = next
        needsPermission = row?.permits == true
    }

    private func sendAnswer(_ ask: PhoneAsk) async {
        guard !operationInProgress, asked?.id == ask.id, answeredID != ask.id else { return }
        let choices = ask.questions.indices.compactMap { answers[$0] }
        guard choices.count == ask.questions.count else { return }
        operationInProgress = true
        operationIssue = nil
        defer { operationInProgress = false }
        do {
            try await core.answerChat(PhoneAnswer(id: ask.id, choices: choices), id: activeID, machine: machine)
            answeredID = ask.id
        } catch {
            showOperationError(error)
        }
    }

    @ViewBuilder private func transcriptRows(_ transcript: ChatTranscript) -> some View {
        if transcript.truncated == true {
            Text("Showing recent messages").font(.footnote).foregroundStyle(Theme.muted)
        }
        ForEach(transcript.messages.indices, id: \.self) { index in
            let message = transcript.messages[index]
            ChatMessageView(author: author(message, agent: transcript.agent),
                            agent: message.role == "assistant" ? transcript.agent : nil,
                            isUser: message.role == "user", text: message.text)
        }
    }

    private var composer: some View {
        HStack(spacing: 8) {
            TextField("Message", text: $draft)
                .textFieldStyle(.roundedBorder)
                .onSubmit { Task { await send() } }
            Button {
                if choosingDestination {
                    choosingDestination = false
                    destination = nil
                } else {
                    choosingDestination = true
                    Task { await loadDestinations() }
                }
            } label: {
                Image(systemName: "arrow.left.arrow.right").frame(minWidth: 36, minHeight: 44)
            }
            .accessibilityLabel("Hand off")
            Button {
                Task { await send() }
            } label: {
                Image(systemName: "arrow.up").frame(minWidth: 36, minHeight: 44)
            }
            .disabled(draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            .accessibilityLabel("Send message")
        }
        .buttonStyle(.plain)
        .disabled(operationInProgress || waitingFor != nil)
        .padding(.horizontal, 12)
    }

    private var handoffChoices: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Hand off this conversation").font(.headline)
            if let destinations {
                if destinations.choices.isEmpty {
                    Text("No other agents are available on this host.").foregroundStyle(Theme.muted)
                }
                ForEach(destinations.choices, id: \.self) { choice in
                    Button { destination = choice } label: {
                        HStack {
                            ChatAgentMark(agent: choice.agent)
                            Text(destinationTitle(choice))
                            Spacer()
                            if destination == choice { Image(systemName: "checkmark") }
                        }
                    }
                    .buttonStyle(.plain)
                    .accessibilityAddTraits(destination == choice ? .isSelected : [])
                }
            }
            HStack {
                Button("Cancel") {
                    choosingDestination = false
                    destination = nil
                }
                Spacer()
                if let destination {
                    Button("Continue with " + destinationTitle(destination)) {
                        Task { await handoff(destination) }
                    }
                    .buttonStyle(.borderedProminent)
                    .tint(Theme.accent)
                }
            }
        }
        .disabled(operationInProgress)
        .padding(12)
        .background(Theme.wash, in: RoundedRectangle(cornerRadius: 8))
    }

    private func destinationTitle(_ choice: ChatDestination) -> String {
        (AgentMark.name(choice.agent) ?? choice.agent) + " · " + choice.account
    }

    private func loadDestinations() async {
        guard !operationInProgress, waitingFor == nil else { return }
        operationInProgress = true
        operationIssue = nil
        defer { operationInProgress = false }
        do {
            destinations = try await core.chatDestinations(id: activeID, machine: machine)
        } catch {
            showOperationError(error)
        }
    }

    private func handoff(_ choice: ChatDestination) async {
        guard !operationInProgress, waitingFor == nil, !needsAnswer else { return }
        let sourceID = activeID
        handoffSourceID = sourceID
        operationInProgress = true
        operationIssue = nil
        defer { operationInProgress = false }
        do {
            try await core.handoffChat(to: choice, id: sourceID, machine: machine)
            waitingFor = choice
            choosingDestination = false
            destination = nil
            #if os(iOS)
            contextOpen.wrappedValue = false
            #endif
            await followHandoff()
        } catch {
            handoffSourceID = nil
            if let pendingSelectedSession { followSelectedSession(pendingSelectedSession) }
            pendingSelectedSession = nil
            showOperationError(error)
        }
    }

    private func followSelectedSession(_ next: String) {
        guard currentID != next else { return }
        if let transcript, !transcript.messages.isEmpty { prior.append(transcript) }
        currentID = next
        currentAgent = nil
        transcript = nil
        destinations = nil
        destination = nil
        issue = nil
        readError = nil
        revision += 1
    }

    private func followHandoff() async {
        guard let waitingFor, let pane = destinations?.pane,
              let successor = await core.chatSuccessor(of: activeID, pane: pane, on: machine, agent: waitingFor.agent),
              !Task.isCancelled,
              self.waitingFor != nil else { return }
        if let transcript { prior.append(transcript) }
        transcript = nil
        currentID = successor
        handoffSourceID = nil
        pendingSelectedSession = nil
        currentAgent = waitingFor.agent
        self.waitingFor = nil
        destinations = nil
        issue = nil
        readError = nil
        onHandoff(successor, waitingFor.agent)
        await readQuestion()
        revision += 1
    }

    private func send() async {
        let line = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !line.isEmpty, !operationInProgress, waitingFor == nil, !needsAnswer else { return }
        operationInProgress = true
        operationIssue = nil
        defer { operationInProgress = false }
        do {
            try await core.sendChat(line, id: activeID, machine: machine)
            if draft.trimmingCharacters(in: .whitespacesAndNewlines) == line { draft = "" }
            followsLatest = true
            jumpToLatest += 1
            revision += 1
        } catch {
            showOperationError(error)
        }
    }

    private func author(_ message: ChatTranscript.Message, agent: String) -> String {
        switch message.role {
        case "user": "You"
        case "assistant": AgentMark.name(agent) ?? agent
        default: "Another session"
        }
    }

    private func read() async {
        let id = activeID
        if let agent = currentAgent ?? agent, !ChatTranscript.supports(agent: agent) {
            issue = "Transcript reading is unavailable for " + (AgentMark.name(agent) ?? agent) + "."
            readError = nil
            loading = false
            return
        }
        loading = true
        defer { loading = false }
        do {
            let next = try await core.chatTranscript(id: id, machine: machine)
            guard !Task.isCancelled, id == activeID, waitingFor == nil else { return }
            transcript = next
            issue = nil
            readError = nil
        } catch {
            guard !Task.isCancelled, id == activeID, waitingFor == nil else { return }
            if error.localizedDescription == "This session has no transcript yet" {
                issue = nil
                readError = nil
            } else {
                issue = error.localizedDescription
                readError = error as? ChatReadError
            }
        }
    }
}


struct ChatContextButton: View {
    @Binding var isOpen: Bool

    var body: some View {
        Button { isOpen.toggle() } label: {
            Image(systemName: "sidebar.right")
                .frame(width: 44, height: 44)
                .background(isOpen ? Theme.wash : Color.clear, in: RoundedRectangle(cornerRadius: 8))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .foregroundStyle(Theme.accent)
        .accessibilityLabel(isOpen ? "Hide conversation details" : "Show conversation details")
        .accessibilityAddTraits(isOpen ? .isSelected : [])
        .accessibilityIdentifier("chat-context")
    }
}

struct ChatContextLayout<Conversation: View, Context: View>: View {
    @Binding var isOpen: Bool
    @ViewBuilder var conversation: () -> Conversation
    @ViewBuilder var context: () -> Context

    var body: some View {
        GeometryReader { proxy in
            let compact = proxy.size.width < 580
            let width = min(280, proxy.size.width * 0.78)
            HStack(spacing: 0) {
                conversation()
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .accessibilityHidden(compact && isOpen)
                if isOpen && !compact { sidebar(width) }
            }
            .overlay(alignment: .trailing) {
                if isOpen && compact {
                    HStack(spacing: 0) {
                        Button { isOpen = false } label: {
                            Theme.bg.opacity(0.55).contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityHidden(true)
                        sidebar(width)
                    }
                }
            }
        }
    }

    private func sidebar(_ width: CGFloat) -> some View {
        context()
            .frame(width: width)
            .frame(maxHeight: .infinity, alignment: .top)
            .background(Theme.bg)
            .overlay(alignment: .leading) { Rectangle().fill(Theme.hair).frame(width: 1) }
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("chat-context-sidebar")
    }
}

struct ChatMessageView: View {
    let author: String
    let agent: String?
    let isUser: Bool
    let text: String

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                if let agent {
                    ChatAgentMark(agent: agent)
                        .accessibilityRepresentation { Text(author) }
                } else {
                    Text(author).font(.footnote.weight(.semibold))
                }
            }
            .foregroundStyle(Theme.muted)
            Text(text)
                .font(.body)
                .lineSpacing(3)
                .textSelection(.enabled)
        }
        .padding(isUser ? 12 : 0)
        .background(isUser ? Theme.wash : Color.clear, in: RoundedRectangle(cornerRadius: 12))
        .frame(maxWidth: .infinity, alignment: isUser ? .trailing : .leading)
    }
}

struct ChatAgentMark: View {
    let agent: String

    var body: some View {
        if let asset = AgentMark.asset(agent) {
            Image(asset)
                .renderingMode(.template)
                .resizable()
                .scaledToFit()
                .frame(width: 14, height: 14)
                .accessibilityHidden(true)
        }
    }
}
