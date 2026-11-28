/// One Face ID unlock kept for the reconnects of a stream, under the console's grace: it holds
/// while Pocket is on the screen and for `UnlockGrace.window` after it leaves. Past the window,
/// or when the stream stops, the unlock is invalidated and the next connect asks again.
public struct KeptUnlock<Context> {
    public private(set) var context: Context?
    private var grace = UnlockGrace()
    private let invalidate: (Context) -> Void

    public init(invalidate: @escaping (Context) -> Void) {
        self.invalidate = invalidate
    }

    public mutating func keep(_ context: Context) {
        drop()
        self.context = context
    }

    public mutating func backgrounded(at instant: ContinuousClock.Instant) {
        grace.backgrounded(at: instant)
    }

    public mutating func returned(at instant: ContinuousClock.Instant) {
        if !grace.returned(at: instant) { drop() }
    }

    public mutating func drop() {
        if let context { invalidate(context) }
        context = nil
    }
}
