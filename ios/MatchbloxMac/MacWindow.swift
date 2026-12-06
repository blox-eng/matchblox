import MatchbloxKit
import SwiftUI

/// The list on the left, the selected session on the right.
struct MacWindow: View {
    @Bindable var model: NeedsYouModel
    @State private var selection: NeedsYouModel.Row.ID?

    var body: some View {
        NavigationSplitView {
            MacListView(model: model, selection: $selection)
                .navigationSplitViewColumnWidth(min: 260, ideal: 320)
        } detail: {
            if let row = selected {
                Text(row.session.name)
            } else {
                Text("Select a session")
                    .foregroundStyle(.secondary)
            }
        }
    }

    private var selected: NeedsYouModel.Row? {
        guard let selection else { return nil }
        return model.sections.lazy.flatMap(\.rows).first { $0.id == selection }
    }
}
