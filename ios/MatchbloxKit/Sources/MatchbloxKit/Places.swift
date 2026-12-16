import Foundation

/// The person's own order of a group's rows: each a place, higher first; 0 is no place, which
/// sorts after every placed row. A drop sets as few places as it can.
public enum Places {
    /// The step between two places the person sets.
    public static let step = 1000.0

    /// A place between the row above (higher) and the row below; nil: no row there.
    public static func between(above: Double?, below: Double?) -> Double {
        switch (above, below) {
        case (nil, nil): step
        case (nil, let below?): below + step
        case (let above?, nil): above / 2
        case (let above?, let below?): (above + below) / 2
        }
    }

    /// The places a drop sets when the row at `from` moves to `to` (SwiftUI's `onMove` offset,
    /// counted before the row leaves), each by its index in `places`. When the rows around the
    /// drop leave no room (a row above it has no place), every row of the group takes a place in
    /// its new order.
    public static func moves(_ places: [Double], from: Int, to: Int) -> [(index: Int, place: Double)] {
        var order = Array(places.indices)
        let moved = order.remove(at: from)
        order.insert(moved, at: to > from ? to - 1 : to)
        guard order != Array(places.indices), let at = order.firstIndex(of: from) else { return [] }
        let above = at > 0 ? places[order[at - 1]] : nil
        let below = at < order.count - 1 ? places[order[at + 1]] : nil
        if above.map({ $0 > 0 }) ?? true {
            let p = between(above: above, below: below)
            if p > 0, p > (below ?? 0), p < (above ?? .infinity) {
                return [(from, p)]
            }
        }
        return order.enumerated().compactMap { k, i in
            let p = Double(order.count - k) * step
            return places[i] == p ? nil : (i, p)
        }
    }
}
