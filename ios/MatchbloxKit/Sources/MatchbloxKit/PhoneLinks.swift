/// The computers that feed Needs you, each under a name of its own taken from its pairing. A
/// host's stream never names itself: every session it sends is claimed under its link's name,
/// so a host that says it is another computer cannot take that computer's cards or answers.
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

    /// The state as this link's: the state and every session carry the link's name.
    public func claim(_ state: PhoneState, for id: Int) -> PhoneState {
        guard let name = names[id] else { return state }
        var claimed = state
        claimed.host = name
        claimed.sessions = state.sessions.map { session in
            var session = session
            session.host = name
            return session
        }
        return claimed
    }

    /// The link a claimed session came on.
    public func link(of session: PhoneSession) -> Int? {
        names.first(where: { $0.value == session.host })?.key
    }
}
