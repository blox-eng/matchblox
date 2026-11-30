import MatchbloxKit
import UIKit

/// Approve and Reject, over the belt while the chosen session waits for an approval with known
/// options (the board value's `a` and `n`). Two flat keys in the belt's stamp, side by side:
/// Approve in the accent, Reject in the stamp's ink, so Reject is always one tap away. A tap
/// sends the key's own tap (`keycmd.TapKey`) and answers at once: the console raises the strip
/// only for an allow-once it knows, and `choose` still checks the screen.
final class AnswerStrip: UIView {
    /// The keys are 44 pt high, the least a thumb should hit.
    static let height: CGFloat = 52
    private static let inset: CGFloat = 4
    private static let side: CGFloat = 10
    private static let gap: CGFloat = 8
    private static let radius: CGFloat = 3
    private static let dim: CGFloat = 0.4
    private static let font = UIFont.monospacedSystemFont(ofSize: 15, weight: .medium)

    var onSend: ([UInt8]) -> Void = { _ in }

    private let approveKey = UIButton(type: .system)
    private let rejectKey = UIButton(type: .system)
    private let impact = UIImpactFeedbackGenerator(style: .light)

    init() {
        super.init(frame: .zero)
        backgroundColor = BeltLook.sleeve
        build(approveKey, id: "board.a", ink: BeltLook.accent)
        build(rejectKey, id: "board.n", ink: BeltLook.stampInk)

        let row = UIStackView(arrangedSubviews: [approveKey, rejectKey])
        row.axis = .horizontal
        row.distribution = .fillEqually
        row.spacing = Self.gap
        row.translatesAutoresizingMaskIntoConstraints = false
        addSubview(row)
        NSLayoutConstraint.activate([
            row.topAnchor.constraint(equalTo: topAnchor, constant: Self.inset),
            row.bottomAnchor.constraint(equalTo: bottomAnchor, constant: -Self.inset),
            row.leadingAnchor.constraint(equalTo: safeAreaLayoutGuide.leadingAnchor, constant: Self.side),
            row.trailingAnchor.constraint(equalTo: safeAreaLayoutGuide.trailingAnchor, constant: -Self.side),
        ])
    }

    required init?(coder: NSCoder) { nil }

    /// The keys the console says answer now; a key it does not say is dim and sends nothing.
    func show(approve: Bool, reject: Bool) {
        approveKey.isEnabled = approve
        approveKey.alpha = approve ? 1 : Self.dim
        rejectKey.isEnabled = reject
        rejectKey.alpha = reject ? 1 : Self.dim
    }

    private func build(_ key: UIButton, id: String, ink: UIColor) {
        var config = UIButton.Configuration.plain()
        config.attributedTitle = AttributedString(BoardBelt.label(of: id) ?? "", attributes: AttributeContainer([.font: Self.font]))
        config.baseForegroundColor = ink
        config.cornerStyle = .fixed
        config.background.backgroundColor = .clear
        config.background.strokeColor = BeltLook.stampEdge
        config.background.strokeWidth = 1
        config.background.cornerRadius = Self.radius
        key.configuration = config
        key.accessibilityLabel = BoardBelt.spoken(of: id)
        key.addAction(UIAction { [weak self] _ in self?.tapped(id) }, for: .touchUpInside)
    }

    private func tapped(_ id: String) {
        guard let bytes = BoardBelt.bytes(for: id) else { return }
        impact.impactOccurred()
        onSend(bytes)
    }
}
