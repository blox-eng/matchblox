import MatchbloxKit
import SwiftUI

/// Pocket's first screen: the agents that need the owner, as cards piled by chain, repo or
/// computer, and one line for every other session.
struct NeedsYouView: View {
    @Bindable var model: NeedsYouModel
    /// A computer's console, on its list of sessions: nil unless `Raw console` is on.
    let onConsole: ((Host) -> Void)?
    /// One session's pane, by its phone id and name.
    let onSession: (Host, PhoneSession) -> Void
    /// Pocket's home, with its settings.
    let onSettings: () -> Void
    let onPair: () -> Void

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    /// Counts the groups that scrolled past the top, for a soft tick each.
    @State private var passed = 0
    /// The id of the ✕ tapped once. The second tap clears.
    @State private var armed: String?
    @State private var sidebar = false
    /// The session the sheet's Open session asked for. It opens once the sheet is gone: a push
    /// under a sheet still on screen leaves the session screen blank.
    @State private var opening: PhoneSession?

    var body: some View {
        GeometryReader { geo in
            let width = geo.size.width * 0.78
            ZStack(alignment: .leading) {
                if sidebar {
                    SidebarView(
                        model: model,
                        onConsole: onConsole,
                        onSpace: { space in
                            withAnimation(move) {
                                model.space = model.space == space ? nil : space
                                sidebar = false
                            }
                        },
                        onSettings: onSettings,
                        onPair: onPair
                    )
                    .frame(width: width)
                    .transition(.move(edge: .leading))
                }
                main
                    .scaleEffect(sidebar && !reduceMotion ? 0.94 : 1)
                    .offset(x: sidebar ? width : 0)
                    .allowsHitTesting(!sidebar)
                    .accessibilityHidden(sidebar)
                    .overlay {
                        if sidebar {
                            Color.clear
                                .contentShape(Rectangle())
                                .offset(x: width)
                                .onTapGesture { withAnimation(move) { sidebar = false } }
                                .accessibilityLabel("Close the sidebar")
                                .accessibilityAddTraits(.isButton)
                        }
                    }
                // A swipe in from the left edge opens the sidebar.
                if !sidebar {
                    Color.clear
                        .frame(width: 16)
                        .contentShape(Rectangle())
                        .gesture(
                            DragGesture(minimumDistance: 12).onEnded { value in
                                if value.translation.width > 60 { withAnimation(move) { sidebar = true } }
                            }
                        )
                        .accessibilityHidden(true)
                }
            }
        }
        .background(Theme.bg.ignoresSafeArea())
    }

    private var main: some View {
        let cards = model.cards
        let groups = cards.groups(by: model.grouping)
        let stops = HeadStops(groups: groups, open: model.open, other: cards.other, index: model.head)
        let lit = Self.lit(stops.current)
        return VStack(alignment: .leading, spacing: 0) {
            header(count: cards.cards.count)
            switcher
            ScrollViewReader { proxy in
                ScrollView {
                    VStack(alignment: .leading, spacing: 18) {
                        notices
                        if groups.isEmpty {
                            empty(cards)
                        }
                        ForEach(groups) { group in
                            groupView(group, lit: lit)
                                .id("group " + group.name)
                        }
                        if !cards.other.isEmpty {
                            other(cards.other, lit: lit)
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
                .onChange(of: stops.index) { _, _ in
                    guard let target = Self.anchor(stops.current, groups: groups) else { return }
                    withAnimation(move) { proxy.scrollTo(target, anchor: .center) }
                }
                // Back from a session, the highlight is where it was.
                .onAppear {
                    guard stops.index > 0, let target = Self.anchor(stops.current, groups: groups) else { return }
                    proxy.scrollTo(target, anchor: .center)
                }
            }
            HeadControl(
                highlighted: Self.name(stops.current),
                onStep: { by in
                    var next = stops
                    next.step(by)
                    model.head = next.index
                },
                onTap: { run(stops.tap()) },
                onHold: { run(stops.hold()) }
            )
        }
        .background(Theme.bg.ignoresSafeArea())
        .sensoryFeedback(.impact(weight: .light), trigger: model.open) { old, new in new.count > old.count }
        .sensoryFeedback(.impact(flexibility: .soft, intensity: 0.5), trigger: passed)
        .sensoryFeedback(.impact(flexibility: .soft, intensity: 0.5), trigger: model.head)
        .sensoryFeedback(.impact(weight: .light), trigger: model.sheet?.id) { _, new in new != nil }
        .sensoryFeedback(.impact(weight: .heavy), trigger: model.sends)
        .sensoryFeedback(.impact(weight: .heavy), trigger: model.clears)
        .sensoryFeedback(.impact(weight: .heavy), trigger: model.banner?.id) { _, new in new != nil }
        .overlay(alignment: .top) {
            if let banner = model.banner {
                CardView(card: banner, now: model.now)
                    .shadow(color: .black.opacity(0.4), radius: 12, y: 6)
                    .padding(.horizontal, 12)
                    .onTapGesture { model.sheet = banner }
                    .accessibilityElement(children: .combine)
                    .accessibilityAddTraits(.isButton)
                    .accessibilityIdentifier("banner")
                    .transition(reduceMotion ? .opacity : .move(edge: .top).combined(with: .opacity))
            }
        }
        .animation(move, value: model.banner?.id)
        .overlay(alignment: .bottom) {
            if let toast = model.toast {
                Text(toast)
                    .font(.subheadline)
                    .foregroundStyle(Theme.fg)
                    .padding(.horizontal, 16)
                    .padding(.vertical, 10)
                    .background(.ultraThinMaterial, in: Capsule())
                    .overlay(Capsule().strokeBorder(Theme.hair, lineWidth: 1))
                    .padding(.bottom, 96)
                    .transition(.opacity)
            }
        }
        .animation(move, value: model.toast)
        .sheet(item: $model.sheet, onDismiss: {
            guard let session = opening else { return }
            opening = nil
            open(session)
        }) { card in
            AnswerSheet(card: card, model: model) {
                opening = card.session
                model.sheet = nil
            }
        }
    }

    private func run(_ action: HeadAction) {
        switch action {
        case .none: break
        case .openPile(let name): withAnimation(move) { _ = model.open.insert(name) }
        case .sheet(let card): model.sheet = card
        case .openSession(let session): open(session)
        }
    }

    /// The key of what the head highlights: a pile, a card or a line of Other sessions.
    static func lit(_ stop: HeadStops.Stop?) -> String? {
        guard let stop else { return nil }
        return switch stop {
        case .pile(let group): "pile " + group.name
        case .card(let card): card.id
        case .other(let line): "other " + line.id
        }
    }

    static func name(_ stop: HeadStops.Stop?) -> String {
        guard let stop else { return "" }
        return switch stop {
        case .pile(let group): group.cards.first?.session.name ?? group.name
        case .card(let card): card.session.name
        case .other(let line): line.session.name
        }
    }

    /// Where the list scrolls to keep the highlight in view.
    static func anchor(_ stop: HeadStops.Stop?, groups: [Cards.Group]) -> String? {
        guard let stop else { return nil }
        return switch stop {
        case .pile(let group): "group " + group.name
        case .card(let card): groups.first(where: { $0.cards.contains(card) }).map { "group " + $0.name }
        case .other(let line): "other " + line.id
        }
    }

    private func header(count: Int) -> some View {
        HStack(spacing: 10) {
            Button { withAnimation(move) { sidebar = true } } label: {
                Text("☰")
                    .font(.title3)
                    .foregroundStyle(Theme.fg)
                    .frame(minWidth: 44, minHeight: 44)
                    .contentShape(Rectangle())
            }
            .accessibilityLabel("Sidebar")
            Text("Needs you · \(count)")
                .font(.title3.weight(.semibold))
                .foregroundStyle(Theme.fg)
                .accessibilityAddTraits(.isHeader)
            Spacer(minLength: 8)
            ForEach(model.links) { link in
                let chip = HStack(spacing: 5) {
                    Circle()
                        .fill(Self.dot(link.phase))
                        .frame(width: 8, height: 8)
                    Text(link.label)
                        .font(.caption)
                        .foregroundStyle(Theme.muted)
                        .lineLimit(1)
                }
                .frame(minHeight: 44)
                Group {
                    if let onConsole {
                        Button { onConsole(link.host) } label: { chip.contentShape(Rectangle()) }
                            .accessibilityHint("Opens the console of \(link.label)")
                    } else {
                        chip
                            .accessibilityElement(children: .ignore)
                            .accessibilityAddTraits(.isStaticText)
                    }
                }
                .accessibilityLabel("\(link.label), \(Self.word(link.phase))")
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
            if let space = model.space {
                Button { withAnimation(move) { model.space = nil } } label: {
                    Text("\(space) ✕")
                        .font(.subheadline)
                        .foregroundStyle(Theme.accent)
                        .frame(minHeight: 44)
                        .contentShape(Rectangle())
                }
                .accessibilityLabel("Every space")
                .accessibilityHint("Shows the sessions of every repo")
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

    private func groupView(_ group: Cards.Group, lit: String?) -> some View {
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
                    .accessibilityLabel(group.cards.count == 1 ? "1 card" : "\(group.cards.count) cards")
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
                lit: lit,
                away: { model.reachLine($0.session) },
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

    private func other(_ lines: [OtherLine], lit: String?) -> some View {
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
                    .padding(.horizontal, 8)
                    .background(lit == "other " + line.id ? Theme.wash : Color.clear, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                    .overlay(alignment: .leading) {
                        if lit == "other " + line.id {
                            Capsule().fill(Theme.accent).frame(width: 3, height: 22)
                        }
                    }
                    .contentShape(Rectangle())
                }
                .id("other " + line.id)
                .accessibilityLabel("\(line.session.name), \(line.word), \(line.session.host)")
                .accessibilityHint("Opens the session")
                .accessibilityIdentifier("other-\(line.session.name)")
                Divider().overlay(Theme.hair)
            }
        }
    }

    /// A computer that needs an update, or a feed that stopped: one line each, and a way on. A
    /// cancelled Face ID stops every computer with one line and one Try again.
    @ViewBuilder
    private var notices: some View {
        ForEach(model.links) { link in
            if case .outdated(let outdated) = link.phase {
                let line = Text(Opening.fallbackLine(host: link.label, update: outdated))
                    .foregroundStyle(Theme.warn)
                    .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                if let onConsole {
                    Button { onConsole(link.host) } label: {
                        line.contentShape(Rectangle())
                    }
                    .accessibilityHint("Opens the console of \(link.label)")
                } else {
                    line
                }
            }
        }
        ForEach(model.problems, id: \.self) { problem in
            HStack(spacing: 12) {
                Text(problem)
                    .foregroundStyle(Theme.neg)
                Button("Try again") { model.retry(problem) }
                    .foregroundStyle(Theme.accent)
                    .frame(minHeight: 44)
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
                ForEach(model.reachLines, id: \.self) { line in
                    Text(line)
                        .foregroundStyle(Theme.muted)
                }
            }
            .padding(.vertical, 12)
        }
    }

    /// The session's pane: its finished turn is seen.
    private func open(_ session: PhoneSession) {
        guard let host = model.host(of: session) else { return }
        model.opened(session)
        onSession(host, session)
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
        case .connecting, .reaching(_, says: false): Theme.muted
        case .reaching(_, says: true), .outdated: Theme.faint
        }
    }

    static func word(_ phase: NeedsYouModel.Phase) -> String {
        switch phase {
        case .live: "live"
        case .connecting, .reaching(_, says: false): "connecting"
        case .reaching(_, says: true): "can't reach yet"
        case .outdated: "needs an update"
        }
    }
}
