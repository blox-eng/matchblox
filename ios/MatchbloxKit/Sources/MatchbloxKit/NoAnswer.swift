/// Pocket's own tries after a console does not answer: each after a count, for
/// `Opening.retryFor` from the first silence, then only the button, so a host whose console
/// never answers is not opened again and again. An answer gives the next silence its tries.
public struct NoAnswer: Equatable, Sendable {
    private var since: ContinuousClock.Instant?

    public init() {}

    /// The seconds to count down to Pocket's next own try, or nil once its time is spent.
    public mutating func count(at now: ContinuousClock.Instant) -> Int? {
        let first = since ?? now
        since = first
        return now - first < Opening.retryFor ? Opening.retryCount : nil
    }

    public mutating func answered() { since = nil }
}
