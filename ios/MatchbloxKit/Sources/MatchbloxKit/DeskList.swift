import Foundation

/// Home's rows for one chip: the desk's list as the desk sent it, filtered to one machine or
/// none. The desk owns the groups and their order; the phone starts a new group each time a
/// row's group changes, and never sorts.
public struct DeskList: Equatable, Sendable {
    public enum Chip: Hashable, Sendable {
        case all
        /// The paired computer's own rows.
        case own
        /// A machine the desk lists by this name: never the paired computer's own, which may
        /// share it.
        case machine(String)
    }

    public struct Group: Equatable, Sendable {
        public let name: String
        public var rows: [PhoneSession]
    }

    public let groups: [Group]
    /// The limits line: the chosen machine's, or under `All` the paired machine's.
    public let meters: [PhoneMeter]
    /// The machines the chip shows, each with its reach.
    public let hosts: [PhoneHost]
    /// The desk is an older matchblox that sends no list: its sessions show as it sends them.
    public let outdated: Bool

    /// `list` is the hello's: the state is the desk's own list.
    public init(state: PhoneState, chip: Chip = .all, list: Bool = true) {
        outdated = !list
        let rows: [PhoneSession]
        switch chip {
        case .all:
            rows = state.sessions
            meters = state.meters
            hosts = state.hosts
        case .own:
            rows = state.sessions.filter(\.own)
            hosts = state.hosts.filter(\.own)
            meters = state.meters
        case .machine(let name):
            rows = state.sessions.filter { !$0.own && $0.host == name }
            hosts = state.hosts.filter { !$0.own && $0.name == name }
            meters = hosts.first?.meters ?? []
        }
        var groups: [Group] = []
        for row in rows {
            if groups.last?.name == row.group {
                groups[groups.count - 1].rows.append(row)
            } else {
                groups.append(Group(name: row.group, rows: [row]))
            }
        }
        self.groups = groups
    }
}

extension DeskList {
    /// The group of what needs the person: the desk's first group, and the reviews' place.
    public static let needsYou = "NEEDS YOU"
    /// The group of the work that waits to merge, in the order it merges.
    public static let ship = "SHIP"
    /// The group of the held sessions: they show here and nowhere else.
    public static let held = "HELD"
    /// The desk's groups in their order.
    public static let order = [needsYou, ship, "WORKING", "QUIET", held]

    /// The numbers of SHIP as the list draws it: 1, 2, 3 from the top over the machines of each
    /// link. The desk numbered its own order, and a list that the person touches keeps an older
    /// one: with the desk's numbers a row would change its number under the finger.
    public struct Turns {
        private var last: [Int: Int] = [:]

        public init() {}

        /// `row` with its number, the next one of `link`.
        public mutating func next(_ row: PhoneSession, link: Int) -> PhoneSession {
            guard row.group == DeskList.ship, row.ship != nil else { return row }
            var row = row
            last[link, default: 0] += 1
            row.ship?.n = last[link, default: 0]
            return row
        }
    }

    /// Where a new section `name` goes among sections already in order: before the first that
    /// ranks after it. A name this app does not know ranks just before HELD.
    public static func place(_ name: String, among names: [String]) -> Int {
        func rank(_ n: String) -> Double {
            order.firstIndex(of: n).map(Double.init) ?? Double(order.count - 1) - 0.5
        }
        return names.firstIndex { rank($0) > rank(name) } ?? names.count
    }

    /// A row of home: a session of the desk's list, a review that waits for the owner, or a
    /// branch ready for review.
    public enum Entry<Review: Equatable>: Equatable {
        case session(PhoneSession)
        case review(Review)
        case ready(Review)
    }

    /// NEEDS YOU's rows with the reviews among them, in the desk's order: a review sits right after
    /// its session's row, and a review whose session is not in `rows` (it works, or is not
    /// listed) sits at the top, in the order given. `session` is a review's session's phone id,
    /// a session of the paired computer's own.
    public static func needsYou<Review: Equatable>(
        _ rows: [PhoneSession], reviews: [Review], session: (Review) -> String
    ) -> [Entry<Review>] {
        let here = Set(rows.filter(\.own).map(\.id))
        var top: [Entry<Review>] = []
        var after: [String: [Review]] = [:]
        for review in reviews {
            let id = session(review)
            if !id.isEmpty, here.contains(id) {
                after[id, default: []].append(review)
            } else {
                top.append(.review(review))
            }
        }
        var out = top
        for row in rows {
            out.append(.session(row))
            if row.own, let reviews = after.removeValue(forKey: row.id) {
                out += reviews.map { .review($0) }
            }
        }
        return out
    }

    /// `entries` with each branch ready for review right after its session's row and the reviews
    /// that follow it, in the order given. A branch whose session is another machine's, or is not
    /// among the rows, shows nowhere, as on the desk. `session` is a branch's session's phone id.
    public static func under<Review: Equatable>(
        _ entries: [Entry<Review>], ready: [Review], session: (Review) -> String
    ) -> [Entry<Review>] {
        guard !ready.isEmpty else { return entries }
        var after: [String: [Review]] = [:]
        for review in ready {
            after[session(review), default: []].append(review)
        }
        var out: [Entry<Review>] = []
        var pending: [Review] = []
        for entry in entries {
            if case .review = entry {
                out.append(entry)
                continue
            }
            out += pending.map { .ready($0) }
            pending = []
            out.append(entry)
            if case .session(let row) = entry, row.own, let mine = after.removeValue(forKey: row.id) {
                pending = mine
            }
        }
        return out + pending.map { .ready($0) }
    }
}

extension PhoneSession {
    /// It asks the person something now: a held session asks nothing, as it shows only in HELD
    /// (owner, 2026-12-09).
    public var asksYou: Bool { asks && group != DeskList.held }
}
