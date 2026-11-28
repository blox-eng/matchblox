import Foundation

/// Where each card of a group's pile sits. Folded, the newest card is on top and the next
/// two are tucked under it, each `peek` lower and `scaleStep` narrower, their text hidden;
/// the rest stay hidden. Open, the cards stand in a column `gap` apart.
public enum PileLayout {
    public static let peek = 11.0
    public static let scaleStep = 0.055
    public static let tucked = 2
    public static let gap = 8.0

    public struct CardPlace: Equatable, Sendable {
        /// From the pile's top to the card's top, in points.
        public let offset: Double
        /// The card's width scale; its height is its own.
        public let scale: Double
        public let visible: Bool
        public let showsText: Bool

        public init(offset: Double, scale: Double, visible: Bool, showsText: Bool) {
            self.offset = offset
            self.scale = scale
            self.visible = visible
            self.showsText = showsText
        }
    }

    public struct Pile: Equatable, Sendable {
        public let places: [CardPlace]
        public let height: Double

        public init(places: [CardPlace], height: Double) {
            self.places = places
            self.height = height
        }
    }

    /// `heights` are the cards' own heights, newest first.
    public static func pile(heights: [Double], open: Bool, gap: Double = PileLayout.gap) -> Pile {
        guard let top = heights.first else { return Pile(places: [], height: 0) }
        if open {
            var places: [CardPlace] = []
            var y = 0.0
            for h in heights {
                places.append(CardPlace(offset: y, scale: 1, visible: true, showsText: true))
                y += h + gap
            }
            return Pile(places: places, height: y - gap)
        }
        var places: [CardPlace] = []
        var bottom = top
        for (i, h) in heights.enumerated() {
            let depth = min(i, tucked)
            let offset = i > tucked ? places[tucked].offset : max(0, top + peek * Double(depth) - h)
            places.append(CardPlace(
                offset: offset,
                scale: 1 - scaleStep * Double(depth),
                visible: i <= tucked,
                showsText: i == 0
            ))
            if i <= tucked { bottom = max(bottom, offset + h) }
        }
        return Pile(places: places, height: bottom)
    }
}
