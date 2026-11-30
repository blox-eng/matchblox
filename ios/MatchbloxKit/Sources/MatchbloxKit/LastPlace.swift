import Foundation

/// Where Pocket was when it left: a host's console, and the session it opened there. The next
/// launch opens it again. Needs you or the hosts screen forgets it: the owner left the console.
public struct LastPlace {
    private let defaults: UserDefaults
    private static let hostKey = "pocket.last.host"
    private static let sessionKey = "pocket.last.session"

    public init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
    }

    /// Keeps a console's host and session; Needs you and the hosts screen clear them. Other
    /// screens, such as a host out of reach, leave the place as it was. The demo is never kept.
    public func remember(_ route: Route) {
        switch route {
        case .console(let host, let session) where !host.isDemo:
            defaults.set(host.fingerprint, forKey: Self.hostKey)
            defaults.set(session ?? 0, forKey: Self.sessionKey)
        case .needsYou, .hosts:
            defaults.removeObject(forKey: Self.hostKey)
            defaults.removeObject(forKey: Self.sessionKey)
        default:
            break
        }
    }

    /// The kept console, while its host is still paired.
    public func route(hosts: [Host]) -> Route? {
        guard let fingerprint = defaults.string(forKey: Self.hostKey),
              let host = hosts.first(where: { $0.fingerprint == fingerprint }) else { return nil }
        let session = defaults.integer(forKey: Self.sessionKey)
        return .console(host, open: session > 0 ? session : nil)
    }
}
