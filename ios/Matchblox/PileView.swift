import MatchbloxKit
import SwiftUI

/// One group's cards. Folded, the newest card is on top with the next two tucked under it and
/// a count badge on its corner; a tap opens the pile. Open, the cards stand in a column.
struct PileView: View {
    let group: Cards.Group
    let open: Bool
    let now: Date
    /// What the match head highlights: `pile <name>` or a card's id.
    let lit: String?
    /// `Can't reach desk yet · seen 4 min ago` for a card of a computer the feed cannot reach.
    let away: (Card) -> String?
    let onOpenPile: () -> Void
    let onCard: (Card) -> Void
    let onOpenSession: (Card) -> Void
    let onSnooze: ([Card]) -> Void
    let onClear: ([Card]) -> Void

    @State private var heights: [String: Double] = [:]
    /// The card, or `pile`, whose swipe actions show.
    @State private var revealed: String?
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private var folded: Bool { group.cards.count > 1 && !open }

    var body: some View {
        let cards = group.cards
        let pile = PileLayout.pile(heights: cards.map { heights[$0.id] ?? 96 }, open: !folded)
        ZStack(alignment: .topTrailing) {
            stack(cards, pile)
            if folded {
                Text("\(cards.count)")
                    .font(.caption.weight(.bold))
                    .foregroundStyle(Theme.bg)
                    .frame(minWidth: 24, minHeight: 24)
                    .background(Theme.accent, in: Circle())
                    .offset(x: 6, y: -8)
                    .allowsHitTesting(false)
                    .accessibilityIdentifier("badge-\(group.name)")
            }
        }
        .swipeable(enabled: folded, actions: pileActions(cards), revealed: shows("pile")) { onClear(cards) }
    }

    private func stack(_ cards: [Card], _ pile: PileLayout.Pile) -> some View {
        let column = ZStack(alignment: .top) {
            ForEach(Array(cards.enumerated()), id: \.element.id) { i, card in
                cardView(card, at: i, place: pile.places[i], count: cards.count)
            }
        }
        .frame(height: CGFloat(pile.height), alignment: .top)
        .frame(maxWidth: .infinity)
        .animation(motion(0), value: open)
        let element = column
            .accessibilityElement(children: folded ? .ignore : .contain)
            .accessibilityLabel(folded ? Self.pileLabel(cards) : "")
            .accessibilityHint(folded ? "Opens the pile" : "")
            .accessibilityAddTraits(folded ? .isButton : [])
            .accessibilityIdentifier(folded ? "pile-\(group.name)" : "")
        return element
            .accessibilityAction { if folded { onOpenPile() } }
            .accessibilityAction(named: "Snooze") { if folded { onSnooze(cards) } }
            .accessibilityAction(named: "Clear") { if folded { onClear(cards) } }
    }

    private func cardView(_ card: Card, at i: Int, place: PileLayout.CardPlace, count: Int) -> some View {
        let isLit = lit == card.id || (i == 0 && lit == "pile " + group.name)
        let face = CardView(card: card, now: now, showsText: place.showsText, lit: isLit, away: away(card))
            .onGeometryChange(for: Double.self) { Double($0.size.height) } action: { heights[card.id] = $0 }
            .contentShape(Rectangle())
            .onTapGesture { tap(card) }
        let spoken = face
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(.isButton)
            // A folded pile's cards are not cards of their own: the pile stands for them.
            .accessibilityIdentifier(folded ? "tucked-\(card.session.name)" : "card-\(card.session.name)")
            .accessibilityAction(named: "Snooze") { onSnooze([card]) }
            .accessibilityAction(named: "Clear") { onClear([card]) }
        return spoken
            .swipeable(enabled: !folded, actions: actions(card), revealed: shows(card.id)) { onClear([card]) }
            .scaleEffect(CGFloat(place.scale), anchor: .bottom)
            .offset(y: CGFloat(place.offset))
            .opacity(place.visible ? 1 : 0)
            .zIndex(Double(count - i))
            // Folded, the pile is the one element: its cards are not on their own.
            .accessibilityHidden(!place.visible || folded)
            .animation(motion(i), value: open)
    }

    /// A tap closes the swipe actions that show; else it opens the pile, or the card's sheet.
    private func tap(_ card: Card) {
        if revealed != nil {
            withAnimation(motion(0)) { revealed = nil }
        } else if folded {
            onOpenPile()
        } else {
            onCard(card)
        }
    }

    private func shows(_ key: String) -> Binding<Bool> {
        Binding(get: { revealed == key }, set: { revealed = $0 ? key : nil })
    }

    private func actions(_ card: Card) -> [SwipeAction] {
        [
            SwipeAction(title: "Snooze", tint: Theme.wash) { onSnooze([card]) },
            card.kind == .done
                ? SwipeAction(title: "Open", tint: Theme.hair) { onOpenSession(card) }
                : SwipeAction(title: "Answer", tint: Theme.hair) { onCard(card) },
            SwipeAction(title: "Clear", tint: Theme.neg) { onClear([card]) },
        ]
    }

    private func pileActions(_ cards: [Card]) -> [SwipeAction] {
        [
            SwipeAction(title: "Snooze", tint: Theme.wash) { onSnooze(cards) },
            SwipeAction(title: "Show", tint: Theme.hair) { onOpenPile() },
            SwipeAction(title: "Clear", tint: Theme.neg) { onClear(cards) },
        ]
    }

    /// Piles open and fold on a spring with the cards 30 ms apart; Reduce Motion makes it a short
    /// ease with no stagger.
    private func motion(_ i: Int) -> Animation {
        reduceMotion
            ? .easeInOut(duration: 0.2)
            : .spring(response: 0.5, dampingFraction: 0.85).delay(Double(i) * 0.03)
    }

    static func pileLabel(_ cards: [Card]) -> String {
        cards.map(\.session.name).joined(separator: ", ") + ", \(cards.count) cards"
    }
}

/// A card as an iPhone notification: the agent's mark, repo and computer, its age, the session
/// name with its state chip, and two lines of the question or the said line.
struct CardView: View {
    let card: Card
    let now: Date
    var showsText = true
    /// The match head's highlight is on it.
    var lit = false
    /// The card's computer cannot be reached: the card dims and says since when.
    var away: String?

    private var shape: RoundedRectangle { RoundedRectangle(cornerRadius: 18, style: .continuous) }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                Text(CardText.mark(card.session.agent))
                    .foregroundStyle(Theme.accent)
                    .accessibilityHidden(true)
                Text(CardText.source(card.session))
                    .font(.caption2)
                    .foregroundStyle(Theme.muted)
                    .lineLimit(1)
                Spacer(minLength: 8)
                Text(CardText.age(card.at, now: now))
                    .font(.caption2)
                    .foregroundStyle(Theme.faint)
            }
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Text(card.session.name)
                    .font(.headline)
                    .foregroundStyle(Theme.fg)
                    .lineLimit(1)
                Spacer(minLength: 8)
                chip
            }
            Text(CardText.line(card))
                .font(.subheadline)
                .foregroundStyle(Theme.muted)
                .lineLimit(2)
                .frame(maxWidth: .infinity, alignment: .leading)
            if let away {
                Text(away)
                    .font(.caption)
                    .foregroundStyle(Theme.faint)
            }
        }
        .opacity(showsText ? (away == nil ? 1 : 0.55) : 0)
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(.ultraThinMaterial, in: shape)
        .background(Theme.wash.opacity(0.6), in: shape)
        .overlay(shape.strokeBorder(lit ? Theme.accent : Theme.hair, lineWidth: lit ? 2 : 1))
    }

    private var chip: some View {
        Text(CardText.chip(card.kind))
            .font(.caption.weight(.semibold))
            .padding(.horizontal, 8)
            .padding(.vertical, 2)
            .foregroundStyle(card.kind == .done ? Theme.fg : Theme.bg)
            .background(card.kind == .done ? Theme.hair : (card.kind == .allow ? Theme.warn : Theme.accent), in: Capsule())
    }
}

/// The words a card shows.
enum CardText {
    static func mark(_ agent: String) -> String {
        switch agent {
        case "claude": "✻"
        case "codex": "❋"
        default: "●"
        }
    }

    static func source(_ s: PhoneSession) -> String {
        [s.repo, s.host].filter { !$0.isEmpty }.joined(separator: " · ").uppercased()
    }

    static func chip(_ kind: Card.Kind) -> String {
        switch kind {
        case .asks: "Asks"
        case .allow: "Allow?"
        case .done: "Done"
        }
    }

    /// The question for an ask; the said line for an approval or a finished turn.
    static func line(_ card: Card) -> String {
        if card.kind == .asks, let q = card.session.ask?.questions.first?.question, !q.isEmpty { return q }
        return card.session.said.last ?? ""
    }

    /// `4 min ago`, or `just now`.
    static func ago(_ at: Date, now: Date) -> String {
        let age = age(at, now: now)
        return age == "now" ? "just now" : age + " ago"
    }

    static func age(_ at: Date?, now: Date) -> String {
        guard let at else { return "" }
        let minutes = Int(now.timeIntervalSince(at) / 60)
        switch minutes {
        case ..<1: return "now"
        case ..<60: return "\(minutes) min"
        case ..<1440: return "\(minutes / 60) h"
        default: return "\(minutes / 1440) d"
        }
    }
}

/// One action behind a swiped card or pile.
struct SwipeAction: Identifiable {
    let title: String
    let tint: Color
    let run: () -> Void

    var id: String { title }
}

/// A swipe left as on an iPhone notification: past 60 pt the actions show, past 290 pt it
/// clears in one move. A swipe right rubber-bands back and does nothing.
struct Swipeable: ViewModifier {
    static let commit: CGFloat = 60
    static let clear: CGFloat = 290
    static let width: CGFloat = 76

    let enabled: Bool
    let actions: [SwipeAction]
    let onLongSwipe: () -> Void
    @Binding var revealed: Bool

    @State private var drag: CGFloat = 0
    @State private var past = false
    /// Count the commit points and the long swipes, for a light and a firm tick.
    @State private var commits = 0
    @State private var clears = 0
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    func body(content: Content) -> some View {
        let rest = revealed ? -Self.width * CGFloat(actions.count) : 0
        let x = rest + drag
        content
            .offset(x: x)
            .background(alignment: .trailing) {
                if enabled && x < -1 {
                    HStack(spacing: 6) {
                        ForEach(actions) { action in
                            Button {
                                withAnimation(settle) { revealed = false }
                                action.run()
                            } label: {
                                Text(action.title)
                                    .font(.footnote.weight(.semibold))
                                    .foregroundStyle(Theme.fg)
                                    .frame(width: Self.width - 6)
                                    .frame(maxHeight: .infinity)
                                    .background(action.tint, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                            }
                        }
                    }
                    .frame(minHeight: 44)
                }
            }
            .simultaneousGesture(swipe(rest: rest), including: enabled ? .all : .subviews)
            .sensoryFeedback(.impact(weight: .light), trigger: commits)
            .sensoryFeedback(.impact(weight: .heavy), trigger: clears)
    }

    private func swipe(rest: CGFloat) -> some Gesture {
        DragGesture(minimumDistance: 16)
            .onChanged { value in
                let t = value.translation
                guard abs(t.width) > abs(t.height) else { return }
                // Right of the resting place the card only gives a little, and springs back.
                let moved = rest + t.width
                drag = moved > 0 ? t.width - moved + moved * 0.15 : t.width
                let now = rest + drag < -Self.commit
                if now && !past { commits += 1 }
                past = now
            }
            .onEnded { value in
                let end = rest + value.translation.width
                past = false
                withAnimation(settle) {
                    drag = 0
                    if end < -Self.clear {
                        revealed = false
                    } else {
                        revealed = end < -Self.commit && abs(value.translation.width) > abs(value.translation.height)
                    }
                }
                if end < -Self.clear {
                    clears += 1
                    onLongSwipe()
                }
            }
    }

    private var settle: Animation {
        reduceMotion ? .easeInOut(duration: 0.2) : .spring(response: 0.35, dampingFraction: 0.85)
    }
}

extension View {
    func swipeable(enabled: Bool, actions: [SwipeAction], revealed: Binding<Bool>, onLongSwipe: @escaping () -> Void) -> some View {
        modifier(Swipeable(enabled: enabled, actions: actions, onLongSwipe: onLongSwipe, revealed: revealed))
    }
}
