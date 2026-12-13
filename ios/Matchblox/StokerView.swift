import MatchbloxKit
import SwiftUI

/// The Stoker screen (design/0022): hold the match, ask, let go, and hear the answer. The answer
/// comes from the live state of the paired machines; a machine out of reach adds nothing to it.
struct StokerView: View {
    let store: HostStore
    let model: NeedsYouModel
    let onBack: () -> Void

    @State private var voice = StokerVoice()
    /// True while a finger is on the match. It resets on a cancelled touch too, so the
    /// microphone never outlives the finger.
    @GestureState private var pressed = false
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    /// Only links that stream now: a dropped link's last state is not today's truth.
    private static func live(_ model: NeedsYouModel) -> [PhoneState] {
        model.links.compactMap { $0.phase == .live ? $0.state : nil }
    }

    var body: some View {
        VStack(spacing: 20) {
            HStack {
                Button("‹ Home", action: onBack)
                    .foregroundStyle(Theme.muted)
                Spacer()
            }
            Spacer(minLength: 0)
            StokerHead(face: voice.face, words: voice.words, wordLength: voice.wordLength, reduceMotion: reduceMotion)
                .frame(maxWidth: 300)
                .contentShape(Circle())
                .gesture(hold)
                .accessibilityHint("Double-tap and hold to talk, then let go.")
                .accessibilityAddTraits(.allowsDirectInteraction)
            VStack(spacing: 6) {
                Text(word)
                    .font(.footnote.weight(.semibold))
                    .tracking(1.2)
                    .foregroundStyle(voice.face.line == nil ? Theme.flame : Theme.warn)
                Text(hint)
                    .font(.footnote)
                    .foregroundStyle(Theme.muted)
                    .frame(minHeight: 18)
            }
            blockedLine
            Spacer(minLength: 0)
            if !voice.heard.isEmpty || !voice.answer.isEmpty {
                VStack(alignment: .leading, spacing: 10) {
                    if !voice.heard.isEmpty {
                        Text(voice.heard).foregroundStyle(Theme.muted)
                    }
                    if !voice.answer.isEmpty {
                        Text(voice.answer).foregroundStyle(Theme.fg)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(16)
                .background(Theme.wash, in: RoundedRectangle(cornerRadius: 16))
            }
        }
        .padding(24)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Theme.bg.ignoresSafeArea())
        .onAppear {
            model.connect(hosts: store.all())
            voice.states = { [model] in Self.live(model) }
        }
        .onChange(of: StokerAnswer.someoneWaits(in: Self.live(model)), initial: true) { _, waits in
            voice.setNeedsYou(waits)
        }
        .onChange(of: pressed) { _, down in
            if down { voice.press() } else { voice.release() }
        }
        .onChange(of: scenePhase) { _, phase in
            if phase != .active { voice.cancel() }
        }
        .onDisappear { voice.cancel() }
    }

    /// The finger on the match: down listens; up, or any end of the touch, asks.
    private var hold: some Gesture {
        DragGesture(minimumDistance: 0).updating($pressed) { _, down, _ in down = true }
    }

    @ViewBuilder
    private var blockedLine: some View {
        switch voice.blocked {
        case .settings(let line)?:
            VStack(spacing: 8) {
                Text(line).foregroundStyle(Theme.muted)
                Button("Open Settings") {
                    if let url = URL(string: UIApplication.openSettingsURLString) { UIApplication.shared.open(url) }
                }
            }
            .multilineTextAlignment(.center)
        case .refuse(let line)?:
            Text(line).foregroundStyle(Theme.muted).multilineTextAlignment(.center)
        default:
            if let problem = voice.problem {
                Text(problem).foregroundStyle(Theme.neg).multilineTextAlignment(.center)
            }
        }
    }

    private var word: String {
        if let line = voice.face.line { return line.uppercased() }
        return switch voice.face.state {
        case .rest: "AT REST"
        case .listen: "LISTENING"
        case .work: "WORKING ON IT"
        case .speak: "SPEAKING"
        }
    }

    private var hint: String {
        switch voice.face.state {
        case .rest: voice.face.line == nil ? "Hold the match to talk" : "Hold and ask who waits"
        case .listen: "Let go to send"
        case .work: ""
        case .speak: "Hold to cut in"
        }
    }
}
