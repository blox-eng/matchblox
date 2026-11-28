import XCTest
import MatchbloxKit

final class KeptUnlockTests: XCTestCase {
    private final class Context {
        var invalid = false
    }

    private let start = ContinuousClock.now

    private func kept(_ context: Context) -> KeptUnlock<Context> {
        var unlock = KeptUnlock<Context> { $0.invalid = true }
        unlock.keep(context)
        return unlock
    }

    func testOnTheScreenTheUnlockServesEveryReconnect() {
        let context = Context()
        let unlock = kept(context)
        XCTAssertTrue(unlock.context === context)
        XCTAssertFalse(context.invalid)
    }

    func testAShortTripKeepsIt() {
        let context = Context()
        var unlock = kept(context)
        unlock.backgrounded(at: start)
        unlock.returned(at: start + .seconds(60))
        XCTAssertTrue(unlock.context === context)
        XCTAssertFalse(context.invalid)
    }

    func testPastTheWindowItIsInvalidated() {
        let context = Context()
        var unlock = kept(context)
        unlock.backgrounded(at: start)
        unlock.returned(at: start + UnlockGrace.window + .seconds(1))
        XCTAssertNil(unlock.context)
        XCTAssertTrue(context.invalid)
    }

    func testAStoppedStreamInvalidatesIt() {
        let context = Context()
        var unlock = kept(context)
        unlock.drop()
        XCTAssertNil(unlock.context)
        XCTAssertTrue(context.invalid)
    }

    func testANewUnlockInvalidatesTheOld() {
        let old = Context()
        var unlock = kept(old)
        unlock.keep(Context())
        XCTAssertTrue(old.invalid)
    }
}
