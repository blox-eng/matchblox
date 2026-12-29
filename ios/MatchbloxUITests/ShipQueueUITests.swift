import XCTest

/// SHIP in the demo: the work that waits to merge, in its order, and the merge from a session's
/// sidebar (#743). The demo has no face to check and no computer to merge on.
final class ShipQueueUITests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
    }

    @MainActor
    private func launched(_ extra: String) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-openDemoHost", "-uiTestTerminalText", extra]
        app.launch()
        XCTAssertTrue(app.buttons["chip-all"].waitForExistence(timeout: 30), app.debugDescription)
        return app
    }

    /// The sidebar of api-fix, the demo's session, which opens in its chat.
    @MainActor
    private func openSidebar(_ app: XCUIApplication) {
        let row = app.descendants(matching: .any)["row-desk-api-fix"]
        XCTAssertTrue(row.waitForExistence(timeout: 30), app.debugDescription)
        row.press(forDuration: 0.8)
        let details = app.buttons["chat-context"]
        XCTAssertTrue(details.waitForExistence(timeout: 30), app.debugDescription)
        details.tap()
        let sidebar = app.descendants(matching: .any).matching(identifier: "chat-context-sidebar").firstMatch
        XCTAssertTrue(sidebar.waitForExistence(timeout: 10), app.debugDescription)
    }

    @MainActor
    func testShipGroupShowsItsOrder() {
        let app = launched("-demoShip")
        var last: CGFloat = 0
        for (name, says) in [
            ("kindle-web", "1 in SHIP, #214, can merge"), ("ember-billing", "2 in SHIP, #219, behind"),
            ("flint-auth", "3 in SHIP, #205, ci 14/30, 5 open"),
        ] {
            let row = app.descendants(matching: .any)["row-desk-" + name]
            for _ in 0..<8 where !row.exists { app.swipeUp() }
            XCTAssertTrue(row.waitForExistence(timeout: 5), app.debugDescription)
            XCTAssertTrue(row.label.contains(says), row.label)
            XCTAssertGreaterThan(row.frame.minY, last, name + " is not under the one before it")
            last = row.frame.minY
        }
    }

    @MainActor
    func testMergeFromTheSidebar() {
        let app = launched("-demoShip")
        openSidebar(app)
        XCTAssertTrue(app.staticTexts["1 in SHIP · it can merge now"].exists, app.debugDescription)
        XCTAssertTrue(app.buttons["Review 3 files"].exists, "the merge hides the review: \(app.debugDescription)")
        let next = app.buttons["chat-context-next"]
        XCTAssertEqual(next.label, "Merge #24")
        next.tap()
        let merge = app.buttons["ship-merge"]
        XCTAssertTrue(merge.waitForExistence(timeout: 10), app.debugDescription)
        for line in ["acme/hearth · into main", "commit 3f9a2c1", "30 checks passed"] {
            XCTAssertTrue(app.staticTexts[line].exists, "the sheet does not say \(line): \(app.debugDescription)")
        }
        merge.tap()
        let says = app.descendants(matching: .any)["ship-merge-says"].firstMatch
        let merged = XCTNSPredicateExpectation(predicate: NSPredicate(format: "label == %@", "Merged #24"), object: says)
        XCTAssertEqual(XCTWaiter().wait(for: [merged], timeout: 10), .completed, says.label)
        XCTAssertFalse(merge.exists, "a second merge is offered")
    }

    @MainActor
    func testTheSecondWaits() {
        let app = launched("-demoShipSecond")
        openSidebar(app)
        XCTAssertTrue(app.staticTexts["Merges after docs"].exists, app.debugDescription)
        XCTAssertEqual(app.buttons["chat-context-next"].label, "Review 3 files")
        XCTAssertFalse(app.buttons["Merge #24"].exists)
    }

    @MainActor
    func testTakeOutOfShip() {
        let app = launched("-demoShip")
        openSidebar(app)
        let queue = app.buttons["chat-context-queue"]
        XCTAssertEqual(queue.label, "Take out of SHIP")
        queue.tap()
        XCTAssertTrue(app.staticTexts["Taken out of SHIP"].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(app.buttons["chat-context-queue"].label, "Add to SHIP")
        XCTAssertFalse(app.buttons["Merge #24"].exists)
    }
}
