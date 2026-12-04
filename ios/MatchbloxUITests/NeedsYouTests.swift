import XCTest

/// Pocket's home on the demo: the bundled list of the desk, which reaches build-box. One list in
/// the desk's groups and order, a chip per machine and `All`, and the chosen machine's limits.
final class NeedsYouTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
    }

    /// Home opens on `All`: both machines' rows, and the paired machine's limits.
    @MainActor
    func testOpensOnAll() {
        let app = launched()
        XCTAssertTrue(app.buttons["chip-all"].isSelected, app.debugDescription)
        XCTAssertFalse(app.buttons["chip-desk"].isSelected)
        XCTAssertFalse(app.buttons["chip-build-box"].isSelected)
        XCTAssertEqual(app.buttons["chip-desk"].value as? String, "reachable")
        XCTAssertEqual(app.buttons["chip-build-box"].value as? String, "reachable")
        XCTAssertTrue(row(app, "desk", "api-fix").exists)
        XCTAssertTrue(row(app, "build-box", "question").exists)
        XCTAssertTrue(app.staticTexts["limits"].label.contains("42%"), app.staticTexts["limits"].label)
        keep(app, "1 home on All")
    }

    /// One list: no sidebar, no grouping switcher, no step ball. The groups come in the desk's
    /// order, each once, and the rows in the desk's order inside a group.
    @MainActor
    func testHomeIsOneList() {
        let app = launched()
        XCTAssertFalse(app.buttons["Sidebar"].exists, "a sidebar button shows")
        for word in ["Chain", "Repo", "Computer"] {
            XCTAssertFalse(app.buttons[word].exists, "a grouping switcher shows \(word)")
        }
        XCTAssertFalse(app.descendants(matching: .any)["match-head"].exists, "the step ball shows")
        XCTAssertTrue(app.buttons["settings"].exists, app.debugDescription)

        let first = row(app, "desk", "api-fix")
        let later = row(app, "build-box", "question")
        XCTAssertLessThan(first.frame.minY, later.frame.minY, "the rows left the desk's order")
        XCTAssertEqual(group(app, "WAITS FOR YOU").label, "WAITS FOR YOU, 7")

        let names = ["WAITS FOR YOU", "WORKING", "QUIET", "HELD"]
        var seen: [String] = []
        for _ in 0..<12 {
            let shown = names.filter { group(app, $0).exists }.sorted { group(app, $0).frame.minY < group(app, $1).frame.minY }
            for name in shown where !seen.contains(name) {
                seen.append(name)
            }
            if seen.count == names.count { break }
            app.swipeUp(velocity: .slow)
        }
        XCTAssertEqual(seen, names, "the groups left the desk's order")
        XCTAssertEqual(group(app, "HELD").label, "HELD, 1")
        keep(app, "2 the end of the list")
    }

    /// A machine chip shows that machine's rows and limits; `All` shows both again.
    @MainActor
    func testChipsSwitchMachines() {
        let app = launched()
        app.buttons["chip-build-box"].tap()
        XCTAssertTrue(row(app, "build-box", "question").exists, app.debugDescription)
        XCTAssertTrue(app.buttons["chip-build-box"].isSelected)
        XCTAssertFalse(app.descendants(matching: .any)["row-desk-api-fix"].exists, "desk's rows stay under build-box")
        expect(app.staticTexts["limits"], says: "63%")
        keep(app, "3 build-box")

        app.buttons["chip-all"].tap()
        XCTAssertTrue(app.descendants(matching: .any)["row-desk-api-fix"].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertTrue(app.descendants(matching: .any)["row-build-box-question"].exists, app.debugDescription)
        expect(app.staticTexts["limits"], says: "42%")
    }

    /// A row that asks opens its answer; a row in WAITS FOR YOU whose turn ended, and a working
    /// row, open the session.
    @MainActor
    func testTapOpensSheetOnlyWhenItAsks() {
        let app = launched(extra: ["-uiTestTerminalText"])
        row(app, "build-box", "question").tap()
        XCTAssertTrue(app.staticTexts["sheet-name"].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(app.staticTexts["sheet-name"].label, "question")
        keep(app, "4 the answer sheet")
        closeSheet(app)

        let migrate = row(app, "desk", "migrate")
        XCTAssertGreaterThan(migrate.frame.minY, group(app, "WAITS FOR YOU").frame.minY, "migrate is not in WAITS FOR YOU")
        let working = group(app, "WORKING")
        for _ in 0..<5 where !working.exists {
            app.swipeUp(velocity: .slow)
        }
        XCTAssertLessThan(migrate.frame.minY, working.frame.minY, "migrate is not in WAITS FOR YOU")

        let terminal = app.descendants(matching: .any)["session-terminal"]
        migrate.tap()
        XCTAssertTrue(terminal.waitForExistence(timeout: 10), app.debugDescription)
        expect(terminal, holds: "migrate · ")
        XCTAssertFalse(app.staticTexts["sheet-name"].exists, "a turn that ended opened a sheet")
        app.buttons["back-needs-you"].tap()
        XCTAssertTrue(terminal.waitForNonExistence(timeout: 10), app.debugDescription)

        row(app, "desk", "pocket").tap()
        XCTAssertTrue(terminal.waitForExistence(timeout: 10), app.debugDescription)
        expect(terminal, holds: "pocket · ")
        XCTAssertFalse(app.staticTexts["sheet-name"].exists, "a working row opened a sheet")
    }

    /// A long press opens the session, also on a row that asks.
    @MainActor
    func testLongPressOpensTheSession() {
        let app = launched(extra: ["-uiTestTerminalText"])
        row(app, "desk", "api-fix").press(forDuration: 1.0)
        let terminal = app.descendants(matching: .any)["session-terminal"]
        XCTAssertTrue(terminal.waitForExistence(timeout: 10), app.debugDescription)
        expect(terminal, holds: "api-fix · billing · desk")
        XCTAssertFalse(app.staticTexts["sheet-name"].exists, "a long press opened the sheet")
    }

    /// A chain head with no pane opens nothing, and says so.
    @MainActor
    func testHeadlessHeadSaysSo() {
        let app = launched()
        row(app, "build-box", "stoker").tap()
        XCTAssertTrue(app.staticTexts["This chain runs without a pane"].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertFalse(app.descendants(matching: .any)["session-terminal"].exists, "a headless head opened a session")
        XCTAssertFalse(app.staticTexts["sheet-name"].exists)
    }

    /// desk cannot reach build-box: its chip is grey, its rows go, and one line says so. Its
    /// chip shows the line and desk's reason.
    @MainActor
    func testUnreachableMachineSaysSo() {
        let app = launched(extra: ["-demoBuildBoxDown"])
        let chip = app.buttons["chip-build-box"]
        XCTAssertEqual(chip.value as? String, "not reachable", app.debugDescription)
        let line = app.staticTexts["build-box: not reachable — desk tries again"]
        XCTAssertTrue(line.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertFalse(app.descendants(matching: .any)["row-build-box-question"].exists, "build-box's rows stay")
        XCTAssertTrue(app.descendants(matching: .any)["row-desk-api-fix"].exists)
        let why = app.staticTexts["host key changed: check it on desk"]
        XCTAssertFalse(why.exists, "All shows build-box's reason")
        keep(app, "5 build-box down")

        chip.tap()
        XCTAssertTrue(why.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertTrue(line.exists, app.debugDescription)
        XCTAssertFalse(app.descendants(matching: .any)["row-desk-api-fix"].exists)
        XCTAssertFalse(app.descendants(matching: .any)["empty"].exists, "an unreachable machine says it has no sessions")
    }

    /// An older desk sends no list: home says to update it, above the sessions it still sends.
    @MainActor
    func testOldDeskSaysUpdate() {
        let app = launched(extra: ["-demoOldDesk"])
        let line = app.staticTexts["Update matchblox on desk to see every machine"]
        XCTAssertTrue(line.waitForExistence(timeout: 5), app.debugDescription)
        let api = row(app, "desk", "api-fix")
        XCTAssertLessThan(line.frame.minY, api.frame.minY, "the line is not above the sessions")
        XCTAssertFalse(app.buttons["chip-build-box"].exists)
        XCTAssertFalse(app.descendants(matching: .any)["row-build-box-question"].exists)
        keep(app, "6 old desk")
    }

    /// One tap on an option marks it and sends nothing.
    @MainActor
    func testOneTapMarksAndSendsNothing() {
        let app = launched(extra: ["-demoActLog"])
        openSheet(app, "build-box", "question")
        let first = app.buttons["option-1"]
        XCTAssertTrue(first.waitForExistence(timeout: 5), app.debugDescription)
        first.tap()
        XCTAssertTrue(app.staticTexts["tap again to send"].waitForExistence(timeout: 5), app.debugDescription)
        closeSheet(app)
        XCTAssertEqual(app.staticTexts["demo-acts"].label, "0 acts sent")
        XCTAssertTrue(row(app, "build-box", "question").label.contains("Allow the edit?"), app.debugDescription)
    }

    /// The second tap sends the pick to build-box through desk: the session works, and desk
    /// moves it to WORKING.
    @MainActor
    func testSecondTapSends() {
        let app = launched(extra: ["-demoActLog"])
        openSheet(app, "build-box", "question")
        let first = app.buttons["option-1"]
        XCTAssertTrue(first.waitForExistence(timeout: 5), app.debugDescription)
        first.tap()
        XCTAssertTrue(app.staticTexts["tap again to send"].waitForExistence(timeout: 5), app.debugDescription)
        first.tap()
        XCTAssertTrue(app.staticTexts["sheet-name"].waitForNonExistence(timeout: 10), "the sheet stayed: \(app.debugDescription)")
        let acts = app.staticTexts["demo-acts"]
        XCTAssertEqual(acts.label, "1 acts sent")
        XCTAssertEqual(acts.value as? String, "pick:%3 build-box", "the pick does not name build-box")
        let question = row(app, "build-box", "question")
        expect(question, says: "Took the answer: Yes.")
        XCTAssertGreaterThan(question.frame.minY, group(app, "WORKING").frame.minY, "the answered row is not in WORKING")
    }

    /// An approval has no answer buttons: it is answered in the session.
    @MainActor
    func testApprovalSheetHasNoAnswerButtons() {
        let app = launched()
        openSheet(app, "desk", "api-fix")
        let words = app.staticTexts["Approvals are answered in the session, where the full command shows."]
        XCTAssertTrue(words.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertTrue(app.buttons["Open session"].exists, app.debugDescription)
        XCTAssertFalse(app.buttons["option-1"].exists, "an approval has answer buttons")
    }

    @MainActor
    func testSwipeDownCloses() {
        let app = launched()
        openSheet(app, "build-box", "question")
        closeSheet(app)
        XCTAssertTrue(row(app, "build-box", "question").exists, app.debugDescription)
    }

    /// `‹` in a session comes back home, still connected.
    @MainActor
    func testBackFromASessionReturnsHome() {
        let app = launched()
        row(app, "desk", "pocket").tap()
        XCTAssertTrue(app.descendants(matching: .any)["session-terminal"].waitForExistence(timeout: 30), app.debugDescription)
        let back = app.buttons["back-needs-you"]
        XCTAssertTrue(back.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertGreaterThanOrEqual(back.frame.height, 44)
        XCTAssertGreaterThanOrEqual(back.frame.width, 44)
        keep(app, "7 session back")
        back.tap()
        XCTAssertTrue(app.buttons["chip-all"].waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertTrue(row(app, "desk", "pocket").exists, "the rows did not come back: \(app.debugDescription)")
        let connecting = app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "Connecting to")).firstMatch
        XCTAssertFalse(connecting.exists, "home connected again")
    }

    /// A buzz for docs tapped while question's sheet is up: the sheet goes first, then docs'
    /// pane opens. `-demoBuzzOverSheet` hands the link's session to the app's link handling a
    /// moment after a sheet comes up.
    @MainActor
    func testABuzzWhileTheSheetIsUpOpensTheSession() {
        let app = launched(extra: ["-uiTestTerminalText", "-demoBuzzOverSheet", "a2fc3e2f1409"])
        openSheet(app, "build-box", "question")
        XCTAssertTrue(app.staticTexts["sheet-name"].waitForNonExistence(timeout: 10), "the sheet stayed: \(app.debugDescription)")
        let terminal = app.descendants(matching: .any)["session-terminal"]
        XCTAssertTrue(terminal.waitForExistence(timeout: 10), app.debugDescription)
        expect(terminal, holds: "docs · site · desk")
        XCTAssertTrue(app.buttons["back-needs-you"].exists, app.debugDescription)
    }

    @MainActor
    func testNewAskDropsInAsABanner() {
        let app = launched(extra: ["-demoNewAsk"])
        let banner = app.descendants(matching: .any)["banner"]
        XCTAssertTrue(banner.waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertTrue(banner.label.contains("api-tests"), banner.label)
        keep(app, "8 banner")
        XCTAssertTrue(banner.waitForNonExistence(timeout: 10), "the banner stayed")
        XCTAssertTrue(row(app, "desk", "api-tests").exists, app.debugDescription)
        XCTAssertEqual(group(app, "WAITS FOR YOU").label, "WAITS FOR YOU, 8")
    }

    /// desk's stream dropped and its tries ran past 20 s: home says since when, its rows dim,
    /// and a send is refused before it leaves the phone.
    @MainActor
    func testAnUnreachableDeskRefusesTheAnswer() {
        let app = launched(extra: ["-demoAsleep", "-demoActLog"])
        let away = app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "Can't reach desk yet · seen")).firstMatch
        XCTAssertTrue(away.waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertEqual(app.buttons["chip-desk"].value as? String, "not reachable")
        keep(app, "9 can't reach")

        openSheet(app, "build-box", "question")
        let first = app.buttons["option-1"]
        XCTAssertTrue(first.waitForExistence(timeout: 5), app.debugDescription)
        first.tap()
        XCTAssertTrue(app.staticTexts["tap again to send"].waitForExistence(timeout: 5), app.debugDescription)
        first.tap()
        let message = app.staticTexts["sheet-message"]
        XCTAssertTrue(message.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(message.label, "Can't reach desk yet; the answer was not sent")
        closeSheet(app)
        XCTAssertEqual(app.staticTexts["demo-acts"].label, "0 acts sent")
    }

    /// desk never answered: home does not stand empty and quiet, it says desk cannot be reached.
    @MainActor
    func testAnUnreachedDeskIsNotAnEmptyList() {
        let app = launched(extra: ["-demoSilent"], rows: false)
        XCTAssertTrue(app.staticTexts["Can't reach desk yet · trying again"].waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertFalse(app.descendants(matching: .any)["empty"].exists, "home says there are no sessions")
        keep(app, "10 unreached")
    }

    // MARK: Helpers

    /// A row by its machine and name, scrolled into view.
    @MainActor
    private func row(_ app: XCUIApplication, _ host: String, _ name: String) -> XCUIElement {
        let row = app.descendants(matching: .any)["row-\(host)-\(name)"]
        for _ in 0..<10 {
            if row.waitForExistence(timeout: 2), row.isHittable { return row }
            app.swipeUp(velocity: .slow)
        }
        XCTFail("no row \(name) on \(host): \(app.debugDescription)")
        return row
    }

    @MainActor
    private func group(_ app: XCUIApplication, _ name: String) -> XCUIElement {
        app.descendants(matching: .any)["group-\(name)"]
    }

    @MainActor
    private func openSheet(_ app: XCUIApplication, _ host: String, _ name: String) {
        row(app, host, name).tap()
        XCTAssertTrue(app.staticTexts["sheet-name"].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(app.staticTexts["sheet-name"].label, name)
    }

    /// A swipe down from the sheet's top.
    @MainActor
    private func closeSheet(_ app: XCUIApplication) {
        let name = app.staticTexts["sheet-name"]
        let start = name.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
        start.press(forDuration: 0.05, thenDragTo: start.withOffset(CGVector(dx: 0, dy: 700)))
        XCTAssertTrue(name.waitForNonExistence(timeout: 5), "the sheet did not close: \(app.debugDescription)")
    }

    @MainActor
    private func expect(_ element: XCUIElement, says text: String) {
        let shown = XCTNSPredicateExpectation(predicate: NSPredicate(format: "label CONTAINS %@", text), object: element)
        XCTAssertEqual(XCTWaiter().wait(for: [shown], timeout: 10), .completed, "\(element.identifier) does not say \(text): \(element.label)")
    }

    @MainActor
    private func expect(_ terminal: XCUIElement, holds text: String) {
        let shown = XCTNSPredicateExpectation(predicate: NSPredicate(format: "value CONTAINS %@", text), object: terminal)
        XCTAssertEqual(XCTWaiter().wait(for: [shown], timeout: 10), .completed,
                       "the terminal does not show \(text): \(terminal.value ?? "nil")")
    }

    /// The demo on home once its list came; with `rows` false, once its chips show.
    @MainActor
    private func launched(extra: [String] = [], rows: Bool = true) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-openDemoHost"] + extra
        app.launch()
        XCTAssertTrue(app.buttons["chip-all"].waitForExistence(timeout: 30), app.debugDescription)
        if rows {
            XCTAssertTrue(app.descendants(matching: .any)["row-desk-api-fix"].waitForExistence(timeout: 30), app.debugDescription)
        }
        return app
    }

    @MainActor
    private func keep(_ app: XCUIApplication, _ name: String) {
        let shot = XCTAttachment(screenshot: app.screenshot())
        shot.name = name
        shot.lifetime = .keepAlways
        add(shot)
    }
}
