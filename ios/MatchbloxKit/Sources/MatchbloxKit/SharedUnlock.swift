/// One Face ID unlock for every paired computer: the feeds that connect at once wait on one
/// evaluation, and its context opens each one's key. A refused evaluation fails every feed that
/// waits on it, and the next open asks again. The unlock keeps the console's grace (`KeptUnlock`).
public actor SharedUnlock<Context> {
    private let evaluate: @Sendable () async throws -> Context
    private let now: @Sendable () -> ContinuousClock.Instant
    private var kept: KeptUnlock<Context>
    private var evaluating = false
    private var waiting: [CheckedContinuation<Void, Error>] = []

    public init(
        evaluate: @escaping @Sendable () async throws -> Context,
        invalidate: @escaping @Sendable (Context) -> Void,
        now: @escaping @Sendable () -> ContinuousClock.Instant = { .now }
    ) {
        self.evaluate = evaluate
        self.now = now
        kept = KeptUnlock(invalidate: invalidate)
    }

    /// Opens one computer's key with the kept unlock, or with the one evaluation every feed
    /// that asks now shares.
    public func open<Key>(_ load: @Sendable (Context) throws -> Key) async throws -> Key {
        try load(try await context())
    }

    public func backgrounded() {
        kept.backgrounded(at: now())
    }

    public func returned() {
        kept.returned(at: now())
    }

    public func drop() {
        kept.drop()
    }

    private func context() async throws -> Context {
        while evaluating {
            try await withCheckedThrowingContinuation { waiting.append($0) }
        }
        if let context = kept.use(at: now()) { return context }
        evaluating = true
        do {
            let context = try await evaluate()
            kept.keep(context)
            wake(nil)
            return context
        } catch {
            wake(error)
            throw error
        }
    }

    private func wake(_ error: Error?) {
        evaluating = false
        let all = waiting
        waiting = []
        for wait in all {
            if let error { wait.resume(throwing: error) } else { wait.resume() }
        }
    }
}
