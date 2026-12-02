import XCTest

/// The terminal an agent's pane shows in, on the console and on the native session screen, and
/// the way into and out of that screen on the demo.
final class SessionTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
    }

    /// With `-uiTestTerminalText` the terminal's value is the lines it shows, and `ui-test-rows`
    /// lists each with its row's frame. The raw console's title row shows in both.
    @MainActor
    func testTheConsoleTerminalShowsItsLines() {
        let app = XCUIApplication()
        app.launchArguments = ["-openDemoHost", "-rawConsole", "-uiTestTerminalText"]
        app.launch()
        let desk = app.buttons["computer-desk"]
        XCTAssertTrue(desk.waitForExistence(timeout: 30), "Needs you did not show: " + app.debugDescription)
        desk.tap()

        let title = "matchblox · demo"
        let terminal = app.descendants(matching: .any)["demo-terminal"]
        XCTAssertTrue(terminal.waitForExistence(timeout: 30), app.debugDescription)
        let shown = XCTNSPredicateExpectation(predicate: NSPredicate(format: "value CONTAINS %@", title), object: terminal)
        XCTAssertEqual(XCTWaiter().wait(for: [shown], timeout: 30), .completed,
                       "the terminal's value holds no lines: \(terminal.value ?? "nil")")

        let rows = app.descendants(matching: .any)["ui-test-rows"]
        XCTAssertTrue(rows.exists, app.debugDescription)
        let lines = (rows.value as? String ?? "").components(separatedBy: "\n")
        guard let row = lines.first(where: { $0.contains(title) }),
              let tab = row.firstIndex(of: "\t") else {
            return XCTFail("no row holds the title: \(lines)")
        }
        let numbers = row[..<tab].split(separator: " ").compactMap { Double($0) }
        XCTAssertEqual(numbers.count, 4, row)
        guard numbers.count == 4 else { return }
        let frame = CGRect(x: numbers[0], y: numbers[1], width: numbers[2], height: numbers[3])
        XCTAssertGreaterThan(frame.height, 0, row)
        XCTAssertTrue(terminal.frame.insetBy(dx: -1, dy: -1).contains(frame),
                      "the title's row \(frame) is outside the terminal \(terminal.frame)")
    }

    /// The app switcher keeps a snapshot of the screen: away from it, the privacy cover hides the
    /// pane, and back on it the pane shows again.
    @MainActor
    func testTheAppSwitcherSeesNoPane() {
        let app = launched(extra: ["-uiTestCoverLog"])
        let terminal = openSession(app, "ios-native-list")
        sendToTheBackground(app)
        app.activate()
        let log = app.descendants(matching: .any)["ui-test-log"]
        XCTAssertTrue(log.waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertTrue((log.value as? String ?? "").contains("cover"), "the cover never showed: \(log.value ?? "nil")")
        XCTAssertTrue(app.descendants(matching: .any)["privacy-cover"].waitForNonExistence(timeout: 10), app.debugDescription)
        XCTAssertTrue(terminal.waitForExistence(timeout: 10), app.debugDescription)
    }

    /// A card's Open session opens the session screen on that agent's pane: no console.
    @MainActor
    func testATapOpensTheSessionScreen() {
        let app = launched()
        openSheet(app, "ios-native-list")
        app.buttons["Open session"].tap()
        let terminal = app.descendants(matching: .any)["session-terminal"]
        XCTAssertTrue(terminal.waitForExistence(timeout: 3), app.debugDescription)
        expect(terminal, holds: "ios-native-list · matchblox · desk")
        XCTAssertFalse(app.descendants(matching: .any)["demo-terminal"].exists, "the console opened")
    }

    @MainActor
    func testBackReturnsToNeedsYou() {
        let app = launched()
        let terminal = openSession(app, "ios-native-list")
        let back = app.buttons["back-needs-you"]
        XCTAssertEqual(back.label, "Back to Needs you")
        XCTAssertGreaterThanOrEqual(back.frame.height, 44)
        XCTAssertGreaterThanOrEqual(back.frame.width, 44)
        back.tap()
        expectNeedsYou(app)
        XCTAssertTrue(terminal.waitForNonExistence(timeout: 5), app.debugDescription)
    }

    @MainActor
    func testSwipeBackReturnsToNeedsYou() {
        let app = launched()
        let terminal = openSession(app, "ios-native-list")
        swipeInFromTheLeftEdge(app)
        expectNeedsYou(app)
        XCTAssertTrue(terminal.waitForNonExistence(timeout: 5), app.debugDescription)
    }

    /// BOX on the belt opens home in the session's place.
    @MainActor
    func testBoxOpensHome() {
        let app = launched()
        let terminal = openSession(app, "ios-native-list")
        let box = app.buttons["Home, the box"]
        let layouts = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Layouts")).firstMatch
        XCTAssertTrue(layouts.waitForExistence(timeout: 10), app.debugDescription)
        // The one-time BOX teach may hold the drawer open for a moment; a tap on the grip toggles
        // it. The Layouts element ends at the grip's right edge, and its middle takes no tap.
        let deadline = Date().addingTimeInterval(20)
        while !box.isHittable, Date() < deadline {
            let width = layouts.frame.width
            layouts.coordinate(withNormalizedOffset: CGVector(dx: (width - 18) / width, dy: 0.5)).tap()
            _ = box.waitForExistence(timeout: 2)
        }
        box.tap()
        XCTAssertTrue(app.staticTexts["▰ matchblox"].waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertTrue(terminal.waitForNonExistence(timeout: 5), "the session stayed open: \(app.debugDescription)")
    }

    /// A computer whose matchblox is too old stays on Needs you, its row says so, and no
    /// console opens in its place.
    @MainActor
    func testAnOutdatedHostStaysOnNeedsYou() {
        let app = XCUIApplication()
        app.launchArguments = ["-openDemoHost", "-demoOldHost"]
        app.launch()
        let desk = app.buttons["computer-desk"]
        XCTAssertTrue(desk.waitForExistence(timeout: 30), app.debugDescription)
        let says = XCTNSPredicateExpectation(predicate: NSPredicate(format: "label CONTAINS %@", "needs an update"), object: desk)
        XCTAssertEqual(XCTWaiter().wait(for: [says], timeout: 10), .completed, desk.label)
        XCTAssertFalse(app.descendants(matching: .any)["demo-terminal"].waitForExistence(timeout: 3), "the console opened")
        XCTAssertTrue(app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "Needs you")).firstMatch.exists, app.debugDescription)
    }

    /// A session that ended before the tap goes back to Needs you, which says so.
    @MainActor
    func testAGoneSessionGoesBackWithItsLine() {
        let app = launched(extra: ["-demoGone"])
        openSheet(app, "rate-limits")
        app.buttons["Open session"].tap()
        XCTAssertTrue(app.staticTexts["rate-limits ended on desk"].waitForExistence(timeout: 10), app.debugDescription)
        expectNeedsYou(app)
        XCTAssertFalse(app.descendants(matching: .any)["session-terminal"].exists, app.debugDescription)
    }

    /// The phone keeps no pane text on disk: after a session was open and closed, no file of the
    /// app's data container holds the demo pane's marker.
    @MainActor
    func testNoPaneTextOnDisk() {
        let app = launched(extra: ["-uiTestScanContainer"])
        let terminal = openSession(app, "ios-native-list")
        expect(terminal, holds: "PANE-MARKER-7f3a")
        app.buttons["back-needs-you"].tap()
        expectNeedsYou(app)
        sendToTheBackground(app)
        app.activate()
        let log = app.descendants(matching: .any)["ui-test-log"]
        XCTAssertTrue(log.waitForExistence(timeout: 10), app.debugDescription)
        let words = log.value as? String ?? ""
        XCTAssertTrue(words.contains("clean"), "no scan ran: \(words)")
        XCTAssertFalse(words.contains("found"), "a file holds pane text: \(words)")
    }

    /// A swipe in from the left edge goes back: it selects no text and sends nothing.
    @MainActor
    func testSwipeBackFromTheLeftEdgeIsNotASelection() {
        let app = launched(extra: ["-uiTestCoverLog"])
        let terminal = openSession(app, "ios-native-list")
        swipeInFromTheLeftEdge(app)
        expectNeedsYou(app)
        XCTAssertTrue(terminal.waitForNonExistence(timeout: 5), app.debugDescription)
        let words = app.descendants(matching: .any)["ui-test-log"].value as? String ?? ""
        XCTAssertFalse(words.contains("selected"), "the swipe selected text: \(words)")
        XCTAssertFalse(words.contains("sent"), "the swipe sent keys: \(words)")
    }

    /// An open that takes a moment says what it opens, and the line goes once the pane draws.
    @MainActor
    func testOpeningSaysItsNameAfterAMoment() {
        let app = launched(extra: ["-demoSlowOpen"])
        openSheet(app, "ios-native-list")
        app.buttons["Open session"].tap()
        let line = app.staticTexts["Opening ios-native-list on desk…"]
        XCTAssertTrue(line.waitForExistence(timeout: 2), app.debugDescription)
        let terminal = app.descendants(matching: .any)["session-terminal"]
        expect(terminal, holds: "ios-native-list · matchblox · desk")
        XCTAssertTrue(line.waitForNonExistence(timeout: 5), "the line stayed over the pane")
    }

    // MARK: Helpers

    /// The demo on Needs you, its terminal's lines readable.
    @MainActor
    private func launched(extra: [String] = []) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-openDemoHost", "-uiTestTerminalText"] + extra
        app.launch()
        XCTAssertTrue(app.buttons["pile-ios-native-list"].waitForExistence(timeout: 30), app.debugDescription)
        return app
    }

    @MainActor
    private func openSheet(_ app: XCUIApplication, _ name: String) {
        let card = app.buttons["card-\(name)"]
        if !card.exists {
            let pile = app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH %@ AND label CONTAINS %@", "pile-", name)).firstMatch
            XCTAssertTrue(pile.exists, "no card or pile holds \(name): \(app.debugDescription)")
            pile.tap()
        }
        XCTAssertTrue(card.waitForExistence(timeout: 5), app.debugDescription)
        card.tap()
        XCTAssertTrue(app.staticTexts["sheet-name"].waitForExistence(timeout: 5), app.debugDescription)
    }

    /// Opens the session from its card's sheet and waits for its pane's first line.
    @MainActor
    private func openSession(_ app: XCUIApplication, _ name: String) -> XCUIElement {
        openSheet(app, name)
        app.buttons["Open session"].tap()
        let terminal = app.descendants(matching: .any)["session-terminal"]
        XCTAssertTrue(terminal.waitForExistence(timeout: 10), app.debugDescription)
        expect(terminal, holds: "\(name) · ")
        return terminal
    }

    @MainActor
    private func expect(_ terminal: XCUIElement, holds text: String) {
        let shown = XCTNSPredicateExpectation(predicate: NSPredicate(format: "value CONTAINS %@", text), object: terminal)
        XCTAssertEqual(XCTWaiter().wait(for: [shown], timeout: 10), .completed,
                       "the terminal does not show \(text): \(terminal.value ?? "nil")")
    }

    @MainActor
    private func expectNeedsYou(_ app: XCUIApplication) {
        let title = app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "Needs you · ")).firstMatch
        XCTAssertTrue(title.waitForExistence(timeout: 10), app.debugDescription)
    }

    @MainActor
    private func swipeInFromTheLeftEdge(_ app: XCUIApplication) {
        let edge = app.coordinate(withNormalizedOffset: CGVector(dx: 0, dy: 0.5))
        edge.press(forDuration: 0.05, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: 0.9, dy: 0.5)))
    }

    /// The home button sometimes leaves the app in front on a busy runner, so it is pressed again
    /// until the app is out of the foreground.
    @MainActor
    private func sendToTheBackground(_ app: XCUIApplication) {
        let deadline = Date().addingTimeInterval(30)
        while app.state == .runningForeground, Date() < deadline {
            XCUIDevice.shared.press(.home)
            _ = app.wait(for: .runningBackgroundSuspended, timeout: 5)
        }
        XCTAssertNotEqual(app.state, .runningForeground, "The app never left the foreground. " + app.debugDescription)
    }
}
