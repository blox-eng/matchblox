import MatchbloxKit
import SwiftUI

/// One group's cards. Folded, the newest card is on top with the next two tucked under it and
/// a count badge on its corner; a tap opens the pile. Open, the cards stand in a column.
struct PileView: View {
    let group: Cards.Group
    let open: Bool
    let now: Date
    let onOpenPile: () -> Void
    let onCard: (Card) -> Void

    @State private var heights: [String: Double] = [:]
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private var folded: Bool { group.cards.count > 1 && !open }

    var body: some View {
        let cards = group.cards
        let pile = PileLayout.pile(heights: cards.map { heights[$0.id] ?? 96 }, open: !folded)
        ZStack(alignment: .topTrailing) {
            ZStack(alignment: .top) {
                ForEach(Array(cards.enumerated()), id: \.element.id) { i, card in
                    let place = pile.places[i]
                    CardView(card: card, now: now, showsText: place.showsText)
                        .onGeometryChange(for: Double.self) { Double($0.size.height) } action: { heights[card.id] = $0 }
                        .scaleEffect(CGFloat(place.scale), anchor: .bottom)
                        .offset(y: CGFloat(place.offset))
                        .opacity(place.visible ? 1 : 0)
                        .zIndex(Double(cards.count - i))
                        .contentShape(Rectangle())
                        .onTapGesture { folded ? onOpenPile() : onCard(card) }
                        .accessibilityElement(children: .combine)
                        .accessibilityAddTraits(.isButton)
                        .accessibilityIdentifier("card-\(card.session.name)")
                        .accessibilityHidden(!place.visible)
                        .animation(motion(i), value: open)
                }
            }
            .frame(height: CGFloat(pile.height), alignment: .top)
            .frame(maxWidth: .infinity)
            .animation(motion(0), value: open)
            .accessibilityElement(children: folded ? .ignore : .contain)
            .accessibilityLabel(folded ? Self.pileLabel(cards) : "")
            .accessibilityHint(folded ? "Opens the pile" : "")
            .accessibilityAddTraits(folded ? .isButton : [])
            .accessibilityIdentifier(folded ? "pile-\(group.name)" : "")
            .accessibilityAction { if folded { onOpenPile() } }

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

    private let shape = RoundedRectangle(cornerRadius: 18, style: .continuous)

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
        }
        .opacity(showsText ? 1 : 0)
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(.ultraThinMaterial, in: shape)
        .background(Theme.wash.opacity(0.6), in: shape)
        .overlay(shape.strokeBorder(Theme.hair, lineWidth: 1))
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
