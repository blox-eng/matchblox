import SwiftUI
import UIKit

/// The match head at the bottom of Needs you, the one-thumb control: a push up or down steps
/// the highlight (24 pt a step), a tap opens what it highlights, a hold of 0.5 s opens the
/// session.
struct HeadControl: View {
    static let step: CGFloat = 24
    static let hold: Duration = .milliseconds(500)

    /// The highlighted session's name.
    let highlighted: String
    let onStep: (Int) -> Void
    let onTap: () -> Void
    let onHold: () -> Void

    @State private var touching = false
    @State private var moved = false
    @State private var held = false
    @State private var applied = 0
    @State private var roll: CGFloat = 0
    @State private var holding: Task<Void, Never>?
    /// Counts the holds, for a firm tick each.
    @State private var holds = 0
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        VStack(spacing: 2) {
            HeadBall(turn: roll)
                .frame(width: 44, height: 44)
                .frame(width: 72, height: 56)
                .contentShape(Rectangle())
                .gesture(
                    DragGesture(minimumDistance: 0)
                        .onChanged(changed)
                        .onEnded { _ in ended() }
                )
                .accessibilityElement(children: .ignore)
                .accessibilityLabel("Match head")
                .accessibilityValue(highlighted)
                .accessibilityHint("push · tap · hold")
                .accessibilityIdentifier("match-head")
                .accessibilityAction { onTap() }
                .accessibilityAction(named: "Next") { onStep(1) }
                .accessibilityAction(named: "Previous") { onStep(-1) }
                .accessibilityAction(named: "Open session") { onHold() }
            Text("push · tap · hold")
                .font(.caption2)
                .foregroundStyle(Theme.faint)
        }
        .frame(maxWidth: .infinity)
        .padding(.top, 4)
        .padding(.bottom, 6)
        .sensoryFeedback(.impact(weight: .heavy), trigger: holds)
    }

    private func changed(_ value: DragGesture.Value) {
        if !touching {
            touching = true
            moved = false
            held = false
            applied = 0
            holding = Task {
                try? await Task.sleep(for: Self.hold)
                guard !Task.isCancelled, touching, !moved else { return }
                held = true
                holds += 1
                onHold()
            }
        }
        let t = value.translation
        if !moved, abs(t.height) > 8 || abs(t.width) > 8 {
            moved = true
            holding?.cancel()
        }
        guard moved, !held else { return }
        roll = reduceMotion ? 0 : t.height / 22
        let steps = Int(t.height / Self.step)
        if steps != applied {
            onStep(steps - applied)
            applied = steps
        }
    }

    private func ended() {
        holding?.cancel()
        if !moved && !held { onTap() }
        touching = false
        moved = false
        held = false
        applied = 0
        withAnimation(reduceMotion ? nil : .spring(response: 0.3, dampingFraction: 0.8)) { roll = 0 }
    }
}

/// The belt's match head, drawn by its own layer: the one control with depth.
struct HeadBall: UIViewRepresentable {
    var turn: CGFloat

    func makeUIView(context: Context) -> BallView { BallView() }

    func updateUIView(_ view: BallView, context: Context) {
        view.head.turnX = turn
    }

    final class BallView: UIView {
        let head = HeadLayer()

        override init(frame: CGRect) {
            super.init(frame: frame)
            backgroundColor = .clear
            isUserInteractionEnabled = false
            layer.addSublayer(head)
        }

        required init?(coder: NSCoder) { nil }

        override func layoutSubviews() {
            super.layoutSubviews()
            head.contentsScale = traitCollection.displayScale
            head.frame = bounds
        }
    }
}
