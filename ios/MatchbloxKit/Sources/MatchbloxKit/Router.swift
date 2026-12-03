import Foundation

/// The session a tap names: a card, a link, a buzz or the kept place. A link and the kept place
/// carry no name (""); the feed's sessions give it (`Router.named`).
public struct SessionTarget: Equatable, Sendable {
    public let host: Host
    public let id: String
    public var name: String

    public init(host: Host, id: String, name: String) {
        self.host = host
        self.id = id
        self.name = name
    }
}

/// An open session and where `‹` returns.
public struct SessionPlace: Equatable, Sendable {
    public var target: SessionTarget
    public let from: Route

    public init(target: SessionTarget, from: Route) {
        self.target = target
        self.from = from
    }
}

/// What Pocket shows: a base route, the session open over it, and home or Live Activity over
/// the raw console. Native mode never shows the console; raw mode never shows a session.
public struct Router: Equatable, Sendable {
    public enum Layer: Equatable, Sendable { case home, island }

    /// Under an open session, where it came from.
    public private(set) var base: Route
    public private(set) var session: SessionPlace?
    /// Drawn over the raw console only.
    public private(set) var layer: Layer?
    /// Sessions opened so far: a second tap on the same session opens it again.
    public private(set) var opens = 0
    /// Sessions left whose streams the app has still to close; it empties the list.
    public var closing: [SessionPlace] = []

    /// A kept session opens over Needs you, so `‹` goes there.
    public init(first: Route, raw: Bool = false) {
        guard case .session(let host, let id, let name) = first else {
            base = first
            return
        }
        base = .needsYou
        open(SessionTarget(host: host, id: id, name: name), from: .needsYou, raw: raw)
    }

    public mutating func open(_ target: SessionTarget, from: Route, raw: Bool) {
        if raw {
            console(target.host)
            return
        }
        leave()
        layer = nil
        base = from
        session = SessionPlace(target: target, from: from)
        opens += 1
    }

    /// A tapped `matchblox://open`: a session by its id opens over Needs you; a link with no id
    /// opens Needs you. In raw mode every link of a paired host opens its console.
    public mutating func open(_ link: OpenLink, hosts: [Host], raw: Bool) {
        guard let host = hosts.first(where: { host8($0.fingerprint) == link.host }) else {
            go(hosts.isEmpty ? .scan : .hosts)
            return
        }
        if raw {
            console(host)
        } else if let id = link.id {
            open(SessionTarget(host: host, id: id, name: ""), from: .needsYou, raw: false)
        } else {
            go(.needsYou)
        }
    }

    /// The session a link names by its id, on a paired host.
    public static func target(of link: OpenLink, hosts: [Host]) -> SessionTarget? {
        guard let id = link.id, let host = hosts.first(where: { host8($0.fingerprint) == link.host }) else { return nil }
        return SessionTarget(host: host, id: id, name: "")
    }

    public mutating func back() {
        if session != nil {
            leave()
            return
        }
        switch layer {
        case .island: layer = .home
        case .home, nil: layer = nil
        }
    }

    /// `BOX`: home, over the raw console so `‹` finds it as it was.
    public mutating func box() {
        if case .console = base {
            leave()
            layer = .home
        } else {
            go(.hosts)
        }
    }

    public mutating func go(_ next: Route) {
        leave()
        if case .console = base, layer != nil, next == .island {
            layer = .island
            return
        }
        layer = nil
        base = next
    }

    /// The feed's name for the open session, which a link and the kept place do not carry.
    public mutating func named(_ sessions: [PhoneSession], on host: Host) {
        guard let place = session, place.target.host == host,
              let name = sessions.first(where: { $0.id == place.target.id })?.name else { return }
        session?.target.name = name
    }

    /// The console of `host` on its list; the one already open stays as it was.
    private mutating func console(_ host: Host) {
        if case .console(let live) = base, live == host {
            leave()
            layer = nil
        } else {
            go(.console(host))
        }
    }

    private mutating func leave() {
        guard let session else { return }
        closing.append(session)
        self.session = nil
    }
}
