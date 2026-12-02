import XCTest

/// The terminal an agent's pane shows in, on the console and on the session screen.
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
}
