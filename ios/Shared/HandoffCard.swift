import MatchbloxKit
import SwiftUI

/// A hand off in the chat, from its record: the three steps while it runs, and for one that
/// failed the host's own words and what the person can do. The first button is the gold one.
struct HandoffCard: View {
    let model: HandoffCardModel
    /// An act of the card is on its way to the host: the buttons wait.
    var busy = false
    /// False where no terminal can open: the card leaves that act out.
    var offersTerminal = true
    /// Puts a failed card away. Offered only while an agent runs in the pane.
    var onDismiss: (() -> Void)? = nil
    let onAct: (HandoffCardModel.Act) -> Void

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    static let dismissTitle = "Put away"

    private var buttons: [HandoffCardModel.Button] {
        model.buttons.filter { offersTerminal || $0.act != .terminal }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            if let sign = model.sign {
                HandoffSign(glyph: sign, color: Theme.neg, word: model.title, font: .headline)
            } else {
                Text(model.title).font(.headline)
            }
            if model.failed {
                failure
            } else {
                steps
            }
            if let first = buttons.first {
                HandoffGoldButton(title: first.title, id: Self.identifier(first.act)) { onAct(first.act) }
            }
            if buttons.count > 1 {
                HStack(spacing: 8) {
                    ForEach(Array(buttons.dropFirst())) { button in
                        HandoffPlainButton(title: button.title, id: Self.identifier(button.act)) { onAct(button.act) }
                    }
                }
            }
            if model.failed, !model.noAgentRuns, let onDismiss {
                HandoffPlainButton(title: Self.dismissTitle, id: "handoff-dismiss", action: onDismiss)
            }
        }
        .disabled(busy)
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay { RoundedRectangle(cornerRadius: 10).strokeBorder(Theme.hair).allowsHitTesting(false) }
        .animation(reduceMotion ? .easeInOut(duration: 0.2) : .spring(response: 0.35, dampingFraction: 0.85), value: model)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("handoff-card")
    }

    private var steps: some View {
        VStack(alignment: .leading, spacing: 8) {
            ForEach(model.steps) { step in
                HStack(alignment: .firstTextBaseline, spacing: 10) {
                    Text(step.sign)
                        .fontWeight(.bold)
                        .foregroundStyle(step.state == .now ? Theme.flame : Theme.muted)
                        .frame(minWidth: 14)
                    Text(step.text)
                        .foregroundStyle(step.state == .now ? Theme.fg : Theme.muted)
                }
                .font(.subheadline)
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(step.text)
                .accessibilityValue(Self.word(step.state))
                .accessibilityIdentifier("handoff-step-\(step.n)")
            }
            if model.inputLine != nil {
                Text(HandoffCardModel.draftLine)
                    .font(.footnote)
                    .foregroundStyle(Theme.muted)
            }
        }
    }

    /// The host's own words, then the pane's last lines, which scroll sideways and do not wrap.
    private var failure: some View {
        VStack(alignment: .leading, spacing: 10) {
            VStack(alignment: .leading, spacing: 4) {
                Text(model.err)
                if !model.lines.isEmpty {
                    ScrollView(.horizontal) {
                        VStack(alignment: .leading, spacing: 2) {
                            ForEach(Array(model.lines.enumerated()), id: \.offset) { _, line in
                                Text(line).lineLimit(1)
                            }
                        }
                    }
                }
            }
            .font(.footnote.monospaced())
            .foregroundStyle(Theme.muted)
            .textSelection(.enabled)
            .padding(8)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Theme.wash, in: RoundedRectangle(cornerRadius: 8))
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("handoff-failure")
            if let says = model.says {
                Text(says).font(.subheadline)
            }
        }
    }

    private static func word(_ state: HandoffCardModel.StepState) -> String {
        switch state {
        case .done: "done"
        case .now: "now"
        case .toDo: "to do"
        }
    }

    static func identifier(_ act: HandoffCardModel.Act) -> String {
        switch act {
        case .drop: "handoff-drop"
        case .now: "handoff-now"
        case .restart: "handoff-restart"
        case .retry: "handoff-retry"
        case .terminal: "handoff-terminal"
        }
    }
}

/// The line in the chat when the new agent is up: `Claude Code · work → Codex · work · 14:02`,
/// drawn as the chat draws a divider.
struct HandoffArrivalLine: View {
    let text: String

    var body: some View {
        HStack(spacing: 10) {
            Rectangle().fill(Theme.hair).frame(height: 1)
            Text(text)
                .font(.caption)
                .monospacedDigit()
                .foregroundStyle(Theme.muted)
                .multilineTextAlignment(.center)
                .layoutPriority(1)
            Rectangle().fill(Theme.hair).frame(height: 1)
        }
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("handoff-arrival")
    }
}

/// A sign in its colour before its words: `✗ Codex did not start`.
struct HandoffSign: View {
    let glyph: String
    let color: Color
    let word: String
    var rest: String? = nil
    var font: Font = .subheadline

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(glyph)
                .fontWeight(.bold)
                .foregroundStyle(color)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                Text(word).fontWeight(.semibold)
                if let rest {
                    Text(rest).foregroundStyle(Theme.muted)
                }
            }
        }
        .font(font)
    }
}

/// The one gold button of a card or a sheet: the next act.
struct HandoffGoldButton: View {
    let title: String
    let id: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(title)
                .font(.headline)
                .multilineTextAlignment(.center)
                .frame(maxWidth: .infinity, minHeight: 30)
        }
        .buttonStyle(.borderedProminent)
        .tint(Theme.accent)
        .accessibilityIdentifier(id)
    }
}

/// A plain act of a card: a hairline box, as high as a finger.
struct HandoffPlainButton: View {
    let title: String
    let id: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(title)
                .font(.subheadline.weight(.medium))
                .multilineTextAlignment(.center)
                .padding(.horizontal, 12)
                .frame(maxWidth: .infinity, minHeight: 44)
                .overlay { RoundedRectangle(cornerRadius: 10).strokeBorder(Theme.hair).allowsHitTesting(false) }
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier(id)
    }
}
