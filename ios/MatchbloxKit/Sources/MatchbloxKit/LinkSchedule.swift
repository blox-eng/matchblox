import Foundation

public enum LinkEvent: Equatable, Sendable {
    case foreground
    case background
    case dialed
    case dialFailed(ConnectFailure)
    /// Any envelope from the host.
    case heard
    case pong
    /// The transport closed.
    case ended
    case pathSatisfied
    case sessionShown(Bool)
    case tryAgain
}

public enum LinkAction: Equatable, Sendable {
    case dial
    case ping
    case hangUp
    /// Dim what shows: the host has said nothing for `deadAfter`.
    case dead
    case stop(ConnectFailure)
}

/// When Pocket's one link to a computer dials, pings and hangs up. The service drops a phone
/// that says nothing for 15 s, so the link pings every 5 s, also through the background grace.
/// A link the host is silent on for 12 s is dead and dials again, so the screen dims within
/// 20 s of a drop. Back in the foreground a live link is probed: no pong in 2 s and it dials
/// again from the first retry wait. A failed dial waits as `QuietRetry` does, capped at 2 s
/// while a session shows; a refused key or a changed host key stops.
public struct LinkSchedule: Equatable, Sendable {
    public static let pingEvery = Duration.seconds(5)
    public static let deadAfter = Duration.seconds(12)
    public static let probe = Duration.seconds(2)
    public static let backgroundGrace = Duration.seconds(30)
    private static let sessionWait = Duration.seconds(2)

    private enum State: Equatable, Sendable {
        case idle
        case dialing
        case waiting(until: ContinuousClock.Instant)
        case live(heard: ContinuousClock.Instant, ping: ContinuousClock.Instant, probe: ContinuousClock.Instant?)
        case stopped
    }

    private var state = State.idle
    private var retry = QuietRetry(reachedBefore: true)
    private var sessionShown = false
    private var backgroundAt: ContinuousClock.Instant?

    public init() {}

    public mutating func on(_ event: LinkEvent, at now: ContinuousClock.Instant) -> [LinkAction] {
        switch event {
        case .foreground:
            backgroundAt = nil
            switch state {
            case .idle, .waiting:
                return redial()
            case .live(let heard, _, _):
                state = .live(heard: heard, ping: now + Self.pingEvery, probe: now + Self.probe)
                return [.ping]
            case .dialing, .stopped:
                return []
            }
        case .background:
            backgroundAt = now
            return []
        case .dialed:
            guard state == .dialing else { return [] }
            state = .live(heard: now, ping: now + Self.pingEvery, probe: nil)
            return []
        case .dialFailed(let failure):
            guard state == .dialing else { return [] }
            return wait(after: failure, at: now)
        case .ended:
            switch state {
            case .dialing, .live: return wait(after: .closed("ended"), at: now)
            case .idle, .waiting, .stopped: return []
            }
        case .heard, .pong:
            guard case .live(_, let ping, _) = state else { return [] }
            retry = QuietRetry(reachedBefore: true)
            state = .live(heard: now, ping: ping, probe: nil)
            return []
        case .pathSatisfied:
            guard case .waiting = state else { return [] }
            state = .dialing
            return [.dial]
        case .sessionShown(let shown):
            sessionShown = shown
            if shown, case .waiting(let until) = state, until > now + Self.sessionWait {
                state = .waiting(until: now + Self.sessionWait)
            }
            return []
        case .tryAgain:
            switch state {
            case .idle, .waiting, .stopped: return redial()
            case .dialing, .live: return []
            }
        }
    }

    public mutating func tick(at now: ContinuousClock.Instant) -> [LinkAction] {
        if let backgroundAt, now - backgroundAt >= Self.backgroundGrace, state != .idle, state != .stopped {
            state = .idle
            return [.hangUp]
        }
        switch state {
        case .waiting(let until) where now >= until:
            state = .dialing
            return [.dial]
        case .live(_, _, let probe?) where now >= probe:
            return redial()
        case .live(let heard, _, _) where now - heard >= Self.deadAfter:
            state = .dialing
            return [.dead, .dial]
        case .live(let heard, let ping, let probe) where now >= ping:
            state = .live(heard: heard, ping: now + Self.pingEvery, probe: probe)
            return [.ping]
        default:
            return []
        }
    }

    private mutating func redial() -> [LinkAction] {
        retry = QuietRetry(reachedBefore: true)
        state = .dialing
        return [.dial]
    }

    private mutating func wait(after failure: ConnectFailure, at now: ContinuousClock.Instant) -> [LinkAction] {
        switch retry.next(after: failure, at: now) {
        case .leave:
            state = .stopped
            return [.stop(failure)]
        case .retry(let after, _):
            state = .waiting(until: now + (sessionShown ? min(after, Self.sessionWait) : after))
            return []
        }
    }
}
