import AppKit
import MatchbloxKit
import SwiftUI

/// The list on the left, the selected session on the right.
struct MacWindow: View {
    @Bindable var model: NeedsYouModel
    let onDemo: () -> Void
    @State private var selection: NeedsYouModel.Row.ID?
    @State private var dotOrder: [NeedsYouModel.Row.ID] = []
    @State private var query = ""
    @State private var pane: MacPane?
    @State private var showsTranscript = false
    @State private var chatAgent: String?
    @State private var chatSession: String?
    @State private var voice = MacVoice()
    /// The selected row asks a question: its answer shows until the person opens the session.
    @State private var answering: NeedsYouModel.Row?
    /// The sidebar, folded away when a session opens; the toolbar's button brings it back.
    @State private var columns: NavigationSplitViewVisibility = .all

    var body: some View {
        VStack(spacing: 0) {
            split
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .clipped()
            statusBar
                .layoutPriority(1)
        }
            .onChange(of: selection) {
                voice.targetChanged(to: selection)
                select(selected)
            }
            .onChange(of: selected?.session.id) {
                guard let row = selected, let target = model.target(of: row),
                      let pane, pane.target.id != target.id else { return }
                pane.close()
                self.pane = MacPane(target: target, link: model.link(for: target), machine: model.machine(of: target))
                if chatSession != nil {
                    chatAgent = row.session.agent
                    chatSession = target.id
                }
            }
            .onChange(of: voice.draft.state) {
                // Spoken words go to the session they were spoken for, and wait in its prompt.
                guard case .preview = voice.draft.state, let words = voice.take() else { return }
                typeWords(words.text, to: words.target)
            }
            .toolbar {
                if chatSession != nil {
                    Menu {
                        Button(showsTranscript ? "Open Terminal" : "Open Chat", action: toggleChat)
                    } label: {
                        Image(systemName: "ellipsis")
                    }
                    .accessibilityLabel("Session actions")
                }
            }
            .toolbar(removing: .title)
            .toolbarBackgroundVisibility(.hidden, for: .windowToolbar)
            .onAppear {
                voice.target = { showsTranscript ? nil : selection }
                voice.start()
            }
            .background(WindowReader { voice.window = $0 })
            .onDisappear {
                voice.stop()
                pane?.close()
                pane = nil
            }
    }

    /// Spoken words, typed into the prompt of the session they were spoken for, with no Enter.
    /// A session that asks a question takes keys as answers, so it gets no words.
    private func typeWords(_ text: String, to target: String) {
        guard !showsTranscript, target == selection, let row = selected else { return }
        guard !row.session.asks, answering == nil, let pane else {
            voice.refuse("\(row.session.name) asks a question: answer it first, then speak")
            return
        }
        pane.say(VoiceDraft.typed(text, bracketed: pane.takesPastes))
    }

    @ViewBuilder private var statusBar: some View {
        let rows = ListHold.strip(shown: dotOrder, fresh: model.allSessionRows)
        let host = model.statusHost(for: selected)
        if host != nil || !rows.isEmpty {
            HStack(spacing: 8) {
                if let host { machineStatus(host) }
                if !rows.isEmpty { sessionStrip(rows) }
                else { Spacer(minLength: 0) }
            }
            .frame(height: 28)
            .padding(.leading, 12)
            .background(Theme.bg)
            .overlay(alignment: .top) { Divider() }
        }
    }

    private func machineStatus(_ host: PhoneHost) -> some View {
        HStack(spacing: 10) {
            Text(host.name)
                .foregroundStyle(Theme.fg)
                .lineLimit(1)
            if let machine = host.machine {
                let memory = machine.memTotal > 0 ? 100 * Double(machine.memUsed) / Double(machine.memTotal) : 0
                if machine.cores > 0 {
                    statusValue("Load " + String(format: "%.1f/%d", machine.load, machine.cores),
                                warning: machine.load > Double(machine.cores))
                    statusValue("CPU " + String(format: "%.0f%%", machine.cpu))
                }
                if machine.memTotal > 0 {
                    statusValue("Mem " + String(format: "%.0f%%", memory), warning: memory.rounded(.toNearestOrEven) >= 90)
                }
                if let disk = machine.disk {
                    statusValue("Disk " + String(format: "%.0f%%", disk), warning: disk.rounded(.toNearestOrEven) >= 90)
                }
            }
        }
        .font(.caption.monospaced())
        .lineLimit(1)
        .layoutPriority(1)
    }

    private func statusValue(_ label: String, warning: Bool = false) -> some View {
        Text(label)
            .foregroundStyle(warning ? Tokens.warn : Theme.muted)
            .accessibilityLabel(warning ? label + ", warning" : label)
    }

    private func sessionStrip(_ rows: [NeedsYouModel.Row]) -> some View {
        GeometryReader { proxy in
            let pitch = min(22, max(10, (proxy.size.width - 24) / CGFloat(rows.count)))
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 0) {
                    ForEach(rows) { row in
                        let session = row.session
                        let label = "\(session.name) · \(session.host) · \(session.word)"
                        Button {
                            query = ""
                            if !model.sections.contains(where: { $0.rows.contains(row) }) {
                                model.chip = .all
                            }
                            selection = row.id
                        } label: {
                            DotView(dot: session.dot.first.flatMap(IslandLook.Dot.init(rawValue:)) ?? .idle,
                                    size: min(8, pitch - 4))
                                .overlay {
                                    if selection == row.id {
                                        Circle().strokeBorder(.primary, lineWidth: 1).padding(-2)
                                    }
                                }
                                .frame(width: pitch, height: 28)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .help(label)
                        .accessibilityLabel(label)
                        .accessibilityAddTraits(selection == row.id ? .isSelected : [])
                    }
                }
                .padding(.horizontal, 12)
                .frame(minWidth: proxy.size.width, alignment: .trailing)
            }
            .accessibilityLabel("All sessions")
            .onChange(of: rows.map(\.id), initial: true) { _, ids in dotOrder = ids }
        }
        .frame(height: 28)
        .onDisappear { dotOrder = [] }
    }

    private var split: some View {
        NavigationSplitView(columnVisibility: $columns) {
            MacListView(model: model, selection: $selection, query: $query)
                .navigationSplitViewColumnWidth(min: 240, ideal: 300)
        } detail: {
            ZStack {
                if let row = answering {
                    AnswerSheet(row: row, model: model) { open(row) }
                        .id(row.id)
                        .transition(.opacity)
                } else if let pane {
                    ZStack {
                        MacTerminalView(pane: pane, hidden: showsTranscript)
                            .id(pane.target.id)
                            .overlay(alignment: .top) { line(pane) }
                            .opacity(showsTranscript ? 0 : 1)
                            .allowsHitTesting(!showsTranscript)
                            .accessibilityHidden(showsTranscript)
                        if let chatSession, let core = pane.core {
                            ChatTranscriptView(core: core, session: chatSession, machine: pane.machine,
                                               n: 300, agent: chatAgent, visible: showsTranscript,
                                               onOpenTerminal: { showsTranscript = false }) { id, next in
                                if self.pane?.target.id != id {
                                    let target = SessionTarget(host: pane.target.host, id: id,
                                                               name: pane.target.name, machine: pane.target.machine)
                                    self.pane?.close()
                                    self.pane = MacPane(target: target, link: (core, target.host.label), machine: pane.machine)
                                }
                                self.chatSession = id
                                self.chatAgent = next
                            }
                            .opacity(showsTranscript ? 1 : 0)
                            .allowsHitTesting(showsTranscript)
                            .accessibilityHidden(!showsTranscript)
                        }
                    }
                    .id(selection)
                    .transition(.opacity)
                } else {
                    empty.transition(.opacity)
                }
            }
            .animation(reduceMotion ? nil : .easeOut(duration: 0.14), value: shown)
            .overlay(alignment: .bottom) {
                if !showsTranscript { VoiceLine(state: voice.draft.state) { voice.cancel() } }
            }
        }
    }

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    /// What the detail shows, for its fade: the answer, a session, or nothing.
    private var shown: String {
        if let answering { return "a:" + answering.id }
        if let pane { return "p:" + pane.target.id }
        return ""
    }

    /// No selection: the mark, and the one thing to do.
    private var empty: some View {
        VStack(spacing: 14) {
            Image("mark")
                .resizable()
                .frame(width: 56, height: 56)
                .accessibilityHidden(true)
            Text("Select a session")
                .font(MacType.body)
                .foregroundStyle(Tokens.faint)
            Button("Try chat demo", action: onDemo)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Tokens.bg)
    }

    /// What the pane says when it is not live: opening, dropped or ended.
    @ViewBuilder private func line(_ pane: MacPane) -> some View {
        switch pane.phase {
        case .live: EmptyView()
        case .opening: banner(pane.openingLine)
        case .dimmed, .held: banner("Reconnecting…")
        case .ended(let why), .refused(let why): banner(why)
        }
    }

    private func banner(_ text: String) -> some View {
        Text(text)
            .padding(.horizontal, 10)
            .padding(.vertical, 4)
            .font(MacType.small)
            .foregroundStyle(Tokens.muted)
            .background(Tokens.wash, in: Capsule())
            .padding(.top, 8)
            .transition(.opacity)
    }

    /// A new selection closes the open pane. A row that asks a question shows its answer; any
    /// other row opens its session.
    private func select(_ row: NeedsYouModel.Row?) {
        showsTranscript = false
        chatAgent = nil
        chatSession = nil
        pane?.close()
        pane = nil
        answering = nil
        guard let row else { return }
        if row.session.ask?.questions.first != nil {
            answering = row
        } else {
            open(row)
        }
    }

    private func open(_ row: NeedsYouModel.Row) {
        answering = nil
        pane?.close()
        guard let target = model.target(of: row) else { return }
        columns = .detailOnly // the session takes the window; a question kept the list
        pane = MacPane(target: target, link: model.link(for: target), machine: model.machine(of: target))
        // The machine keeps the view: chat first for Claude Code and Codex, none for an agent
        // with no chat.
        showsTranscript = false
        guard pane?.core != nil, !row.session.view.isEmpty else { return }
        chatAgent = row.session.agent
        chatSession = target.id
        showsTranscript = row.session.view == "chat"
    }

    /// Shows the other view at once, and keeps the choice on the session's machine.
    private func toggleChat() {
        voice.cancel()
        voice.window?.makeFirstResponder(nil)
        showsTranscript.toggle()
        guard let pane, let core = pane.core, let chatSession else { return }
        let view = showsTranscript ? "chat" : "terminal"
        Task { try? await core.keepChatView(view, id: chatSession, machine: pane.machine) }
    }

    private var selected: NeedsYouModel.Row? {
        guard let selection else { return nil }
        return model.sections.lazy.flatMap(\.rows).first { $0.id == selection }
    }
}

/// Hands the view's window to `found`, once it has one.
private struct WindowReader: NSViewRepresentable {
    let found: (NSWindow?) -> Void

    func makeNSView(context: Context) -> NSView {
        let view = NSView()
        DispatchQueue.main.async { [weak view] in found(view?.window) }
        return view
    }

    func updateNSView(_ view: NSView, context: Context) {
        DispatchQueue.main.async { [weak view] in found(view?.window) }
    }
}
