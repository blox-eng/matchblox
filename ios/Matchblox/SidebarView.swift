import MatchbloxKit
import SwiftUI

/// Beside Needs you: the computers, the spaces (repos), the chains, the usage meters and
/// Pocket's own settings.
struct SidebarView: View {
    let model: NeedsYouModel
    /// Nil unless `Raw console` is on: no computer opens its console then.
    let onConsole: ((Host) -> Void)?
    let onSpace: (String) -> Void
    let onSettings: () -> Void
    let onPair: () -> Void

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 22) {
                Text("▰ matchblox")
                    .foregroundStyle(Theme.accent)
                    .frame(minHeight: 44)
                section("Computers") {
                    ForEach(model.links) { link in
                        let row = HStack(spacing: 8) {
                            Circle()
                                .fill(NeedsYouView.dot(link.phase))
                                .frame(width: 8, height: 8)
                            Text(link.label)
                                .foregroundStyle(Theme.fg)
                            Spacer(minLength: 8)
                            Text(status(link))
                                .font(.caption)
                                .foregroundStyle(Theme.muted)
                        }
                        .row()
                        Group {
                            if let onConsole {
                                Button { onConsole(link.host) } label: { row }
                                    .accessibilityHint("Opens the console of \(link.label)")
                            } else {
                                row
                                    .accessibilityElement(children: .ignore)
                                    .accessibilityAddTraits(.isStaticText)
                            }
                        }
                        .accessibilityLabel("\(link.label), \(status(link))")
                        .accessibilityIdentifier("sidebar-computer-\(link.label)")
                    }
                }
                section("Spaces") {
                    ForEach(model.spaces) { space in
                        Button { onSpace(space.name) } label: {
                            HStack {
                                Text(space.name)
                                    .foregroundStyle(model.space == space.name ? Theme.accent : Theme.fg)
                                Spacer(minLength: 8)
                                Text("\(space.count)")
                                    .font(.caption)
                                    .foregroundStyle(Theme.muted)
                            }
                            .row()
                        }
                        .accessibilityLabel("\(space.name), \(space.count) sessions")
                        .accessibilityAddTraits(model.space == space.name ? .isSelected : [])
                        .accessibilityIdentifier("space-\(space.name)")
                    }
                }
                section("Chains") {
                    ForEach(Array(model.chains.enumerated()), id: \.offset) { _, chain in
                        HStack {
                            Text(chain.name)
                                .foregroundStyle(Theme.fg)
                                .accessibilityHidden(true)
                            Spacer(minLength: 8)
                            Text("\(chain.count)")
                                .font(.caption)
                                .foregroundStyle(Theme.muted)
                                .accessibilityLabel("\(chain.name), \(chain.count) sessions")
                                .accessibilityIdentifier("chain-\(chain.name)")
                        }
                        .row()
                    }
                }
                section("Usage") {
                    ForEach(Array(model.meters.enumerated()), id: \.offset) { _, meter in
                        let percent = Int(meter.percent.rounded())
                        VStack(alignment: .leading, spacing: 4) {
                            HStack {
                                Text("\(meter.account) · \(meter.window)")
                                    .foregroundStyle(Theme.fg)
                                    .accessibilityHidden(true)
                                Spacer(minLength: 8)
                                Text("\(percent)%")
                                    .font(.caption)
                                    .foregroundStyle(Theme.muted)
                                    .accessibilityLabel("\(meter.account) · \(meter.window), \(percent)%")
                                    .accessibilityIdentifier("meter-\(meter.account)-\(meter.window)")
                            }
                            GeometryReader { geo in
                                ZStack(alignment: .leading) {
                                    Capsule().fill(Theme.wash)
                                    Capsule()
                                        .fill(Theme.accent)
                                        .frame(width: geo.size.width * min(max(meter.percent, 0), 100) / 100)
                                }
                            }
                            .frame(height: 4)
                            .accessibilityHidden(true)
                        }
                        .frame(minHeight: 44)
                    }
                }
                section("Pocket") {
                    Button(action: onSettings) {
                        Text("Settings").foregroundStyle(Theme.fg).row()
                    }
                    Button(action: onPair) {
                        Text("Pair a computer").foregroundStyle(Theme.accent).row()
                    }
                }
            }
            .padding(.horizontal, 20)
            .padding(.vertical, 12)
        }
        .scrollBounceBehavior(.basedOnSize)
        .background(Theme.bg)
    }

    private func section<Content: View>(_ title: String, @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title)
                .font(.caption.weight(.semibold))
                .foregroundStyle(Theme.muted)
                .accessibilityAddTraits(.isHeader)
            content()
        }
    }

    private func status(_ link: NeedsYouModel.Link) -> String {
        switch link.phase {
        case .live: "live"
        case .connecting, .reaching(_, says: false): "connecting"
        case .reaching(let since, says: true): "can't reach yet · seen \(CardText.ago(since, now: model.now))"
        case .outdated: "needs an update"
        }
    }
}

private extension View {
    func row() -> some View {
        frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
            .contentShape(Rectangle())
    }
}
