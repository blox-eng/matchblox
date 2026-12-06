import MatchbloxKit
import SwiftUI

/// The line under the pane: what the voice key does now, and the words that wait for Return.
struct VoiceLine: View {
    let draft: VoiceDraft
    let name: String?

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: icon)
                .foregroundStyle(tint)
            Text(text)
                .lineLimit(2)
                .foregroundStyle(draftIsIdle ? Tokens.faint : Tokens.fg)
            Spacer()
            if case .preview = draft.state {
                Text("Return sends · Esc drops").foregroundStyle(Tokens.faint)
            }
        }
        .font(MacListView.mono)
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
        .background(Tokens.bg)
        .overlay(alignment: .top) { Tokens.hair.frame(height: 1) }
    }

    private var draftIsIdle: Bool { draft.state == .idle }

    private var text: String {
        switch draft.state {
        case .idle: name.map { "Hold ⌥Space to speak to \($0)" } ?? "Select a session, then hold ⌥Space to speak"
        case .listening: "Listening…"
        case .finishing: "…"
        case .preview(let words, _): words
        case .refused(let why): why
        }
    }

    private var icon: String {
        switch draft.state {
        case .listening: "mic.fill"
        case .refused: "mic.slash"
        default: "mic"
        }
    }

    private var tint: Color {
        switch draft.state {
        case .listening: Tokens.matchHead
        case .refused: Tokens.neg
        default: Tokens.faint
        }
    }
}
