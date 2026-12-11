import Foundation

/// The stoker's head on Pocket's Stoker screen: four states, and the haptic each change plays
/// (DESIGN.md §4, the stoker's head). A session that needs the owner never grows the flame:
/// the head stays at rest and shows one line.
public struct StokerFace: Equatable, Sendable {
    public enum State: Equatable, Sendable {
        case rest, listen, work, speak
    }

    public enum Feel: Equatable, Sendable {
        case none, tick, pulse, twoTaps
    }

    public struct Release: Equatable, Sendable {
        public let wantsAnswer: Bool
        public let feel: Feel
    }

    public private(set) var state = State.rest
    public private(set) var needsYou = false

    public init() {}

    public var line: String? {
        state == .rest && needsYou ? "A session needs you" : nil
    }

    /// The finger goes down: listen, also over a spoken answer (it cuts in).
    @discardableResult
    public mutating func press() -> Feel {
        state = .listen
        return .tick
    }

    /// The finger lifts. Words go to work; a hold with no words goes back to rest, quietly.
    @discardableResult
    public mutating func release(heard: String) -> Release {
        guard state == .listen else { return Release(wantsAnswer: false, feel: .none) }
        if heard.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            state = .rest
            return Release(wantsAnswer: false, feel: .none)
        }
        state = .work
        return Release(wantsAnswer: true, feel: .none)
    }

    @discardableResult
    public mutating func answered() -> Feel {
        guard state == .work else { return .none }
        state = .speak
        return .none
    }

    @discardableResult
    public mutating func spoke() -> Feel {
        guard state == .speak else { return .none }
        state = .rest
        return .pulse
    }

    /// Listening or speaking stops without an answer: a cancelled touch, the app leaving the screen.
    public mutating func cancel() {
        state = .rest
    }

    /// Two taps only when a session starts to wait, never again while it still waits.
    @discardableResult
    public mutating func setNeedsYou(_ waits: Bool) -> Feel {
        defer { needsYou = waits }
        return waits && !needsYou ? .twoTaps : .none
    }
}
