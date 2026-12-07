import MatchbloxKit
import SwiftUI

/// The bar under the pane: type, or hold ⌥Space and speak, and the words wait here until
/// Return types them into the selected session. It is an input to the terminal, not a second
/// transcript (#645).
struct InputBar: View {
    @Binding var text: String
    let draft: VoiceDraft
    /// The selected session's name; nil when nothing is selected.
    let name: String?
    var focused: FocusState<Bool>.Binding
    let onSend: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if case .refused(let why) = draft.state {
                Text(why)
                    .font(MacType.small)
                    .foregroundStyle(Tokens.neg)
                    .padding(.horizontal, 6)
                    .transition(.opacity)
            }
            HStack(alignment: .bottom, spacing: 10) {
                TextField(placeholder, text: $text, axis: .vertical)
                    .textFieldStyle(.plain)
                    .font(MacType.body)
                    .foregroundStyle(Tokens.fg)
                    .lineLimit(1...6)
                    .focused(focused)
                    .disabled(name == nil)
                    .onSubmit(onSend)
                Image(systemName: mic)
                    .font(.system(size: 14))
                    .foregroundStyle(micTint)
                    .symbolEffect(.pulse, isActive: listening)
                    .help("Hold ⌥Space to speak")
                    .accessibilityLabel(listening ? "Listening" : "Hold Option Space to speak")
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 10)
            .background(Tokens.wash, in: RoundedRectangle(cornerRadius: 12))
            .overlay(
                RoundedRectangle(cornerRadius: 12)
                    .strokeBorder(listening ? Tokens.matchHead.opacity(0.6) : Tokens.hair, lineWidth: 1)
            )
        }
        .padding(.horizontal, 14)
        .padding(.top, 8)
        .padding(.bottom, 12)
        .background(Tokens.bg)
        .animation(.easeOut(duration: 0.15), value: draft.state)
    }

    private var listening: Bool {
        switch draft.state {
        case .listening, .finishing: true
        default: false
        }
    }

    private var placeholder: String {
        if listening { return "Listening…" }
        guard let name else { return "Select a session" }
        return "Message \(name)…  ·  hold ⌥Space to speak"
    }

    private var mic: String {
        switch draft.state {
        case .listening, .finishing: "mic.fill"
        case .refused: "mic.slash"
        default: "mic"
        }
    }

    private var micTint: Color {
        switch draft.state {
        case .listening, .finishing: Tokens.matchHead
        case .refused: Tokens.neg
        default: Tokens.faint
        }
    }
}
