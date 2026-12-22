import XCTest

extension XCUIApplication {
    /// A Claude or Codex session opens in its chat (the owner, 2026-12-17): the top bar's toggle
    /// shows its terminal. On the demo that is api-fix.
    @MainActor
    func toTheTerminal() {
        let mode = buttons["chat-mode"]
        XCTAssertTrue(mode.waitForExistence(timeout: 30), "the session offers no chat: " + debugDescription)
        let chat = XCTNSPredicateExpectation(predicate: NSPredicate(format: "value == %@", "Chat"), object: mode)
        XCTAssertEqual(XCTWaiter().wait(for: [chat], timeout: 10), .completed, "the session did not open in its chat: \(mode.value ?? "nil")")
        mode.tap()
    }
}
