import MatchbloxKit
import SwiftUI

/// The merge of a session's next pull request: what merges, where, at which commit, and what
/// tested it. The one gold button merges, after the owner's check.
struct ShipMergeSheet: View {
    @State var merge: ShipMerge
    let host: any ReviewHost
    let check: any OwnerCheck
    let onClose: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            VStack(alignment: .leading, spacing: 4) {
                Text(merge.session).font(.footnote).foregroundStyle(Theme.muted)
                Text(merge.title.isEmpty ? merge.label : merge.title).font(.headline).accessibilityAddTraits(.isHeader)
            }
            VStack(alignment: .leading, spacing: 4) {
                ForEach(merge.lines, id: \.self) { line in
                    Text(line).font(.subheadline).foregroundStyle(Theme.muted)
                }
            }
            HandoffGoldButton(title: merge.label, id: "ship-merge") { run() }
                .disabled(!merge.canMerge)
            Text(merge.says)
                .font(.footnote)
                .foregroundStyle(failed ? Theme.warn : Theme.muted)
                .accessibilityIdentifier("ship-merge-says")
            HandoffPlainButton(title: merge.phase == .asks ? "Cancel" : "Close", id: "ship-merge-close", action: onClose)
            Spacer(minLength: 0)
        }
        .padding(20)
        .frame(maxWidth: .infinity, alignment: .leading)
        .foregroundStyle(Theme.fg)
        .background(Theme.bg)
        #if os(macOS)
        .frame(width: 380)
        #else
        .presentationDetents([.medium, .large])
        #endif
    }

    private var failed: Bool {
        switch merge.phase {
        case .refused, .unknown: true
        case .asks, .merging, .merged: false
        }
    }

    private func run() {
        guard merge.begin() else { return }
        let asked = merge
        Task {
            let phase = await asked.run(via: host, check: check)
            merge.end(phase)
        }
    }
}
