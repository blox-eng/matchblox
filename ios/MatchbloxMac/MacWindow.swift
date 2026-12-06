import MatchbloxKit
import SwiftUI

/// The list on the left, the selected session on the right.
struct MacWindow: View {
    @Bindable var model: NeedsYouModel
    @State private var selection: NeedsYouModel.Row.ID?
    @State private var pane: MacPane?
    @State private var voice = MacVoice()

    var body: some View {
        split
            .onChange(of: selection) {
                voice.targetChanged(to: selection)
                select(selected)
            }
            .onAppear {
                voice.target = { selection }
                voice.onSend = { text, target in speak(text, to: target) }
                voice.start()
            }
            .onDisappear { voice.stop() }
    }

    /// Spoken words for the row they were spoken for: typed into its pane, then Return.
    private func speak(_ text: String, to target: String) {
        guard target == selection, let pane else { return }
        pane.send(Array((text + "\r").utf8))
    }

    private var split: some View {
        NavigationSplitView {
            MacListView(model: model, selection: $selection)
                .navigationSplitViewColumnWidth(min: 260, ideal: 320)
        } detail: {
            VStack(spacing: 0) {
                if let pane {
                    MacTerminalView(pane: pane)
                        .id(pane.target.id)
                        .overlay(alignment: .top) { line(pane) }
                } else {
                    Text("Select a session")
                        .foregroundStyle(.secondary)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                }
                VoiceLine(draft: voice.draft, name: selected?.session.name)
            }
        }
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
            .background(.regularMaterial, in: Capsule())
            .padding(.top, 8)
    }

    /// A new selection closes the open pane and opens the new row's.
    private func select(_ row: NeedsYouModel.Row?) {
        pane?.close()
        pane = nil
        guard let row, let target = model.target(of: row) else { return }
        pane = MacPane(target: target, link: model.link(for: target), machine: model.machine(of: target))
    }

    private var selected: NeedsYouModel.Row? {
        guard let selection else { return nil }
        return model.sections.lazy.flatMap(\.rows).first { $0.id == selection }
    }
}
