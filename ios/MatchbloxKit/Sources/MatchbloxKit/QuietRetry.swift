import Foundation

/// What the console does when a connect fails. iOS brings the network back after Pocket is
/// active, and a phone moves between networks, so a host Pocket reached before is tried again
/// for as long as the console is on screen: no tap brings it back. Past `window` the console
/// says that it is still trying. A changed host key or a refused key needs the person, and a
/// host never reached may have a wrong address: those leave for the Reach screen at once.
public struct QuietRetry: Equatable, Sendable {
    public enum Next: Equatable, Sendable {
        /// `says`: the tries have run past `window`, so the console says it is still trying.
        case retry(after: Duration, says: Bool)
        case leave
    }

    public static let window = Duration.seconds(20)
    private static let waits: [Duration] = [.seconds(1), .seconds(2), .seconds(4), .seconds(8), .seconds(10)]

    private let reachedBefore: Bool
    private var tries = 0
    private var firstFailure: ContinuousClock.Instant?

    public init(reachedBefore: Bool) {
        self.reachedBefore = reachedBefore
    }

    public mutating func next(after failure: ConnectFailure, at now: ContinuousClock.Instant) -> Next {
        switch failure {
        case .hostKeyChanged, .refused: return .leave
        case .unreachable, .closed: break
        }
        guard reachedBefore else { return .leave }
        let first = firstFailure ?? now
        firstFailure = first
        let wait = Self.waits[min(tries, Self.waits.count - 1)]
        tries += 1
        return .retry(after: wait, says: now - first >= Self.window)
    }
}

/// Keys typed while the console comes back. They go to the host once it is there; a flood
/// past `limit` is not held.
public struct HeldKeys: Equatable, Sendable {
    public static let limit = 4096
    private var keys = Data()

    public init() {}

    public mutating func hold(_ data: Data) {
        guard keys.count + data.count <= Self.limit else { return }
        keys.append(data)
    }

    public mutating func take() -> Data? {
        guard !keys.isEmpty else { return nil }
        defer { keys = Data() }
        return keys
    }

    public mutating func drop() {
        keys = Data()
    }
}
