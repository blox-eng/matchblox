import MatchbloxKit
import SwiftUI
#if os(iOS)
import UIKit
#elseif os(macOS)
import AppKit
#endif

/// A Claude Code or Codex session as a chat: its entries as its machine streams them, each
/// message sent from here until the transcript has it, and dots while the agent works.
struct ChatTranscriptView: View {
    let core: HostLinkCore
    let session: String
    let machine: String?
    /// The newest entries the open asks for: Pocket 40, the Mac 300.
    let n: Int
    var agent: String? = nil
    var visible = true
    var contextVisibility: Binding<Bool>? = nil
    var refreshRequest = 0
    var onReloadAvailability: (Bool) -> Void = { _ in }
    var onOpenTerminal: (() -> Void)? = nil
    var onHandoff: (String, String) -> Void = { _, _ in }

    static let needsUpdate = "This machine needs a matchblox update to show chat."

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var feed: ChatFeed?
    /// The chat opens the first time it shows, and stays open while the screen does.
    @State private var opened = false
    @State private var revision = 0
    @State private var localContext = false
    @State private var operationNeedsUpdate = false
    @State private var reviews: ReviewSnapshot?
    @State private var currentID: String?
    @State private var currentAgent: String?
    @State private var draft = ""
    @State private var sent = 0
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
    @State private var askedOlder = false
    /// A web link in the chat, shown in full before it opens.
    @State private var linkToOpen: URL?
    /// New entries spring in once the first window has shown.
    @State private var animatesEntries = false
    @State private var needsPermission = false
    @State private var answers: [Int: PhoneChoice] = [:]
    @State private var answeredID: String?

    private var activeID: String { handoffSourceID ?? currentID ?? session }
    private var needsAnswer: Bool { asked != nil || needsPermission }

    private var contextOpen: Binding<Bool> { contextVisibility ?? $localContext }
    private var canReload: Bool {
        guard visible, case .failed? = feed?.state else { return false }
        return true
    }

    /// A new entry springs up from below; with Reduce Motion it fades in.
    private var entryMotion: Animation {
        reduceMotion ? .easeInOut(duration: 0.2) : .spring(response: 0.35, dampingFraction: 0.85)
    }

    private var entryTransition: AnyTransition {
        reduceMotion ? .opacity : .move(edge: .bottom).combined(with: .opacity)
    }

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
                conversation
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
        .onChange(of: visible, initial: true) { _, shown in
            if shown { opened = true }
        }
        .background(Theme.bg)
        .foregroundStyle(Theme.fg)
        .task(id: opened ? "\(activeID)#\(revision)" : nil) {
            guard opened else { return }
            await follow(activeID)
        }
        .task(id: session) {
            reviews = nil
            for await snapshot in core.reviewFeed() {
                if Task.isCancelled { break }
                reviews = snapshot
                if waitingFor != nil { await followHandoff() }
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

    /// Opens the session's chat and follows it, a tick a second for the feed's waits, until the
    /// view leaves or the session changes. Leaving forgets every entry.
    private func follow(_ id: String) async {
        let next = ChatFeed(n: n, link: core.chatLink(id: id, machine: machine))
        feed = next
        animatesEntries = false
        next.session(busy: await core.chatSession(id: id)?.busy ?? false)
        let frames = Task {
            for await frame in await core.openChat(id: id, host: machine, n: n) {
                next.receive(frame)
            }
        }
        while !Task.isCancelled {
            try? await Task.sleep(for: .seconds(1))
            next.tick()
        }
        frames.cancel()
        next.close()
    }

    private var conversation: some View {
        VStack(spacing: 0) {
            if let feed, !feed.entries.isEmpty || !feed.sending.isEmpty || feed.working || choosingDestination || needsAnswer {
                messages(feed)
                if let line = stateLine(feed.state) {
                    chatNotice(line, terminalFallback: true)
                }
            } else {
                placeholder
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
            if !needsAnswer && feed?.state != .needsUpdate {
                composer.fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    /// The words of a chat that cannot show: nil while it can.
    private func stateLine(_ state: ChatFeed.State) -> String? {
        switch state {
        case .failed(let words): return words
        case .needsUpdate: return Self.needsUpdate
        case .loading, .live, .empty: return nil
        }
    }

    /// The chat before its first entry: opening, empty, or the words of why it cannot show.
    @ViewBuilder private var placeholder: some View {
        let state = feed?.state ?? .loading
        VStack(spacing: 12) {
            switch state {
            case .loading, .live:
                Text("Opening chat…").foregroundStyle(Theme.muted)
            case .empty:
                Text("No messages yet. Say something below.").foregroundStyle(Theme.muted)
            case .failed, .needsUpdate:
                Text(stateLine(state) ?? "").foregroundStyle(Theme.muted)
                if let onOpenTerminal {
                    Button("Open terminal", action: onOpenTerminal)
                        .frame(minHeight: 44)
                        .accessibilityIdentifier("chat-terminal-fallback")
                }
            }
        }
        .multilineTextAlignment(.center)
        .padding(24)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("chat-state")
    }

    private func chatNotice(_ message: String, terminalFallback: Bool) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(message).foregroundStyle(Theme.muted)
            if terminalFallback, let onOpenTerminal {
                Button("Open terminal", action: onOpenTerminal)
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
                if let agent = currentAgent ?? agent {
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

    private func messages(_ feed: ChatFeed) -> some View {
        ScrollViewReader { reader in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 18) {
                    if feed.more {
                        ProgressView()
                            .frame(maxWidth: .infinity)
                            .accessibilityLabel("Loading earlier messages")
                            .onAppear { loadOlder(feed) }
                            .onDisappear { askedOlder = false }
                    }
                    ForEach(ChatRow.rows(feed.entries)) { row in
                        ChatEntryRow(row: row, agent: currentAgent ?? agent)
                            .id(row.id)
                            .transition(entryTransition)
                    }
                    ForEach(feed.sending) { bubble in
                        ChatUserBubble(text: bubble.text, phase: bubble.phase) {
                            feed.retry(bubble.id)
                            sent += 1
                        }
                        .transition(entryTransition)
                    }
                    if feed.working {
                        ChatWorkingDots().transition(.opacity)
                    }
                    if let asked { questionCard(asked) }
                    if needsPermission {
                        Text("Open Terminal to see the command and answer its permission prompt.")
                            .foregroundStyle(Theme.muted)
                    }
                    if choosingDestination && !needsAnswer { handoffChoices }
                    Color.clear.frame(height: 1).id("live-chat-end")
                }
                .environment(\.openURL, OpenURLAction { url in
                    guard ChatText.isWebLink(url) else { return .discarded }
                    linkToOpen = url
                    return .handled
                })
                .animation(animatesEntries ? entryMotion : nil, value: feed.entries.last?.id)
                .animation(entryMotion, value: feed.sending.map(\.id))
                .animation(entryMotion, value: feed.working)
                .frame(maxWidth: 620, alignment: .leading)
                .padding(22)
                .frame(maxWidth: .infinity)
            }
            .defaultScrollAnchor(.bottom)
            .confirmationDialog("Open this link?", isPresented: Binding {
                linkToOpen != nil
            } set: { shown in
                if !shown { linkToOpen = nil }
            }, titleVisibility: .visible, presenting: linkToOpen) { url in
                Button("Open") { Self.openOutside(url) }
                Button("Cancel", role: .cancel) {}
            } message: { url in
                Text(url.absoluteString)
            }
            .onScrollPhaseChange { _, phase, context in
                if phase == .idle {
                    followsLatest = context.geometry.visibleRect.maxY >= context.geometry.contentSize.height - 44
                    if followsLatest { hasNewMessages = false }
                } else if phase == .interacting {
                    followsLatest = false
                }
            }
            .onChange(of: feed.entries.last?.id) {
                if followsLatest {
                    reader.scrollTo("live-chat-end", anchor: .bottom)
                } else {
                    hasNewMessages = true
                }
            }
            .onChange(of: feed.entries.first?.id) {
                // An older page went in above: the entry that was first stays where it was.
                if !followsLatest, let anchor = feed.anchor { reader.scrollTo(anchor, anchor: .top) }
            }
            .onChange(of: feed.state, initial: true) { _, state in
                if state != .loading { animatesEntries = true }
            }
            .onChange(of: feed.sending.count) { _, _ in
                reader.scrollTo("live-chat-end", anchor: .bottom)
            }
            .onChange(of: feed.working) { _, working in
                if working, followsLatest { reader.scrollTo("live-chat-end", anchor: .bottom) }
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

    /// Opens a web link the person confirmed, in the system's browser.
    private static func openOutside(_ url: URL) {
        #if os(iOS)
        UIApplication.shared.open(url)
        #elseif os(macOS)
        _ = NSWorkspace.shared.open(url)
        #endif
    }

    private func loadOlder(_ feed: ChatFeed) {
        guard !askedOlder else { return }
        askedOlder = true
        Task { await feed.older() }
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

    /// The snapshot's question, permission prompt and busy state of the session.
    private func readQuestion() async {
        let id = activeID
        let row = await core.chatSession(id: id)
        guard id == activeID, !Task.isCancelled else { return }
        feed?.session(busy: row?.busy ?? false)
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

    private var composer: some View {
        HStack(spacing: 8) {
            TextField("Message", text: $draft)
                .textFieldStyle(.roundedBorder)
                .onSubmit(send)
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
            Button(action: send) {
                Image(systemName: "arrow.up").frame(minWidth: 36, minHeight: 44)
            }
            .disabled(feed == nil || draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            .accessibilityLabel("Send message")
        }
        .buttonStyle(.plain)
        .disabled(operationInProgress || waitingFor != nil)
        .padding(.horizontal, 12)
        #if os(iOS)
        .sensoryFeedback(.impact(weight: .light), trigger: sent)
        #endif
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
        currentID = next
        currentAgent = nil
        destinations = nil
        destination = nil
    }

    private func followHandoff() async {
        guard let waitingFor, let pane = destinations?.pane,
              let successor = await core.chatSuccessor(of: activeID, pane: pane, on: machine, agent: waitingFor.agent),
              !Task.isCancelled,
              self.waitingFor != nil else { return }
        currentID = successor
        handoffSourceID = nil
        pendingSelectedSession = nil
        currentAgent = waitingFor.agent
        self.waitingFor = nil
        destinations = nil
        onHandoff(successor, waitingFor.agent)
        await readQuestion()
    }

    /// Shows the message at once as sending, and follows the chat down to it.
    private func send() {
        let line = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let feed, !line.isEmpty, waitingFor == nil, !needsAnswer else { return }
        draft = ""
        feed.send(line)
        sent += 1
        jumpToLatest += 1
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
