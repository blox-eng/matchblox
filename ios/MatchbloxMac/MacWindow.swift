import AppKit
import MatchbloxKit
import SwiftUI

/// The list on the left, the selected session on the right.
struct MacWindow: View {
    @Bindable var model: NeedsYouModel
    @State private var selection: NeedsYouModel.Row.ID?
    @State private var pane: MacPane?
    @State private var voice = MacVoice()
    /// The selected row asks a question: its answer shows until the person opens the session.
    @State private var answering: NeedsYouModel.Row?
    /// What the input bar holds: typed, or spoken and waiting for Return. A new selection drops it.
    @State private var draftText = ""
    @FocusState private var barFocused: Bool

    var body: some View {
        split
            .onChange(of: selection) {
                voice.targetChanged(to: selection)
                draftText = ""
                select(selected)
            }
            .onChange(of: voice.draft.state) {
                // Spoken words join the bar and wait there for Return, never for another session.
                guard case .preview = voice.draft.state, let words = voice.take() else { return }
                guard words.target == selection else { return }
                draftText = draftText.isEmpty ? words.text : draftText + " " + words.text
                barFocused = true
            }
            .toolbar(removing: .title)
            .toolbarBackgroundVisibility(.hidden, for: .windowToolbar)
            .onAppear {
                voice.target = { selection }
                voice.onSend = { text, target in speak(text, to: target) }
                voice.start()
            }
            .background(WindowReader { voice.window = $0 })
            .onDisappear {
                voice.stop()
                pane?.close()
                pane = nil
            }
    }

    /// Spoken words for the row they were spoken for: typed into its pane, then Return. A row
    /// that shows its answer opens its session for them.
    private func speak(_ text: String, to target: String) {
        guard target == selection else { return }
        if pane == nil, let row = answering { open(row) }
        pane?.say(Array((text + "\r").utf8))
    }

    private var split: some View {
        NavigationSplitView {
            MacListView(model: model, selection: $selection)
                .navigationSplitViewColumnWidth(min: 240, ideal: 300)
        } detail: {
            VStack(spacing: 0) {
                ZStack {
                    if let row = answering {
                        AnswerSheet(row: row, model: model) { open(row) }
                            .id(row.id)
                            .transition(.opacity)
                    } else if let pane {
                        MacTerminalView(pane: pane)
                            .id(pane.target.id)
                            .overlay(alignment: .top) { line(pane) }
                            .transition(.opacity)
                    } else {
                        empty.transition(.opacity)
                    }
                }
                .animation(reduceMotion ? nil : .easeOut(duration: 0.14), value: shown)
                InputBar(text: $draftText, draft: voice.draft, name: selected?.session.name, focused: $barFocused) {
                    guard let selection else { return }
                    let text = VoiceDraft.clean(draftText)
                    draftText = ""
                    if !text.isEmpty { speak(text, to: selection) }
                }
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

    /// No selection: the mark, and what to do.
    private var empty: some View {
        VStack(spacing: 14) {
            Image("mark")
                .resizable()
                .frame(width: 56, height: 56)
                .accessibilityHidden(true)
            Text("Select a session")
                .font(MacType.body)
                .foregroundStyle(Tokens.faint)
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
        pane = MacPane(target: target, link: model.link(for: target), machine: model.machine(of: target))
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
