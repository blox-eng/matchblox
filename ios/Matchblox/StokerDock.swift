import MatchbloxKit
import SwiftUI

/// The match at the bottom of Needs you (design/0022): hold it, ask, let go, and hear the
/// answer over the list. The answer comes from the live state of the paired machines; a machine
/// out of reach adds nothing to it. At rest only the small match shows.
struct StokerDock: View {
    let model: NeedsYouModel

    @State private var voice = StokerVoice()
    /// True while a finger is on the match. It resets on a cancelled touch too, so the
    /// microphone never outlives the finger.
    @GestureState private var pressed = false
    /// The panel stays up after the answer until a tap on it or the next hold.
    @State private var open = false
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    static let visibilityKey = "showStokerDock"
    static let restSide: CGFloat = 64
    private static let openSide: CGFloat = 140

    /// Only links that stream now: a dropped link's last state is not today's truth.
    private static func live(_ model: NeedsYouModel) -> [PhoneState] {
        model.links.compactMap { $0.phase == .live ? $0.state : nil }
    }

    var body: some View {
        VStack(spacing: 12) {
            if open {
                panel
                    .transition(.move(edge: .bottom).combined(with: .opacity))
            }
            StokerHead(face: voice.face, words: voice.words, wordLength: voice.wordLength, reduceMotion: reduceMotion)
                .frame(width: open ? Self.openSide : Self.restSide, height: open ? Self.openSide : Self.restSide)
                .contentShape(Circle())
                .gesture(hold)
                .accessibilityLabel("Stoker")
                .accessibilityHint("Double-tap and hold to talk, then let go.")
                .accessibilityAddTraits(.allowsDirectInteraction)
                .accessibilityIdentifier("stoker-match")
        }
        .padding(.horizontal, 16)
        .padding(.top, open ? 16 : 4)
        .padding(.bottom, 4)
        .frame(maxWidth: .infinity)
        .background {
            if open {
                Theme.bg.opacity(0.96)
                    .overlay(alignment: .top) { Rectangle().fill(Theme.hair).frame(height: 1) }
                    .ignoresSafeArea(edges: .bottom)
                    .onTapGesture { if voice.face.state == .rest { close() } }
            }
        }
        .animation(reduceMotion ? nil : .spring(duration: 0.3), value: open)
        .onAppear { voice.states = { [model] in Self.live(model) } }
        .onChange(of: StokerAnswer.someoneWaits(in: Self.live(model)), initial: true) { _, waits in
            voice.setNeedsYou(waits)
        }
        .onChange(of: pressed) { _, down in
            if down {
                open = true
                voice.press()
            } else {
                voice.release()
            }
        }
        .onChange(of: scenePhase) { _, phase in
            if phase != .active { voice.cancel() }
        }
        .onDisappear { voice.cancel() }
    }

    /// The state word, what was heard and the answer, over the list.
    private var panel: some View {
        VStack(spacing: 10) {
            Text(word)
                .font(.footnote.weight(.semibold))
                .tracking(1.2)
                .foregroundStyle(Theme.flame)
            blockedLine
            if !voice.heard.isEmpty || !voice.answer.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    if !voice.heard.isEmpty {
                        Text(voice.heard).foregroundStyle(Theme.muted)
                    }
                    if !voice.answer.isEmpty {
                        Text(voice.answer).foregroundStyle(Theme.fg)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(14)
                .background(Theme.wash, in: RoundedRectangle(cornerRadius: 16))
                .accessibilityIdentifier("stoker-answer")
            } else {
                Text(hint)
                    .font(.footnote)
                    .foregroundStyle(Theme.muted)
                    .frame(minHeight: 18)
            }
        }
        .frame(maxWidth: .infinity)
    }

    private func close() {
        voice.cancel()
        open = false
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
        switch voice.face.state {
        case .rest: "AT REST"
        case .listen: "LISTENING"
        case .work: "WORKING ON IT"
        case .speak: "SPEAKING"
        }
    }

    private var hint: String {
        switch voice.face.state {
        case .rest: "Hold the match to talk. Tap here to close."
        case .listen: "Let go to send"
        case .work: ""
        case .speak: "Hold to cut in"
        }
    }
}
