import MatchbloxKit
import SwiftUI

/// The voice key's one line, at the foot of the pane: there only while it listens, writes or
/// says why it could not. Idle, it draws nothing.
struct VoiceLine: View {
    let state: VoiceDraft.State
    let cancel: () -> Void

    var body: some View {
        Group {
            switch state {
            case .listening:
                pill("mic.fill", "Listening…  ⌥Space to stop  ·  Esc to cancel", tint: Tokens.accent, pulse: true)
            case .finishing:
                pill("mic.fill", "Writing…", tint: Tokens.muted, pulse: false)
            case .refused(let why):
                pill("mic.slash", why, tint: Tokens.neg, pulse: false)
                    .task(id: why) {
                        try? await Task.sleep(for: .seconds(5))
                        if !Task.isCancelled { cancel() }
                    }
            case .idle, .preview:
                EmptyView()
            }
        }
        .padding(.bottom, 14)
        .animation(.easeOut(duration: 0.16), value: state)
    }

    private func pill(_ symbol: String, _ text: String, tint: Color, pulse: Bool) -> some View {
        HStack(spacing: 8) {
            Image(systemName: symbol)
                .foregroundStyle(tint)
                .symbolEffect(.pulse, isActive: pulse)
                .accessibilityHidden(true)
            Text(text)
                .foregroundStyle(Tokens.fg)
                .lineLimit(2)
        }
        .font(MacType.small)
        .padding(.horizontal, 12)
        .padding(.vertical, 7)
        .background(.regularMaterial, in: Capsule())
        .overlay(Capsule().strokeBorder(Tokens.hair, lineWidth: 1))
        .transition(.opacity.combined(with: .move(edge: .bottom)))
    }
}
