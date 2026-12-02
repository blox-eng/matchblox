import Foundation

/// Where Pocket was when it left: a host's console, and the session it opened there. The next
/// launch opens it again. Needs you or the hosts screen forgets it: the owner left the console.
public struct LastPlace {
    private let defaults: UserDefaults
    private static let hostKey = "pocket.last.host"
    private static let targetKey = "pocket.last.target"
    /// Builds before ids kept the session's number here.
    private static let numberKey = "pocket.last.session"

    public init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
    }

    /// Keeps a console's host and session; Needs you and the hosts screen clear them. Other
    /// screens, such as a host out of reach, leave the place as it was. The demo is never kept.
    public func remember(_ route: Route) {
        switch route {
        case .console(let host, let target) where !host.isDemo:
            defaults.set(host.fingerprint, forKey: Self.hostKey)
            defaults.removeObject(forKey: Self.numberKey)
            switch target {
            case .id(let id): defaults.set("id:" + id, forKey: Self.targetKey)
            case .number(let n): defaults.set("n:\(n)", forKey: Self.targetKey)
            case nil: defaults.removeObject(forKey: Self.targetKey)
            }
        case .needsYou, .hosts:
            defaults.removeObject(forKey: Self.hostKey)
            defaults.removeObject(forKey: Self.targetKey)
            defaults.removeObject(forKey: Self.numberKey)
        default:
            break
        }
    }

    /// The kept console, while its host is still paired.
    public func route(hosts: [Host]) -> Route? {
        guard let fingerprint = defaults.string(forKey: Self.hostKey),
              let host = hosts.first(where: { $0.fingerprint == fingerprint }) else { return nil }
        return .console(host, open: target())
    }

    /// The session kept for this host's console: Try again on a host out of reach opens it again.
    public func session(on host: Host) -> SessionTarget? {
        defaults.string(forKey: Self.hostKey) == host.fingerprint ? target() : nil
    }

    private func target() -> SessionTarget? {
        if let kept = defaults.string(forKey: Self.targetKey) {
            if kept.hasPrefix("id:") { return .id(String(kept.dropFirst(3))) }
            if kept.hasPrefix("n:"), let n = Int(kept.dropFirst(2)), n > 0 { return .number(n) }
            return nil
        }
        let n = defaults.integer(forKey: Self.numberKey)
        return n > 0 ? .number(n) : nil
    }
}
