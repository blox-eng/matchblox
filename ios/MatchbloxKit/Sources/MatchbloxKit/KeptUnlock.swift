/// One Face ID unlock kept for the reconnects of a stream, under the console's grace: it holds
/// while Pocket is on the screen and for `UnlockGrace.window` after it leaves. Past the window,
/// or when the last feed lets it go (`drop`), the unlock is invalidated and the next connect asks again.
public struct KeptUnlock<Context> {
    public private(set) var context: Context?
    /// When Pocket left the screen, while it is away.
    private var leftAt: ContinuousClock.Instant?
    private let invalidate: (Context) -> Void

    public init(invalidate: @escaping (Context) -> Void) {
        self.invalidate = invalidate
    }

    public mutating func keep(_ context: Context) {
        drop()
        self.context = context
        leftAt = nil
    }

    public mutating func backgrounded(at instant: ContinuousClock.Instant) {
        leftAt = instant
    }

    public mutating func returned(at instant: ContinuousClock.Instant) {
        if !holds(at: instant) { drop() }
        leftAt = nil
    }

    /// The unlock for a connect at `instant`: nil, and invalidated, past the window, even when
    /// the connect comes before `returned`.
    public mutating func use(at instant: ContinuousClock.Instant) -> Context? {
        if !holds(at: instant) { drop() }
        return context
    }

    public mutating func drop() {
        if let context { invalidate(context) }
        context = nil
    }

    private func holds(at instant: ContinuousClock.Instant) -> Bool {
        guard let leftAt else { return true }
        return instant - leftAt <= UnlockGrace.window
    }
}
