import Foundation

/// What a tap or a hold of the match head does.
public enum HeadAction: Equatable, Sendable {
    case none
    /// Opens the folded pile of this group.
    case openPile(String)
    /// Raises the card's sheet.
    case sheet(Card)
    /// Opens the session's pane.
    case openSession(PhoneSession)
}

/// The stops the match head's highlight steps through, top to bottom: a folded pile is one
/// stop, an open pile one per card, and each line of Other sessions one.
public struct HeadStops: Equatable, Sendable {
    public enum Stop: Equatable, Sendable {
        case pile(Cards.Group)
        case card(Card)
        case other(OtherLine)
    }

    public let stops: [Stop]
    public private(set) var index: Int

    /// `open` holds the names of the open piles.
    public init(groups: [Cards.Group], open: Set<String>, other: [OtherLine], index: Int = 0) {
        var stops: [Stop] = []
        for group in groups {
            if group.cards.count > 1 && !open.contains(group.name) {
                stops.append(.pile(group))
            } else {
                stops.append(contentsOf: group.cards.map { Stop.card($0) })
            }
        }
        stops.append(contentsOf: other.map { Stop.other($0) })
        self.stops = stops
        self.index = Self.clamp(index, stops.count)
    }

    public var current: Stop? {
        stops.indices.contains(index) ? stops[index] : nil
    }

    public mutating func step(_ by: Int) {
        index = Self.clamp(index + by, stops.count)
    }

    public func tap() -> HeadAction {
        guard let current = self.current else { return .none }
        switch current {
        case .pile(let group): return .openPile(group.name)
        case .card(let card): return .sheet(card)
        case .other(let line): return .openSession(line.session)
        }
    }

    /// A pile's hold opens its top card's session.
    public func hold() -> HeadAction {
        guard let current = self.current else { return .none }
        switch current {
        case .pile(let group):
            guard let top = group.cards.first else { return .none }
            return .openSession(top.session)
        case .card(let card): return .openSession(card.session)
        case .other(let line): return .openSession(line.session)
        }
    }

    private static func clamp(_ i: Int, _ count: Int) -> Int {
        max(0, min(i, count - 1))
    }
}
