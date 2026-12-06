import MatchbloxKit
import SwiftUI

/// The list on the left, the selected session on the right.
struct MacWindow: View {
    @Bindable var model: NeedsYouModel
    @State private var selection: NeedsYouModel.Row.ID?
    @State private var pane: MacPane?

    var body: some View {
        split
            .onChange(of: selection) { select(selected) }
    }

    private var split: some View {
        NavigationSplitView {
            MacListView(model: model, selection: $selection)
                .navigationSplitViewColumnWidth(min: 260, ideal: 320)
        } detail: {
            if let pane {
                MacTerminalView(pane: pane)
                    .id(pane.target.id)
                    .overlay(alignment: .top) { line(pane) }
            } else {
                Text("Select a session")
                    .foregroundStyle(.secondary)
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
