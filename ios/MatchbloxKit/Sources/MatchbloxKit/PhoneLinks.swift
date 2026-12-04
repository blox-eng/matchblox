/// The computers that feed home, each under a name of its own taken from its pairing. A host's
/// stream never names itself: its own sessions are claimed under its link's name, and the app
/// routes every row by the link it came on, so a host that says it is another computer cannot
/// take that computer's rows or answers.
public struct PhoneLinks: Equatable, Sendable {
    /// Each link's name, by link id.
    public private(set) var names: [Int: String] = [:]

    public init() {}

    /// The link's name: its paired label, numbered when another link has that name.
    public mutating func add(id: Int, label: String) -> String {
        var name = label
        var n = 2
        while names.values.contains(name) {
            name = "\(label) \(n)"
            n += 1
        }
        names[id] = name
        return name
    }

    public mutating func remove(id: Int) {
        names[id] = nil
    }

    /// The state as this link's: the computer's own sessions, marked `own`, and its own entry in
    /// `hosts` carry the link's name. The rows of other machines the desk lists keep the names the
    /// desk gives them: they come on this link all the same, and the app routes them by it.
    public func claim(_ state: PhoneState, for id: Int) -> PhoneState {
        guard let name = names[id] else { return state }
        let desk = state.host
        var claimed = state
        claimed.host = name
        claimed.sessions = state.sessions.map { session in
            var session = session
            if session.host == desk || session.host.isEmpty {
                session.host = name
                session.own = true
            }
            return session
        }
        claimed.hosts = state.hosts.map { host in
            var host = host
            if host.name == desk {
                host.name = name
                host.own = true
            }
            return host
        }
        return claimed
    }
}
