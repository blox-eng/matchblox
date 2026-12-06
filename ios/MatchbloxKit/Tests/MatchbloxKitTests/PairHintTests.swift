import XCTest
@testable import MatchbloxKit

final class PairHintTests: XCTestCase {
    func testThisMacGetsTheRemoteLoginLine() {
        XCTAssertEqual(
            PairHint.remoteLogin(linkHost: "Laptop.local.", localNames: ["laptop"]),
            "This Mac pairs with itself over SSH: turn on Remote Login in System Settings › General › Sharing."
        )
    }

    func testAnotherMachineGetsNone() {
        XCTAssertNil(PairHint.remoteLogin(linkHost: "desk", localNames: ["laptop", "laptop.local"]))
    }

    func testEmptyNamesGetNone() {
        XCTAssertNil(PairHint.remoteLogin(linkHost: "", localNames: []))
        XCTAssertNil(PairHint.remoteLogin(linkHost: "", localNames: [""]))
    }
}
