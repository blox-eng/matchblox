import MatchbloxKit
import SwiftUI

/// Pocket's first screen: the agents that need the owner, as cards piled by chain, repo or
/// computer, and one line for every other session.
struct NeedsYouView: View {
    @Bindable var model: NeedsYouModel
    /// A computer's console, on its list of sessions.
    let onConsole: (Host) -> Void
    /// One session's pane: the console opened on that session.
    let onSession: (Host, Int?) -> Void

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    /// Counts the groups that scrolled past the top, for a soft tick each.
    @State private var passed = 0
    /// The id of the ✕ tapped once. The second tap clears.
    @State private var armed: String?

    var body: some View {
        let cards = model.cards
        let groups = cards.groups(by: model.grouping)
        VStack(alignment: .leading, spacing: 0) {
            header(count: cards.cards.count)
            switcher
            ScrollView {
                VStack(alignment: .leading, spacing: 18) {
                    if groups.isEmpty {
                        empty(cards)
                    }
                    ForEach(groups) { group in
                        groupView(group)
                    }
                    if !cards.other.isEmpty {
                        other(cards.other)
                    }
                    #if DEBUG
                    if ProcessInfo.processInfo.arguments.contains("-demoActLog") {
                        Text("\(DemoActs.shared.sent.count) acts sent")
                            .font(.caption2)
                            .foregroundStyle(Theme.faint)
                            .accessibilityIdentifier("demo-acts")
                    }
                    #endif
                }
                .padding(.horizontal, 16)
                .padding(.top, 8)
                .padding(.bottom, 32)
            }
            .scrollBounceBehavior(.basedOnSize)
        }
        .background(Theme.bg.ignoresSafeArea())
        .sensoryFeedback(.impact(weight: .light), trigger: model.open) { old, new in new.count > old.count }
        .sensoryFeedback(.impact(flexibility: .soft, intensity: 0.5), trigger: passed)
        .sensoryFeedback(.impact(weight: .light), trigger: model.sheet?.id) { _, new in new != nil }
        .sensoryFeedback(.impact(weight: .heavy), trigger: model.sends)
        .sensoryFeedback(.impact(weight: .heavy), trigger: model.clears)
        .overlay(alignment: .bottom) {
            if let toast = model.toast {
                Text(toast)
                    .font(.subheadline)
                    .foregroundStyle(Theme.fg)
                    .padding(.horizontal, 16)
                    .padding(.vertical, 10)
                    .background(.ultraThinMaterial, in: Capsule())
                    .overlay(Capsule().strokeBorder(Theme.hair, lineWidth: 1))
                    .padding(.bottom, 24)
                    .transition(.opacity)
            }
        }
        .animation(move, value: model.toast)
        .sheet(item: $model.sheet) { card in
            AnswerSheet(card: card, model: model) {
                model.sheet = nil
                open(card.session)
            }
        }
    }

    private func header(count: Int) -> some View {
        HStack(spacing: 10) {
            Text("Needs you · \(count)")
                .font(.title3.weight(.semibold))
                .foregroundStyle(Theme.fg)
                .accessibilityAddTraits(.isHeader)
            Spacer(minLength: 8)
            ForEach(model.links) { link in
                Button { onConsole(link.host) } label: {
                    HStack(spacing: 5) {
                        Circle()
                            .fill(Self.dot(link.phase))
                            .frame(width: 8, height: 8)
                        Text(link.label)
                            .font(.caption)
                            .foregroundStyle(Theme.muted)
                            .lineLimit(1)
                    }
                    .frame(minHeight: 44)
                    .contentShape(Rectangle())
                }
                .accessibilityLabel("\(link.label), \(Self.word(link.phase))")
                .accessibilityHint("Opens the console of \(link.label)")
                .accessibilityIdentifier("computer-\(link.label)")
            }
        }
        .padding(.horizontal, 16)
    }

    private var switcher: some View {
        HStack(spacing: 6) {
            ForEach(Cards.Grouping.allCases, id: \.self) { grouping in
                let on = model.grouping == grouping
                Button {
                    withAnimation(move) { model.grouping = grouping }
                } label: {
                    Text(grouping.rawValue)
                        .font(.subheadline)
                        .foregroundStyle(on ? Theme.bg : Theme.muted)
                        .padding(.horizontal, 14)
                        .frame(minHeight: 32)
                        .background(on ? Theme.accent : Theme.wash, in: Capsule())
                        .frame(minHeight: 44)
                        .contentShape(Rectangle())
                }
                .accessibilityAddTraits(on ? .isSelected : [])
            }
            Spacer(minLength: 0)
            if !model.cards.cards.isEmpty {
                clearButton(label: "Clear all", spoken: "Clear the cards", id: "clear-all") {
                    model.clear(model.cards.cards)
                }
            }
        }
        .padding(.horizontal, 16)
        .padding(.bottom, 4)
    }

    private func groupView(_ group: Cards.Group) -> some View {
        let isOpen = model.open.contains(group.name)
        let still = reduceMotion
        return VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Text(group.name)
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(Theme.fg)
                    .accessibilityIdentifier("group-\(group.name)")
                Text("\(group.cards.count)")
                    .font(.caption)
                    .foregroundStyle(Theme.muted)
                    .accessibilityLabel("\(group.cards.count) cards")
                Spacer(minLength: 8)
                if isOpen && group.cards.count > 1 {
                    Button("Show less") {
                        withAnimation(move) { _ = model.open.remove(group.name) }
                    }
                    .font(.subheadline)
                    .foregroundStyle(Theme.accent)
                    .frame(minHeight: 44)
                }
                clearButton(label: "Clear", spoken: "Clear the group \(group.name)", id: "clear-group-\(group.name)") {
                    model.clear(group.cards)
                }
            }
            .frame(minHeight: 44)
            PileView(
                group: group,
                open: isOpen,
                now: model.now,
                onOpenPile: { withAnimation(move) { _ = model.open.insert(group.name) } },
                onCard: { model.sheet = $0 },
                onOpenSession: { open($0.session) },
                onSnooze: { cards in withAnimation(move) { model.snooze(cards) } },
                onClear: { cards in withAnimation(move) { model.clear(cards) } }
            )
        }
        .onGeometryChange(for: Bool.self) { $0.frame(in: .scrollView).minY < 0 } action: { above in
            if above { passed += 1 }
        }
        .scrollTransition(axis: .vertical) { content, phase in
            let shrinks = !still && phase == .topLeading
            return content
                .scaleEffect(shrinks ? 0.93 : 1, anchor: .bottom)
                .opacity(shrinks ? 0.4 : 1)
        }
    }

    private func other(_ lines: [OtherLine]) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 8) {
                Text("Other sessions")
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(Theme.fg)
                    .accessibilityAddTraits(.isHeader)
                Text("\(lines.count)")
                    .font(.caption)
                    .foregroundStyle(Theme.muted)
            }
            .frame(minHeight: 44)
            ForEach(lines) { line in
                Button { open(line.session) } label: {
                    HStack(spacing: 8) {
                        Text(line.session.name)
                            .foregroundStyle(Theme.fg)
                            .lineLimit(1)
                        Text(line.word)
                            .foregroundStyle(Theme.muted)
                            .lineLimit(1)
                        Spacer(minLength: 8)
                        Text(line.session.host)
                            .font(.caption)
                            .foregroundStyle(Theme.faint)
                    }
                    .font(.subheadline)
                    .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                    .contentShape(Rectangle())
                }
                .accessibilityLabel("\(line.session.name), \(line.word), \(line.session.host)")
                .accessibilityHint("Opens the session")
                .accessibilityIdentifier("other-\(line.session.name)")
                Divider().overlay(Theme.hair)
            }
        }
    }

    @ViewBuilder
    private func empty(_ cards: Cards) -> some View {
        if model.links.allSatisfy({ $0.state == nil }) {
            Text("Connecting to \(model.links.map(\.label).joined(separator: ", "))…")
                .foregroundStyle(Theme.muted)
                .frame(minHeight: 44)
        } else {
            let working = cards.other.filter { $0.word == "Working" }.count
            VStack(alignment: .leading, spacing: 6) {
                Text("Nothing needs you")
                    .font(.title3)
                    .foregroundStyle(Theme.fg)
                Text(working == 1 ? "1 session works." : "\(working) sessions work.")
                    .foregroundStyle(Theme.muted)
            }
            .padding(.vertical, 12)
        }
    }

    /// The session's pane: its finished turn is seen.
    private func open(_ session: PhoneSession) {
        guard let host = model.host(of: session) else { return }
        model.opened(session)
        onSession(host, session.number)
    }

    /// `✕`, which turns into its label; the second tap runs `clear`. Clearing answers nothing.
    private func clearButton(label: String, spoken: String, id: String, clear: @escaping () -> Void) -> some View {
        let key = id
        let on = armed == key
        return Button {
            if on {
                armed = nil
                withAnimation(move) { clear() }
            } else {
                withAnimation(move) { armed = key }
                Task {
                    try? await Task.sleep(for: .seconds(4))
                    if armed == key { withAnimation(move) { armed = nil } }
                }
            }
        } label: {
            Text(on ? label : "✕")
                .font(.subheadline.weight(on ? .semibold : .regular))
                .foregroundStyle(on ? Theme.neg : Theme.muted)
                .padding(.horizontal, on ? 12 : 0)
                .frame(minWidth: 44, minHeight: 44)
                .contentShape(Rectangle())
        }
        .accessibilityLabel(on ? label : spoken)
        .accessibilityIdentifier(id)
    }

    private var move: Animation {
        reduceMotion ? .easeInOut(duration: 0.2) : .spring(response: 0.5, dampingFraction: 0.85)
    }

    static func dot(_ phase: NeedsYouModel.Phase) -> Color {
        switch phase {
        case .live: Theme.accent
        case .connecting: Theme.muted
        case .asleep, .fallback: Theme.faint
        }
    }

    static func word(_ phase: NeedsYouModel.Phase) -> String {
        switch phase {
        case .live: "live"
        case .connecting: "connecting"
        case .asleep: "asleep"
        case .fallback: "needs an update"
        }
    }
}
