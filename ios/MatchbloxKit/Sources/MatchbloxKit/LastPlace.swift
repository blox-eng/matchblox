import Foundation

/// Where Pocket was when it left: a host's console and the session it opened there, or a
/// session by its phone id. The next launch opens it again. Needs you or the hosts screen
/// forgets it: the owner left the place.
public struct LastPlace {
    private let defaults: UserDefaults
    private static let hostKey = "pocket.last.host"
    private static let sessionKey = "pocket.last.session"
    private static let idKey = "pocket.last.id"

    public init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
    }

    /// Keeps a console's host and session, or a session's host and phone id (never its name);
    /// Needs you and the hosts screen clear them. Other screens, such as a host out of reach,
    /// leave the place as it was. The demo is never kept.
    public func remember(_ route: Route) {
        switch route {
        case .console(let host, let session) where !host.isDemo:
            defaults.set(host.fingerprint, forKey: Self.hostKey)
            defaults.set(session ?? 0, forKey: Self.sessionKey)
            defaults.removeObject(forKey: Self.idKey)
        case .session(let host, let id, _) where !host.isDemo:
            defaults.set(host.fingerprint, forKey: Self.hostKey)
            defaults.set(id, forKey: Self.idKey)
            defaults.removeObject(forKey: Self.sessionKey)
        case .needsYou, .hosts:
            defaults.removeObject(forKey: Self.hostKey)
            defaults.removeObject(forKey: Self.sessionKey)
            defaults.removeObject(forKey: Self.idKey)
        default:
            break
        }
    }

    /// The kept place, while its host is still paired.
    public func route(hosts: [Host]) -> Route? {
        guard let fingerprint = defaults.string(forKey: Self.hostKey),
              let host = hosts.first(where: { $0.fingerprint == fingerprint }) else { return nil }
        if let id = defaults.string(forKey: Self.idKey) {
            return OpenLink.isPhoneID(id) ? .session(host, id: id, name: "") : nil
        }
        let session = defaults.integer(forKey: Self.sessionKey)
        return .console(host, open: session > 0 ? session : nil)
    }
}
