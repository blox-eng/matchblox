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
    /// Opens the review of the session's change; nil where the app has no review: the Mac, and a
    /// session on another machine, whose review acts the desk would run on its own pane.
    var openReview: ((ReviewCard, ReviewPlace?) -> Void)? = nil
    /// Counts each review that closed: the sidebar reads the change again.
    var changeReads = 0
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
    @State private var destinations: ChatDestinations?
    /// Why the sidebar has no destinations, and how often the builder asked again.
    @State private var destinationsIssue: String?
    @State private var destinationsRetry = 0
    /// The merge that the sheet asks for, and what came of the last act on SHIP.
    @State private var merge: ShipMerge?
    @State private var shipNote: String?
    /// The session's row in SHIP, as the list last had it: a change reads the sidebar again.
    @State private var shipRow: PhoneShip?
    /// The hand off's sheet: its model stays while the sheet closes.
    @State private var sheet: HandoffSheetModel?
    @State private var sheetShown = false
    @State private var waitingFor: ChatDestination?
    @State private var handoffSourceID: String?
    /// The session's name and pane, as the list last named them.
    @State private var name: String?
    @State private var pane: String?
    /// The id of the record the host answered a hand off with, until the list shows its row.
    @State private var startedRecord: String?
    /// The pane's row while it carries a hand off: its id is the record's.
    @State private var handoffRow: PhoneSession?
    /// The hand off that ended with the new agent up, as a line in the chat.
    @State private var arrival: HandoffArrival?
    @State private var droppingHandoff = false
    /// Counts each "Not now", so the card before the limit is read again.
    @State private var limitHides = 0
    @State private var pendingSelectedSession: String?
    @State private var followsLatest = true
    @State private var hasNewMessages = false
    @State private var jumpToLatest = 0
    @State private var askedOlder = false
    /// A web link in the chat, shown in full before it opens.
    @State private var linkToOpen: URL?
    /// New entries spring in once the first window has shown.
    @State private var animatesEntries = false
    /// The agent waits on a permission whose menu its machine could not read.
    @State private var needsPermission = false
    /// What is new since the last visit, read once for the session `seenFor` when its chat shows.
    @State private var newLine: ChatNewLine?
    @State private var seenFor: String?
    /// The id that read found, and when: entries of the time away may come after the read.
    @State private var seenStored: String?
    @State private var seenReadAt = Date.distantPast
    /// The session whose entries `feed` holds: the id it was opened with.
    @State private var feedSession: String?
    /// How full the session's context is, in percent; nil when its machine does not say.
    @State private var contextLevel: Int?
    @Environment(\.scenePhase) private var scenePhase

    /// The id the chat follows: the record's while a hand off lives, else the session's.
    private var activeID: String { handoffSourceID ?? handoffRow?.id ?? currentID ?? session }
    private var handoffCard: HandoffCardModel? {
        handoffRow.flatMap { HandoffCardModel(session: $0) }
    }

    /// The host's name, for the sheet's words.
    private var hostName: String {
        if let machine, !machine.isEmpty { return machine }
        return core.name
    }
    private var needsAnswer: Bool {
        if let feed, Self.asks(feed) { return true }
        return needsPermission
    }

    /// The agent waits on its prompt: the card shows, and nothing is answered from here yet.
    private static func asks(_ feed: ChatFeed) -> Bool {
        guard let card = feed.prompt else { return false }
        return !card.answering
    }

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
        // The body reads the sheet's state. Without this read, setting the state redraws
        // nothing while the agent rests, and the sheet does not open: found on the simulator,
        // where it opened only while a working agent's motion redrew the view.
        let _ = sheetShown
        let _ = sheet == nil
        let _ = merge == nil
        VStack(spacing: 0) {
            if contextVisibility == nil {
                HStack {
                    if let contextLevel {
                        Text("context \(contextLevel)%")
                            .font(.footnote)
                            .monospacedDigit()
                            .foregroundStyle(Theme.muted)
                            .padding(.leading, 16)
                            .accessibilityIdentifier("chat-context-level")
                    }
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
        .sheet(isPresented: $sheetShown) { handoffSheet }
        // The merge, or a push it was refused for, changed what the sidebar holds: the next sheet
        // must not have the old commit.
        .sheet(isPresented: Binding(get: { merge != nil }, set: { if !$0 { merge = nil } }), onDismiss: { destinationsRetry += 1 }) {
            if let merge {
                ShipMergeSheet(merge: merge, host: core, check: FaceIDCheck()) { self.merge = nil }
            }
        }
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
                await readSession()
            }
        }
        // The choices of a hand off, with each account's limits: read when the chat shows, when
        // its details open, and every 5 minutes. A failure is said in the details, which try again.
        .task(id: visible ? "\(activeID)#\(contextOpen.wrappedValue)#\(changeReads)#\(destinationsRetry)" : nil) {
            guard visible else { return }
            destinationsIssue = nil
            let id = activeID
            while !Task.isCancelled {
                if !operationInProgress && waitingFor == nil && handoffRow == nil {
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
                        if !Task.isCancelled, id == activeID, destinations == nil {
                            destinationsIssue = error.localizedDescription
                            if contextOpen.wrappedValue, (error as? ChatReadError)?.requiresHostUpdate == true {
                                showOperationError(error)
                            }
                        }
                    }
                }
                try? await Task.sleep(for: .seconds(300))
            }
        }
    }

    /// Opens the session's chat and follows it, a tick a second for the feed's waits, until the
    /// view leaves or the session changes. Leaving forgets every entry.
    private func follow(_ id: String) async {
        let next = ChatFeed(n: n, link: core.chatLink(id: id, machine: machine))
        feed = next
        feedSession = id
        animatesEntries = false
        let row = await core.chatSession(id: id)
        next.session(busy: row?.busy ?? false)
        next.session(prompt: row?.prompt)
        next.session(mode: row?.mode ?? "", next: row?.next ?? "", failed: row?.modeFailed ?? "")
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
            if let progress = feed?.progress {
                ChatProgressBar(progress: progress)
                    .transition(reduceMotion ? AnyTransition.opacity : .move(edge: .top).combined(with: .opacity))
            }
            if let feed, !feed.entries.isEmpty || !feed.sending.isEmpty || feed.working || feed.prompt != nil
                || !feed.chosen.isEmpty || handoffRow != nil || arrival != nil || needsPermission {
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
            if let todo = feed?.todo {
                ChatTodoCard(todo: todo)
                    .frame(maxWidth: 620)
                    .padding(.horizontal, 12)
                    .padding(.bottom, 6)
                    .frame(maxWidth: .infinity)
                    .transition(entryTransition)
            }
            if !needsAnswer && feed?.state != .needsUpdate {
                if let limit = limitCard {
                    LimitCard(
                        model: limit,
                        onContinue: { most in Task { await openSheet(pick: most) } },
                        onOtherChoices: { Task { await openSheet() } },
                        onNotNow: { hide(limit) }
                    )
                    .frame(maxWidth: 620)
                    .padding(.horizontal, 12)
                    .padding(.bottom, 6)
                    .frame(maxWidth: .infinity)
                    .disabled(operationInProgress)
                    .transition(entryTransition)
                }
                composer.fixedSize(horizontal: false, vertical: true)
            }
        }
        .animation(entryMotion, value: feed?.progress == nil)
        .animation(entryMotion, value: feed?.todo == nil)
        .animation(entryMotion, value: limitCard)
    }

    /// The card before the limit, for the account the session runs on. It does not show during
    /// a hand off, and "Not now" hides it until the week resets.
    private var limitCard: LimitCardModel? {
        _ = limitHides
        guard handoffRow == nil, waitingFor == nil, let destinations, let account = destinations.now?.account else {
            return nil
        }
        let hidden = UserDefaults.standard.object(forKey: limitKey(account)) as? Date
        return LimitCardModel(destinations, hidden: hidden, now: Date())
    }

    private func limitKey(_ account: String) -> String {
        "limit-card-hidden|\(core.name)|\(machine ?? "")|\(account)"
    }

    private func hide(_ card: LimitCardModel) {
        guard let account = destinations?.now?.account else { return }
        UserDefaults.standard.set(card.hides, forKey: limitKey(account))
        limitHides += 1
    }

    @ViewBuilder private var handoffSheet: some View {
        if let model = sheet {
            HandoffSheet(
                model: Binding(get: { sheet ?? model }, set: { sheet = $0 }),
                busy: operationInProgress,
                onStart: { pick in Task { await start(pick) } },
                onShowQuestion: {
                    sheetShown = false
                    jumpToLatest += 1
                },
                onCancel: { sheetShown = false }
            )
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

    private var sidebar: SessionSidebarModel {
        SessionSidebarModel(
            name: name ?? "this session", agent: currentAgent ?? agent, destinations: destinations, failed: destinationsIssue,
            reviewer: openReview != nil ? .here : .elsewhere(noReview), far: machine.flatMap { $0.isEmpty ? nil : $0 }
        )
    }

    /// The sidebar's button of `next`: a review opens, a merge asks first, a failure goes to its
    /// agent at once.
    private func take(_ next: SessionSidebarModel.NextAct) {
        guard let pane = pane ?? destinations?.pane else { return }
        switch next {
        case .review, .send:
            openSessionReview(next)
        case .merge:
            merge = destinations?.ship.flatMap { ShipMerge(session: name ?? "this session", id: activeID, pane: pane, ship: $0) }
        case .sendFailure:
            onShip(.sendFailure(pane: pane, id: activeID), says: "Sending the failure…", done: "The failure went to " + (name ?? "the session"))
        }
    }

    /// Sends one act on SHIP, and says what came of it in the sidebar.
    private func onShip(_ act: PhoneAct, says: String, done: String) {
        shipNote = says
        let id = activeID
        Task {
            let reply: ReviewReply = await core.ask(act)
            guard id == activeID else { return }
            switch reply {
            case .answered: shipNote = done
            case let .refused(why): shipNote = why
            case .unreached: shipNote = "No answer from " + core.name
            }
            destinationsRetry += 1
        }
    }

    /// Where to review a change the app does not review here.
    private var noReview: String {
        #if os(macOS)
        "Review on the iPhone · or the console"
        #else
        machine.flatMap { $0.isEmpty ? nil : "Review on the console of " + $0 } ?? "Review on the console"
        #endif
    }

    private var context: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                SessionSidebarSections(
                    model: sidebar, agentMark: destinations?.now?.agent ?? currentAgent ?? agent,
                    onNext: { take($0) },
                    onQueue: { on in
                        guard let pane = pane ?? destinations?.pane else { return }
                        onShip(.queue(pane: pane, id: activeID, on: on), says: on ? "Adding to SHIP…" : "Taking out of SHIP…",
                               done: on ? "Added to SHIP" : "Taken out of SHIP")
                    },
                    note: shipNote,
                    onRetry: destinations == nil && destinationsIssue != nil ? { destinationsRetry += 1 } : nil
                ) {
                    Button {
                        Task { await openSheet() }
                    } label: {
                        Text("Hand off")
                            .frame(minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.borderless)
                    .disabled(operationInProgress || waitingFor != nil || handoffRuns || handoffCard?.waits == true
                        || (needsAnswer && destinations?.isFull != true))
                    .accessibilityIdentifier("chat-context-handoff")
                }
                if let cards = reviews?.reviews.filter({ $0.id == activeID }), !cards.isEmpty {
                    Text("Pushes to review").font(.headline).accessibilityAddTraits(.isHeader)
                    ForEach(Array(cards.enumerated()), id: \.offset) { _, card in
                        DisclosureGroup(card.number.map { "#\($0) · \(card.branch)" } ?? card.branch) {
                            Text(card.line).frame(maxWidth: .infinity, alignment: .leading)
                            ForEach(card.why, id: \.self) { Text($0).foregroundStyle(Theme.muted) }
                        }
                        .font(.footnote)
                    }
                }
            }
            .padding(16)
        }
        .background(Theme.bg)
    }

    /// Opens the review of the session's change at its HEAD, as the sidebar's gold button.
    private func openSessionReview(_ act: SessionSidebarModel.NextAct) {
        guard let openReview, let destinations, let change = destinations.change else { return }
        openReview(
            ReviewCard.session(
                id: activeID, pane: pane ?? destinations.pane, name: name ?? "", change: change, cards: reviews?.reviews ?? []
            ),
            act.place(head: change.head)
        )
        contextOpen.wrappedValue = false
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
                    let rows = ChatRow.rows(feed.entries)
                    let turns = ChatTurn.turns(feed.entries, working: feed.turnRuns)
                    // The line follows the turn the person saw last, also after an older page
                    // joined that turn to its start.
                    let newAfter = newLine.flatMap { ChatTurn.turn(holding: $0.after, in: turns)?.id }
                    if let arrival, arrival.atTop {
                        HandoffArrivalLine(text: arrival.line)
                    }
                    ForEach(turns) { turn in
                        ChatTurnView(
                            turn: turn, agent: currentAgent ?? agent, editLabel: feed.mode?.editLabel ?? "Changed",
                            planWaits: feed.prompt?.prompt.kind == "plan", onChanged: changedOpener
                        ) { row in
                            ForEach(feed.chosen.filter { Self.holds(row, $0.after) }) { chosen in
                                ChatChoiceRow(text: chosen.text, settled: true)
                                    .id(chosen.id)
                                    .transition(.opacity)
                            }
                            if let arrival, !arrival.atTop, Self.holds(row, arrival.after) {
                                HandoffArrivalLine(text: arrival.line)
                            }
                        }
                        .transition(entryTransition)
                        if let newLine, newAfter == turn.id {
                            ChatNewLineRow(text: newLine.text)
                        }
                    }
                    ForEach(feed.chosen.filter { chosen in !rows.contains { Self.holds($0, chosen.after) } }) { chosen in
                        ChatChoiceRow(text: chosen.text, settled: true)
                            .id(chosen.id)
                            .transition(.opacity)
                    }
                    ForEach(feed.sending) { bubble in
                        ChatUserBubble(text: bubble.text, phase: bubble.phase) {
                            feed.retry(bubble.id)
                            sent += 1
                        }
                        .transition(entryTransition)
                    }
                    if let card = feed.prompt {
                        ChatPromptCard(prompt: card.prompt, phase: card.phase) { option, line, confirmed in
                            _ = feed.choose(option, typed: line, confirmed: confirmed)
                        } onPick: { choices in
                            _ = feed.pick(choices)
                        }
                        .id(card.id)
                        .transition(.asymmetric(insertion: entryTransition, removal: .opacity))
                    }
                    if feed.working && !Self.asks(feed) {
                        ChatWorkingDots().transition(.opacity)
                    }
                    if needsPermission {
                        Text("Open Terminal to see the command and answer its permission prompt.")
                            .foregroundStyle(Theme.muted)
                    }
                    if let arrival, !arrival.atTop, !rows.contains(where: { Self.holds($0, arrival.after) }) {
                        HandoffArrivalLine(text: arrival.line)
                    }
                    if let card = handoffCard {
                        HandoffCard(
                            model: card, busy: operationInProgress, offersTerminal: onOpenTerminal != nil,
                            onDismiss: { act(.drop) }
                        ) { act($0) }
                        .transition(entryTransition)
                    }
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
                .animation(entryMotion, value: feed.prompt?.id)
                .animation(entryMotion, value: feed.chosen.map(\.id))
                .animation(entryMotion, value: handoffRow?.id)
                .animation(entryMotion, value: arrival)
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
            .onChange(of: feed.entries.last?.id) { last, next in
                // The arrival's line stays over what the new agent says after it.
                if let last, next != nil, var line = arrival, !line.atTop, line.after == nil {
                    line.after = last
                    arrival = line
                }
                readSeen(feed)
                readLate(feed)
                if followsLatest {
                    reader.scrollTo("live-chat-end", anchor: .bottom)
                    markSeen(feed)
                } else {
                    hasNewMessages = true
                }
            }
            .onChange(of: feed.entries.first?.id) {
                // An older page went in above: the entry that was first stays where it was. When
                // a fold hides it, its turn's work line stays there.
                if !followsLatest, let anchor = feed.anchor {
                    let turns = ChatTurn.turns(feed.entries, working: feed.turnRuns)
                    if let turn = ChatTurn.turn(holding: anchor, in: turns) {
                        reader.scrollTo(ChatTurnAnchor.workLine(turn.id), anchor: .top)
                    }
                    reader.scrollTo(anchor, anchor: .top)
                }
            }
            .onChange(of: feed.state, initial: true) { _, state in
                if state != .loading { animatesEntries = true }
                readSeen(feed)
            }
            .onChange(of: visible) { _, shown in
                // A chat that is kept while another shows reads its last visit again when it
                // comes back.
                if shown { readSeen(feed) } else { seenFor = nil }
            }
            .onChange(of: scenePhase) { _, phase in
                // A locked phone or an app behind another shows the chat to nobody: what comes
                // then is new when the person is back.
                if phase == .active { readSeen(feed) } else { seenFor = nil }
            }
            .onChange(of: feed.sending.count) { _, _ in
                // The person writes: what comes now is no news of a time away.
                seenStored = nil
                reader.scrollTo("live-chat-end", anchor: .bottom)
            }
            .onChange(of: feed.working) { _, working in
                if working, followsLatest { reader.scrollTo("live-chat-end", anchor: .bottom) }
            }
            .onChange(of: jumpToLatest) {
                reader.scrollTo("live-chat-end", anchor: .bottom)
                followsLatest = true
                hasNewMessages = false
                markSeen(feed)
            }
            .overlay(alignment: .bottomTrailing) {
                if hasNewMessages {
                    Button("Jump to latest") { jumpToLatest += 1 }
                        .buttonStyle(.borderedProminent)
                        .tint(Theme.accent)
                        .padding(12)
                }
            }
            .onChange(of: handoffRow?.handoff) { _, record in
                if record != nil { reader.scrollTo("live-chat-end", anchor: .bottom) }
            }
            .onChange(of: arrival?.line) { _, line in
                if line != nil { reader.scrollTo("live-chat-end", anchor: .bottom) }
            }
            .onChange(of: feed.prompt?.id) { _, id in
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

    /// Opens the review of the session's change from a turn's `Changed 3 files`. Nil where the
    /// app does not review the change, and while the change is not read or holds no file.
    private var changedOpener: (() -> Void)? {
        guard openReview != nil, let files = destinations?.change?.files, files > 0 else { return nil }
        return { openSessionReview(.review(files: files)) }
    }

    private func seenKey(_ session: String) -> String {
        ChatSeen.key(link: core.name, machine: machine, session: session)
    }

    /// Reads the last visit once for a session, when its chat shows its entries, and says
    /// what is new since. The person sees the latest entry then, so it is the visit of now.
    /// The session is the one the feed was opened for: while the chat changes its session,
    /// the entries of the one before are never kept under the next one's name.
    private func readSeen(_ feed: ChatFeed) {
        guard visible, scenePhase == .active, let session = feedSession, feed === self.feed, seenFor != session,
              feed.state != .loading, !feed.entries.isEmpty else { return }
        seenFor = session
        seenStored = ChatSeen().entry(for: seenKey(session))
        seenReadAt = .now
        newLine = ChatNewLine(seen: seenStored, turns: ChatTurn.turns(feed.entries, working: feed.turnRuns), now: .now)
        markSeen(feed)
    }

    /// A phone that was locked for long was suspended: the entries of that time come a moment
    /// after the chat shows again, when the read is done. For that moment, new entries still
    /// build the line from the id the read found.
    private func readLate(_ feed: ChatFeed) {
        guard newLine == nil, let seenStored, feed === self.feed, seenFor == feedSession,
              Date.now.timeIntervalSince(seenReadAt) < 10 else { return }
        newLine = ChatNewLine(seen: seenStored, turns: ChatTurn.turns(feed.entries, working: feed.turnRuns), now: .now)
    }

    /// Keeps the latest entry as the last one the person saw: its id, never its text.
    private func markSeen(_ feed: ChatFeed) {
        guard visible, let session = feedSession, feed === self.feed, seenFor == session,
              let last = feed.entries.last?.id else { return }
        ChatSeen().set(last, for: seenKey(session))
    }

    private func loadOlder(_ feed: ChatFeed) {
        guard !askedOlder else { return }
        askedOlder = true
        Task { await feed.older() }
    }

    /// The snapshot's prompt and busy state of the session, and its pane's hand off. During a
    /// hand off the list names the pane's row by the record's id, so the row is found by the id
    /// the chat follows, then by the id the host answered the hand off with, then by its pane.
    private func readSession() async {
        let id = activeID
        let row = await core.chatSession(id: id)
        var inPane = row
        if inPane == nil, let startedRecord { inPane = await core.chatSession(id: startedRecord) }
        if inPane == nil, let pane = pane ?? destinations?.pane {
            inPane = await core.chatSession(pane: pane, on: machine)
        }
        guard id == activeID, !Task.isCancelled else { return }
        if let row {
            name = row.name
            if !row.pane.isEmpty { pane = row.pane }
            if row.ship != shipRow {
                shipRow = row.ship
                if contextOpen.wrappedValue { destinationsRetry += 1 }
            }
        }
        feed?.session(busy: row?.busy ?? false)
        feed?.session(prompt: row?.prompt)
        feed?.session(mode: row?.mode ?? "", next: row?.next ?? "", failed: row?.modeFailed ?? "")
        contextLevel = row?.contextPercent
        needsPermission = row?.permits == true && row?.prompt == nil
        trackHandoff(inPane)
    }

    /// Keeps the pane's hand off as the list shows it. When its record is gone, the chat follows
    /// the session the pane holds now, and says that the new agent arrived when it did. A record
    /// that is gone with the session of before in the pane, or with none (the hand off was
    /// dropped, or the service started again), leaves no card: the input is on again.
    private func trackHandoff(_ row: PhoneSession?) {
        let before = currentID ?? session
        if let row, row.handoff != nil {
            let appeared = handoffRow?.id != row.id
            handoffRow = row
            startedRecord = nil
            // The terminal follows the record's id too: the old agent's own id ends with it.
            if appeared, row.id != before { onHandoff(row.id, currentAgent ?? agent ?? row.agent) }
            return
        }
        guard let ended = handoffRow?.handoff else {
            // The hand off this chat started ended before the list showed its record.
            if startedRecord != nil, let row, row.id != before {
                startedRecord = nil
                adopt(row)
            }
            return
        }
        handoffRow = nil
        guard let row else { return }
        guard row.id != before else {
            // The session of before holds the pane: the terminal follows its id again.
            onHandoff(row.id, currentAgent ?? agent ?? row.agent)
            return
        }
        if ended.err.isEmpty, ended.step > 0, row.agent == ended.to.agent {
            arrival = HandoffArrival(
                line: HandoffCardModel.arrival(ended, at: Date()),
                atTop: ended.kind == HandoffRecord.agentKind
            )
        }
        adopt(row)
    }

    /// The chat goes on with the session the pane holds now.
    private func adopt(_ row: PhoneSession) {
        currentID = row.id
        if !row.agent.isEmpty { currentAgent = row.agent }
        pendingSelectedSession = nil
        destinations = nil
        shipNote = nil
        onHandoff(row.id, row.agent)
    }

    /// The row an answer's line goes under: the entry it came after, or the call that folds it in.
    private static func holds(_ row: ChatRow, _ after: String?) -> Bool {
        guard let after else { return false }
        return row.id == after || row.result?.id == after
    }

    /// The line over the input: a refused switch, the mode that waits for the turn's end, or
    /// the mode's own note.
    private var modeLine: String? {
        feed?.modeRefusal ?? feed?.nextNote ?? feed?.mode?.note
    }

    private var composer: some View {
        VStack(alignment: .leading, spacing: 4) {
            if let line = modeLine {
                Text(line)
                    .font(.caption)
                    .foregroundStyle(line == feed?.mode?.note ? Theme.warn : Theme.muted)
                    .transition(.opacity)
                    .accessibilityIdentifier("chat-mode-line")
            }
            VStack(alignment: .leading, spacing: 0) {
                if let line = handoffCard?.inputLine {
                    // The input is off while no agent can read it. The draft is kept.
                    Text(line)
                        .foregroundStyle(Theme.muted)
                        .padding(.horizontal, 8)
                        .frame(maxWidth: .infinity, minHeight: 34, alignment: .leading)
                        .overlay { RoundedRectangle(cornerRadius: 6).strokeBorder(Theme.hair).allowsHitTesting(false) }
                        .accessibilityIdentifier("chat-input-off")
                } else {
                    TextField(feed?.mode?.placeholder ?? "Message", text: $draft)
                        .textFieldStyle(.roundedBorder)
                        .onSubmit(send)
                }
                HStack(spacing: 8) {
                    agentChip
                    if let feed, let mode = feed.mode {
                        ChatModeChip(mode: mode, next: feed.next) { next, confirmed in
                            _ = feed.switchMode(to: next, confirmed: confirmed)
                        }
                    }
                    Spacer(minLength: 0)
                    Button(action: send) {
                        Image(systemName: "arrow.up").frame(minWidth: 36, minHeight: 44)
                    }
                    .disabled(feed == nil || handoffCard?.inputLine != nil
                        || draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                    .accessibilityLabel("Send message")
                }
            }
            .padding(4)
            .modifier(ChatModeTint(color: feed?.mode?.color))
        }
        .animation(reduceMotion ? .easeInOut(duration: 0.2) : .spring(response: 0.35, dampingFraction: 0.85),
                   value: modeLine)
        .buttonStyle(.plain)
        .disabled(operationInProgress || waitingFor != nil)
        .padding(.horizontal, 12)
        #if os(iOS)
        .sensoryFeedback(.impact(weight: .light), trigger: sent)
        .sensoryFeedback(.warning, trigger: feed?.modeRefusal) { _, refusal in refusal != nil }
        #endif
    }

    /// A hand off runs its steps: no other starts, and the chip opens nothing.
    private var handoffRuns: Bool {
        guard let card = handoffCard else { return false }
        return !card.waits && !card.failed
    }

    /// The agent and the account that carry the session. A tap opens the hand off's sheet; while
    /// a hand off waits for the turn's end, the chip says so and a tap offers to drop it.
    private var agentChip: some View {
        let running = destinations?.now
        let id = running?.agent ?? currentAgent ?? agent ?? ""
        let account = running?.account ?? ""
        let title = account.isEmpty ? (AgentMark.name(id) ?? (id.isEmpty ? "Hand off" : id)) : account
        let card = handoffCard
        let waits = card?.waits == true
        return ChatAgentChip(agent: id, title: title, waits: waits ? HandoffCardModel.waitLine : nil) {
            if waits {
                droppingHandoff = true
            } else {
                Task { await openSheet() }
            }
        }
        .disabled(handoffRuns)
        .confirmationDialog(card?.title ?? "", isPresented: $droppingHandoff, titleVisibility: .visible) {
            if let drop = card?.buttons.first(where: { $0.act == .drop }) {
                Button(drop.title) { act(.drop) }
            }
            Button("Cancel", role: .cancel) {}
        }
    }

    /// Reads the choices of now and opens the hand off's sheet on them, with `pick` picked when
    /// it takes a pick. Nothing starts before the sheet's button.
    private func openSheet(pick: ChatDestination? = nil) async {
        await loadDestinations()
        guard let destinations else { return }
        if name == nil { name = await core.chatSession(id: activeID)?.name }
        var model = HandoffSheetModel(destinations, session: name ?? "this session", host: hostName, now: Date())
        if let pick, let row = model.choices.first(where: {
            $0.destination.agent == pick.agent && $0.destination.account == pick.account
        }) {
            model.pick(row)
        }
        sheet = model
        sheetShown = true
        #if os(iOS)
        contextOpen.wrappedValue = false
        #endif
    }

    /// The sheet's button: the host starts the hand off and answers with its record's id. An
    /// older host hands off as before the sheet, and answers when the switch is over.
    private func start(_ pick: HandoffSheetModel.Start) async {
        // The pick says which host it is for: `when` is empty only for an older host.
        guard !pick.when.isEmpty else {
            await handoff(pick.destination)
            return
        }
        guard !operationInProgress, waitingFor == nil else { return }
        operationInProgress = true
        operationIssue = nil
        defer { operationInProgress = false }
        do {
            startedRecord = try await core.handoffChat(
                to: pick.destination, note: pick.note, when: pick.when, id: activeID, machine: machine
            )
            sheetShown = false
            arrival = nil
            await readSession()
        } catch {
            sheetShown = false
            showOperationError(error)
        }
    }

    /// A button of the hand off's card. The host takes each act by the record's id.
    private func act(_ act: HandoffCardModel.Act) {
        guard let row = handoffRow, let record = row.handoff else { return }
        let to = ChatDestination(agent: record.to.agent, account: record.to.account)
        switch act {
        case .terminal:
            onOpenTerminal?()
        case .retry:
            Task { await openSheet(pick: to) }
        case .drop:
            Task { await operate { try await core.cancelHandoff(id: row.id, machine: machine) } }
        case .restart:
            Task { await operate { try await core.restartAgent(id: row.id, machine: machine) } }
        case .now:
            Task {
                await operate {
                    _ = try await core.handoffChat(to: to, note: "", when: ChatHandoff.now, id: row.id, machine: machine)
                }
            }
        }
    }

    private func operate(_ work: () async throws -> Void) async {
        guard !operationInProgress else { return }
        operationInProgress = true
        operationIssue = nil
        defer { operationInProgress = false }
        do {
            try await work()
            await readSession()
        } catch {
            showOperationError(error)
        }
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
            sheetShown = false
            #if os(iOS)
            contextOpen.wrappedValue = false
            #endif
            await followHandoff()
        } catch {
            handoffSourceID = nil
            if let pendingSelectedSession { followSelectedSession(pendingSelectedSession) }
            pendingSelectedSession = nil
            sheetShown = false
            showOperationError(error)
        }
    }

    private func followSelectedSession(_ next: String) {
        guard currentID != next else { return }
        currentID = next
        // The list names a pane in a hand off by its record's id: that is the same chat.
        guard handoffRow?.id != next else { return }
        currentAgent = nil
        destinations = nil
        shipNote = nil
        sheetShown = false
        handoffRow = nil
        startedRecord = nil
        arrival = nil
        name = nil
        pane = nil
        contextLevel = nil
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
        shipNote = nil
        onHandoff(successor, waitingFor.agent)
        await readSession()
    }

    /// Shows the message at once as sending, and follows the chat down to it.
    private func send() {
        let line = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let feed, !line.isEmpty, waitingFor == nil, !needsAnswer, handoffCard?.inputLine == nil else { return }
        draft = ""
        feed.send(line)
        sent += 1
        jumpToLatest += 1
    }
}



/// The line of a hand off that ended with the new agent up. It shows over the new agent's own
/// chat (`atTop`), or under the entry that was the last one when the next came (`after`).
private struct HandoffArrival: Equatable {
    let line: String
    let atTop: Bool
    var after: String?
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
