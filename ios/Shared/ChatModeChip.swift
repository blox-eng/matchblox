import MatchbloxKit
import SwiftUI

extension ChatMode {
    /// The mode's colour in the chat; nil for a mode with no tint.
    var color: Color? {
        switch tint {
        case .plain: nil
        case .plan: Tokens.night
        case .amber: Theme.warn
        }
    }

    var symbol: String {
        switch self {
        case .default: "hand.raised"
        case .acceptEdits: "pencil"
        case .plan: "pause.circle"
        case .auto: "forward"
        case .bypassPermissions: "exclamationmark.triangle"
        }
    }
}

/// The agent's mode, as a chip by the input with a menu of the modes. A mode that runs without
/// asking is picked only after "Runs without asking. Switch?". A mode picked while the agent
/// works shows beside it as "after this turn"; picking the running mode then cancels it.
struct ChatModeChip: View {
    let mode: ChatMode
    /// The mode that waits for the agent's turn to end.
    var next: ChatMode?
    /// The person picked a mode; `confirmed` is their yes to one that runs without asking.
    let onSwitch: (ChatMode, _ confirmed: Bool) -> Void

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var widening: ChatMode?
    @State private var picks = 0

    var body: some View {
        Menu {
            ForEach(ChatMode.allCases, id: \.self) { choice in
                Button {
                    pick(choice)
                } label: {
                    if choice == mode {
                        Label(choice.label, systemImage: "checkmark")
                    } else if choice == next {
                        Label(choice.queuedLabel, systemImage: "clock")
                    } else {
                        Text(choice.label)
                    }
                }
            }
        } label: {
            HStack(spacing: 5) {
                Image(systemName: mode.symbol).imageScale(.small)
                Text(mode.label).lineLimit(1)
                if let next {
                    Text(next.queuedLabel)
                        .lineLimit(1)
                        .foregroundStyle(Theme.muted)
                        .transition(.opacity)
                }
            }
            .font(.caption.weight(.semibold))
            .foregroundStyle(mode.color ?? Theme.muted)
            .contentTransition(reduceMotion ? .opacity : .interpolate)
            .padding(.horizontal, 8)
            .padding(.vertical, 5)
            .background((mode.color ?? Theme.muted).opacity(0.14), in: Capsule())
            .frame(minHeight: 44)
            .contentShape(Rectangle())
            .animation(reduceMotion ? .easeInOut(duration: 0.2) : .spring(response: 0.3, dampingFraction: 0.85), value: mode)
            .animation(reduceMotion ? .easeInOut(duration: 0.2) : .spring(response: 0.3, dampingFraction: 0.85), value: next)
        }
        .menuIndicator(.hidden)
        .buttonStyle(.plain)
        .fixedSize()
        .accessibilityLabel("Mode")
        .accessibilityValue(next.map { "\(mode.label), \($0.label) after this turn" } ?? mode.label)
        .accessibilityIdentifier("agent-mode")
        .confirmationDialog(ChatMode.widenQuestion, isPresented: Binding {
            widening != nil
        } set: { shown in
            if !shown { widening = nil }
        }, titleVisibility: .visible, presenting: widening) { choice in
            Button("Switch to " + choice.label) {
                onSwitch(choice, true)
                picks += 1
            }
            Button("Cancel", role: .cancel) {}
        }
        #if os(iOS)
        .sensoryFeedback(.impact(weight: .light), trigger: picks)
        #endif
    }

    private func pick(_ choice: ChatMode) {
        guard choice != next, choice != mode || next != nil else { return }
        if choice.widens, choice != mode {
            widening = choice
        } else {
            onSwitch(choice, false)
            picks += 1
        }
    }
}

/// The agent and the account that carry the session, as a chip by the input. A tap opens the
/// hand off's sheet. While a hand off waits for the turn's end the chip reads `after this turn`,
/// and a tap offers to drop it.
struct ChatAgentChip: View {
    let agent: String
    /// The account's name; the agent's name where the host names no account.
    let title: String
    /// `after this turn`, while a hand off waits for the turn's end.
    var waits: String?
    let action: () -> Void

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        Button(action: action) {
            HStack(spacing: 5) {
                ChatAgentMark(agent: agent)
                Text(waits ?? title)
                    .lineLimit(1)
                    .contentTransition(reduceMotion ? .opacity : .interpolate)
                Image(systemName: "chevron.down")
                    .imageScale(.small)
                    .foregroundStyle(Theme.muted)
                    .accessibilityHidden(true)
            }
            .font(.caption.weight(.semibold))
            .foregroundStyle(Theme.fg)
            .padding(.horizontal, 9)
            .padding(.vertical, 5)
            .overlay { Capsule().strokeBorder(Theme.hair).allowsHitTesting(false) }
            .frame(minHeight: 44)
            .contentShape(Rectangle())
            .animation(reduceMotion ? .easeInOut(duration: 0.2) : .spring(response: 0.3, dampingFraction: 0.85), value: waits)
        }
        .buttonStyle(.plain)
        .accessibilityLabel("Hand off: change the agent or the account")
        .accessibilityValue(waits.map { "\(title), \($0)" } ?? title)
        .accessibilityIdentifier("chat-agent-chip")
    }
}

/// The mode's tint on the input. A change sweeps the new tint in from the leading edge over the
/// old one; with Reduce Motion it cross-fades.
struct ChatModeTint: ViewModifier {
    let color: Color?
    var cornerRadius: CGFloat = 10

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var under: Color = .clear
    @State private var over: Color = .clear
    @State private var wave = 0

    func body(content: Content) -> some View {
        content.background {
            let shape = RoundedRectangle(cornerRadius: cornerRadius)
            ZStack {
                shape.fill(under.opacity(0.14))
                shape.fill(over.opacity(0.14))
                    .id(wave)
                    .transition(sweep)
            }
            .allowsHitTesting(false)
        }
        .onAppear {
            under = color ?? .clear
            over = under
        }
        .onChange(of: color) { _, next in
            under = over
            withAnimation(reduceMotion ? .easeInOut(duration: 0.2) : .timingCurve(0.2, 0, 0, 1, duration: 0.45)) {
                over = next ?? .clear
                wave += 1
            }
        }
    }

    /// The new tint comes in over the old, which stays underneath until it is covered.
    private var sweep: AnyTransition {
        .asymmetric(
            insertion: reduceMotion ? .opacity : .modifier(active: Reveal(reach: 0), identity: Reveal(reach: 1)),
            removal: .identity
        )
    }
}

/// Shows the leading `reach` of a view.
private struct Reveal: ViewModifier {
    let reach: CGFloat

    func body(content: Content) -> some View {
        content.mask {
            Rectangle().scaleEffect(x: reach, y: 1, anchor: .leading)
        }
    }
}
