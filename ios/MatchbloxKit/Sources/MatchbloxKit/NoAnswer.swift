/// Pocket's own try after a console does not answer: one, after a count, then only the
/// button, so a host whose console never answers is not opened again and again. An answer
/// gives the next silence its own try again.
public struct NoAnswer: Equatable, Sendable {
    private var tried = false

    public init() {}

    /// The seconds to count down to Pocket's own try, or nil once it is spent.
    public var count: Int? { tried ? nil : Opening.retryCount }

    public mutating func retried() { tried = true }

    public mutating func answered() { tried = false }
}
