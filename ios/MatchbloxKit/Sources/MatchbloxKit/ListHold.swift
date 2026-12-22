import Foundation

/// The list as the person sees it while they use it: no row moves under a finger or the
/// pointer because a session was used more elsewhere. The desk's order shows once the person
/// looks away. A row that changes group still moves at once: a session that starts asking goes
/// to NEEDS YOU whatever the hold. The console holds its list by the same rule
/// (`desklist.Hold`).
public enum ListHold {
    /// How long after the last touch the list keeps its places.
    public static let rest: TimeInterval = 5

    /// One group of the list: its name, and its rows' ids in order.
    public struct Group<ID: Hashable>: Equatable {
        public var name: String
        public var ids: [ID]

        public init(name: String, ids: [ID]) {
            self.name = name
            self.ids = ids
        }
    }

    /// `fresh` as the person sees it: inside each group, the rows that were drawn in that group
    /// keep their drawn order, in the places those rows have in `fresh`. A new row, or one that
    /// changed group, keeps its place in `fresh`.
    public static func order<ID: Hashable>(shown: [Group<ID>], fresh: [Group<ID>]) -> [Group<ID>] {
        fresh.map { group in
            let drawn = shown.first { $0.name == group.name }?.ids ?? []
            var rank: [ID: Int] = [:]
            for (i, id) in drawn.enumerated() where rank[id] == nil {
                rank[id] = i
            }
            let kept = group.ids.filter { rank[$0] != nil }.sorted { rank[$0, default: 0] < rank[$1, default: 0] }
            var ids = group.ids
            var next = kept.makeIterator()
            for (i, id) in group.ids.enumerated() where rank[id] != nil {
                if let held = next.next() { ids[i] = held }
            }
            return Group(name: group.name, ids: ids)
        }
    }

    /// One strip across groups. Keep each session in place when its status changes,
    /// drop ended sessions and append arrivals in desk order.
    public static func strip<Row: Identifiable>(shown: [Row.ID], fresh: [Row]) -> [Row] {
        var remaining = Dictionary(fresh.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        let kept = shown.compactMap { remaining.removeValue(forKey: $0) }
        return kept + fresh.compactMap { remaining.removeValue(forKey: $0.id) }
    }

    /// Tells whether the list holds: while the pointer rests on it, and until `rest` after the
    /// last touch or after the pointer leaves.
    public struct Clock: Equatable {
        private var until: Date?
        private var over = false

        public init() {}

        public mutating func touched(at now: Date) {
            until = now.addingTimeInterval(ListHold.rest)
        }

        /// The pointer comes over the list, or leaves it.
        public mutating func pointer(over: Bool, at now: Date) {
            self.over = over
            if !over { touched(at: now) }
        }

        public func holds(at now: Date) -> Bool {
            if over { return true }
            guard let until else { return false }
            return now < until
        }
    }
}
