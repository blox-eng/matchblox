import XCTest

extension XCUIApplication {
    /// A fresh simulator's keyboard first shows a tip over its own top, and the belt with it; it
    /// can rise seconds after the keyboard. Once the keyboard is up, its Continue closes the tip.
    @MainActor
    func dismissKeyboardTip() {
        guard keyboards.firstMatch.waitForExistence(timeout: 10) else { return }
        let next = buttons["Continue"]
        if next.waitForExistence(timeout: 5) { next.tap() }
    }
}
