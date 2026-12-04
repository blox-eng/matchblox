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
            meters = hosts.first?.meters ?? (name == state.host ? state.meters : [])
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
