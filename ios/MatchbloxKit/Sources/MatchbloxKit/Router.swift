import Foundation

/// The session a tap names: a card, a link, a buzz or the kept place. A link and the kept place
/// carry no name (""); the feed's sessions give it (`Router.named`).
public struct SessionTarget: Equatable, Sendable {
    public let host: Host
    public let id: String
    public var name: String
    /// The machine the paired desk relays the session to, "" for the desk's own; nil when the
    /// tap does not know (a link, a buzz, the kept place), and the desk's list names it.
    public let machine: String?

    public init(host: Host, id: String, name: String, machine: String? = nil) {
        self.host = host
        self.id = id
        self.name = name
        self.machine = machine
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
/// the raw console or the open session. Native mode never shows the console; raw mode never
/// shows a session.
public struct Router: Equatable, Sendable {
    public enum Layer: Equatable, Sendable { case home, island, stoker }

    /// Under an open session, where it came from.
    public private(set) var base: Route
    public private(set) var session: SessionPlace?
    /// Drawn over the raw console or the open session, which stays open under it.
    public private(set) var layer: Layer?
    /// Sessions opened so far: a second tap on the same session opens it again.
    public private(set) var opens = 0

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
            open(SessionTarget(host: host, id: id, name: "", machine: link.machine), from: .needsYou, raw: false)
        } else {
            go(.needsYou)
        }
    }

    /// The session a link names by its id, on a paired host, on the machine the link names.
    public static func target(of link: OpenLink, hosts: [Host]) -> SessionTarget? {
        guard let id = link.id, let host = hosts.first(where: { host8($0.fingerprint) == link.host }) else { return nil }
        return SessionTarget(host: host, id: id, name: "", machine: link.machine)
    }

    /// A layer goes first: from home over a session, `‹` finds the session as it was.
    public mutating func back() {
        switch layer {
        case .island, .stoker: layer = .home
        case .home: layer = nil
        case nil: session = nil
        }
    }

    /// `BOX`: home, over the raw console or the open session, so `‹` finds it as it was.
    public mutating func box() {
        if case .console = base {
            session = nil
            layer = .home
        } else if session != nil {
            layer = .home
        } else {
            go(.hosts)
        }
    }

    public mutating func go(_ next: Route) {
        if layer != nil, next == .island || next == .stoker, session != nil || onConsole {
            layer = next == .island ? .island : .stoker
            return
        }
        session = nil
        layer = nil
        base = next
    }

    /// The feed's name for the open session, which a link and the kept place do not carry.
    public mutating func named(_ sessions: [PhoneSession], on host: Host) {
        guard let place = session, place.target.host == host,
              let name = sessions.first(where: { $0.id == place.target.id })?.name else { return }
        session?.target.name = name
    }

    private var onConsole: Bool {
        if case .console = base { return true }
        return false
    }

    /// The console of `host` on its list; the one already open stays as it was.
    private mutating func console(_ host: Host) {
        if case .console(let live) = base, live == host {
            session = nil
            layer = nil
        } else {
            go(.console(host))
        }
    }
}
