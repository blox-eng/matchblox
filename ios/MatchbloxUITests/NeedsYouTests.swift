import XCTest

/// Pocket's first screen on the demo: the bundled phone state of two computers, desk and
/// build-box. Five sessions need the owner; four work, rest or wait under Other sessions.
final class NeedsYouTests: XCTestCase {
    /// Every session of the demo's vector.
    private let sessions = [
        "ios-native-list", "rate-limits", "pocket-belt", "billing-fix", "desk-frame", "old-spike",
        "docs-site", "invoice-pdf", "landing-copy",
    ]

    override func setUpWithError() throws {
        continueAfterFailure = false
    }

    /// The demo opens on the cards piled by chain: ios-native-list and pocket-belt share a chain,
    /// so they are one pile with a 2 badge, the second card tucked under the first.
    @MainActor
    func testOpensOnPilesByChain() {
        let app = launched()
        let pile = app.buttons["pile-ios-native-list"]
        XCTAssertTrue(pile.exists, app.debugDescription)
        XCTAssertTrue(pile.label.contains("ios-native-list"), pile.label)
        XCTAssertTrue(pile.label.contains("pocket-belt"), pile.label)
        XCTAssertEqual(app.staticTexts["badge-ios-native-list"].label, "2")
        XCTAssertFalse(app.buttons["card-pocket-belt"].exists, "the tucked card stands on its own")
        for group in ["rate-limits", "invoice-pdf", "No chain"] {
            XCTAssertTrue(app.staticTexts["group-\(group)"].exists, "no group \(group): \(app.debugDescription)")
        }
        XCTAssertGreaterThanOrEqual(pile.frame.height, 44)
        keep(app, "1 needs you")
    }

    @MainActor
    func testPileOpensAndFolds() {
        let app = launched()
        app.buttons["pile-ios-native-list"].tap()
        XCTAssertTrue(app.buttons["card-ios-native-list"].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertTrue(app.buttons["card-pocket-belt"].exists, app.debugDescription)
        keep(app, "2 open pile")

        app.buttons["Show less"].tap()
        XCTAssertTrue(app.buttons["pile-ios-native-list"].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertFalse(app.buttons["card-pocket-belt"].exists, "Show less left the cards apart")
    }

    @MainActor
    func testSwitchRegroups() {
        let app = launched()
        app.buttons["Repo"].tap()
        XCTAssertTrue(app.staticTexts["group-billing"].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertFalse(app.staticTexts["group-No chain"].exists)

        app.buttons["Computer"].tap()
        XCTAssertTrue(app.staticTexts["group-build-box"].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertTrue(app.staticTexts["group-desk"].exists)

        app.buttons["Chain"].tap()
        XCTAssertTrue(app.staticTexts["group-No chain"].waitForExistence(timeout: 5), app.debugDescription)
    }

    /// The anti-goal: the screen drops no session. Each one is a card, in a pile, or a line of
    /// Other sessions.
    @MainActor
    func testEverySessionShows() {
        let app = launched()
        XCTAssertTrue(app.staticTexts["Other sessions"].exists, app.debugDescription)
        let piles = app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH %@", "pile-")).allElementsBoundByIndex.map(\.label)
        for name in sessions {
            let shown = app.buttons["card-\(name)"].exists
                || app.buttons["other-\(name)"].exists
                || piles.contains(where: { $0.contains(name) })
            XCTAssertTrue(shown, "\(name) is not on the screen: \(app.debugDescription)")
        }
        for name in ["billing-fix", "desk-frame", "old-spike", "landing-copy"] {
            XCTAssertTrue(app.buttons["other-\(name)"].exists, "\(name) is not under Other sessions")
        }
    }

    /// The first tap on an option marks it and says so; nothing is sent, and the card stays.
    @MainActor
    func testOneTapMarksAndSendsNothing() {
        let app = launched()
        openSheet(app, "ios-native-list")
        let first = app.buttons["option-1"]
        XCTAssertTrue(first.waitForExistence(timeout: 5), app.debugDescription)
        first.tap()
        XCTAssertTrue(app.staticTexts["tap again to send"].waitForExistence(timeout: 5), app.debugDescription)
        keep(app, "3 marked")
        closeSheet(app)
        XCTAssertTrue(app.buttons["card-ios-native-list"].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertFalse(app.buttons["other-ios-native-list"].exists, "one tap answered")
        XCTAssertTrue(app.staticTexts["Needs you · 5"].exists)
    }

    /// The second tap on the same option sends it: the session takes the answer and works.
    @MainActor
    func testSecondTapSends() {
        let app = launched()
        openSheet(app, "ios-native-list")
        let first = app.buttons["option-1"]
        XCTAssertTrue(first.waitForExistence(timeout: 5), app.debugDescription)
        first.tap()
        XCTAssertTrue(app.staticTexts["tap again to send"].waitForExistence(timeout: 5), app.debugDescription)
        first.tap()
        XCTAssertTrue(app.buttons["other-ios-native-list"].waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertTrue(app.buttons["other-ios-native-list"].label.contains("Working"), app.buttons["other-ios-native-list"].label)
        XCTAssertFalse(app.buttons["card-ios-native-list"].exists)
        XCTAssertTrue(app.staticTexts["Needs you · 4"].exists, app.debugDescription)
    }

    @MainActor
    func testApprovalSheetHasNoAnswerButtons() {
        let app = launched()
        openSheet(app, "rate-limits")
        let words = app.staticTexts["Approvals are answered in the session, where the full command shows."]
        XCTAssertTrue(words.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertTrue(app.buttons["Open session"].exists, app.debugDescription)
        XCTAssertFalse(app.buttons["option-1"].exists, "an approval has answer buttons")
        keep(app, "4 approval")
    }

    @MainActor
    func testSwipeDownCloses() {
        let app = launched()
        openSheet(app, "invoice-pdf")
        closeSheet(app)
        XCTAssertTrue(app.buttons["card-invoice-pdf"].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertTrue(app.staticTexts["Needs you · 5"].exists)
    }

    @MainActor
    func testSwipeLeftShowsSnoozeAnswerClear() {
        let app = launched()
        swipe(app.buttons["card-invoice-pdf"], by: -120)
        for action in ["Snooze", "Answer", "Clear"] {
            XCTAssertTrue(app.buttons[action].waitForExistence(timeout: 5), "no \(action): \(app.debugDescription)")
        }
        keep(app, "5 swiped")
        XCTAssertTrue(app.staticTexts["Needs you · 5"].exists)
        app.buttons["Answer"].tap()
        XCTAssertTrue(app.staticTexts["sheet-name"].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(app.staticTexts["sheet-name"].label, "invoice-pdf")
    }

    @MainActor
    func testSnoozeMovesToOther() {
        let app = launched()
        swipe(app.buttons["card-invoice-pdf"], by: -120)
        let snooze = app.buttons["Snooze"]
        XCTAssertTrue(snooze.waitForExistence(timeout: 5), app.debugDescription)
        snooze.tap()
        let line = app.buttons["other-invoice-pdf"]
        XCTAssertTrue(line.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertTrue(line.label.contains("Snoozed until"), line.label)
        XCTAssertFalse(app.buttons["card-invoice-pdf"].exists)
        XCTAssertTrue(app.staticTexts["Needs you · 4"].exists, app.debugDescription)
    }

    /// No swipe means yes or no: a swipe right shows nothing and the card stays where it was.
    @MainActor
    func testSwipeRightDoesNothing() {
        let app = launched()
        let card = app.buttons["card-invoice-pdf"]
        XCTAssertTrue(card.exists, app.debugDescription)
        let before = card.frame
        swipe(card, by: 160)
        Thread.sleep(forTimeInterval: 1)
        XCTAssertEqual(card.frame, before)
        for action in ["Snooze", "Answer", "Clear", "Open"] {
            XCTAssertFalse(app.buttons[action].exists, "a swipe right showed \(action)")
        }
        XCTAssertTrue(app.staticTexts["Needs you · 5"].exists)
    }

    @MainActor
    func testClearAllTakesTwoTaps() {
        let app = launched()
        app.buttons["clear-all"].tap()
        let clearAll = app.buttons["Clear all"]
        XCTAssertTrue(clearAll.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertTrue(app.staticTexts["Needs you · 5"].exists, "the first tap cleared")
        clearAll.tap()
        XCTAssertTrue(app.staticTexts["Nothing needs you"].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertTrue(app.staticTexts["Cleared 5. Nothing was answered."].exists, app.debugDescription)
        XCTAssertTrue(app.staticTexts["Needs you · 0"].exists)
        XCTAssertTrue(app.buttons["other-ios-native-list"].label.contains("Cleared"), app.debugDescription)
        keep(app, "6 cleared")
    }

    /// Snooze, Clear, a group's Clear and Clear all answer nothing: the demo's feeds get no act.
    @MainActor
    func testClearSendsNoKey() {
        let app = launched(extra: ["-demoActLog"])
        let log = app.staticTexts["demo-acts"]
        XCTAssertTrue(log.exists, app.debugDescription)
        XCTAssertEqual(log.label, "0 acts sent")

        swipe(app.buttons["card-invoice-pdf"], by: -120)
        app.buttons["Snooze"].tap()
        XCTAssertTrue(app.buttons["other-invoice-pdf"].waitForExistence(timeout: 5), app.debugDescription)

        swipe(app.buttons["card-rate-limits"], by: -120)
        app.buttons["Clear"].tap()
        XCTAssertTrue(app.buttons["other-rate-limits"].waitForExistence(timeout: 5), app.debugDescription)

        app.buttons["clear-group-No chain"].tap()
        app.buttons["Clear"].tap()
        XCTAssertTrue(app.buttons["other-docs-site"].waitForExistence(timeout: 5), app.debugDescription)

        app.buttons["clear-all"].tap()
        app.buttons["Clear all"].tap()
        XCTAssertTrue(app.staticTexts["Nothing needs you"].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(log.label, "0 acts sent")
    }

    /// The head's stops by chain: the ios-native-list pile, rate-limits, invoice-pdf, docs-site,
    /// then Other sessions. Two pushes down reach invoice-pdf, and a tap raises its sheet.
    @MainActor
    func testHeadStepsAndTapOpensTheSheet() {
        let app = launched()
        let head = app.descendants(matching: .any)["match-head"]
        XCTAssertTrue(head.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertTrue(app.staticTexts["push · tap · hold"].exists)
        let start = head.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
        start.press(forDuration: 0.05, thenDragTo: start.withOffset(CGVector(dx: 0, dy: 60)))
        XCTAssertEqual(head.value as? String, "invoice-pdf", app.debugDescription)
        head.tap()
        XCTAssertTrue(app.staticTexts["sheet-name"].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(app.staticTexts["sheet-name"].label, "invoice-pdf")
    }

    /// A hold on the head opens the highlighted session's pane: the pile's top card, here.
    @MainActor
    func testHeadHoldOpensTheSession() {
        let app = launched()
        let head = app.descendants(matching: .any)["match-head"]
        XCTAssertTrue(head.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(head.value as? String, "ios-native-list")
        head.press(forDuration: 1.0)
        XCTAssertTrue(app.descendants(matching: .any)["session-terminal"].waitForExistence(timeout: 30), app.debugDescription)
    }

    /// `‹` in a session opened from a card's sheet comes back to Needs you, still connected.
    @MainActor
    func testBackFromASessionReturnsToNeedsYou() {
        let app = launched()
        openSheet(app, "rate-limits")
        app.buttons["Open session"].tap()
        XCTAssertTrue(app.descendants(matching: .any)["session-terminal"].waitForExistence(timeout: 30), app.debugDescription)
        let back = app.buttons["back-needs-you"]
        XCTAssertTrue(back.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(back.label, "Back to Needs you")
        XCTAssertGreaterThanOrEqual(back.frame.height, 44)
        XCTAssertGreaterThanOrEqual(back.frame.width, 44)
        keep(app, "8 session back")
        back.tap()
        let title = app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "Needs you · ")).firstMatch
        XCTAssertTrue(title.waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertTrue(app.buttons["pile-ios-native-list"].exists, "the cards did not come back: \(app.debugDescription)")
        let connecting = app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "Connecting to")).firstMatch
        XCTAssertFalse(connecting.exists, "Needs you connected again")
    }

    /// A buzz for billing-fix tapped while rate-limits' sheet is up: the sheet goes first, then
    /// billing-fix's pane opens. `-demoBuzzOverSheet` hands the link's session to the app's link
    /// handling a moment after a sheet comes up.
    @MainActor
    func testABuzzWhileTheSheetIsUpOpensTheSession() {
        let app = launched(extra: ["-uiTestTerminalText", "-demoBuzzOverSheet", "8aaf2a20f33d"])
        openSheet(app, "rate-limits")
        XCTAssertTrue(app.staticTexts["sheet-name"].waitForNonExistence(timeout: 10), "the sheet stayed: \(app.debugDescription)")
        let terminal = app.descendants(matching: .any)["session-terminal"]
        XCTAssertTrue(terminal.waitForExistence(timeout: 10), app.debugDescription)
        let shown = XCTNSPredicateExpectation(predicate: NSPredicate(format: "value CONTAINS %@", "billing-fix · billing · desk"), object: terminal)
        XCTAssertEqual(XCTWaiter().wait(for: [shown], timeout: 10), .completed,
                       "the terminal does not show billing-fix: \(terminal.value ?? "nil")")
        XCTAssertTrue(app.buttons["back-needs-you"].exists, app.debugDescription)
    }

    @MainActor
    func testNewAskDropsInAsABanner() {
        let app = launched(extra: ["-demoNewAsk"], title: nil)
        let banner = app.descendants(matching: .any)["banner"]
        XCTAssertTrue(banner.waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertTrue(banner.label.contains("api-tests"), banner.label)
        keep(app, "7 banner")
        XCTAssertTrue(banner.waitForNonExistence(timeout: 10), "the banner stayed")
        XCTAssertTrue(app.staticTexts["Needs you · 6"].exists, app.debugDescription)
        let pile = app.buttons["pile-rate-limits"]
        XCTAssertTrue(pile.exists, app.debugDescription)
        XCTAssertTrue(pile.label.hasPrefix("api-tests"), pile.label)
    }

    @MainActor
    func testSidebarShowsComputersSpacesChainsUsage() {
        let app = launched()
        app.buttons["Sidebar"].tap()
        for heading in ["Computers", "Spaces", "Chains", "Usage", "Pocket"] {
            XCTAssertTrue(app.staticTexts[heading].waitForExistence(timeout: 5), "no \(heading): \(app.debugDescription)")
        }
        XCTAssertTrue(app.staticTexts["sidebar-computer-desk"].label.contains("live"), app.debugDescription)
        XCTAssertTrue(app.staticTexts["sidebar-computer-build-box"].exists)
        XCTAssertTrue(app.buttons["space-matchblox"].label.contains("4"), app.buttons["space-matchblox"].label)
        XCTAssertTrue(app.buttons["space-billing"].label.contains("3"), app.buttons["space-billing"].label)
        XCTAssertTrue(app.buttons["space-site"].label.contains("2"))
        XCTAssertTrue(app.staticTexts["chain-ios-native-list"].label.contains("3"), app.debugDescription)
        XCTAssertTrue(app.staticTexts["meter-Max-5h"].label.contains("42%"), app.debugDescription)
        keep(app, "8 sidebar")

        app.buttons["space-billing"].tap()
        XCTAssertTrue(app.staticTexts["Needs you · 2"].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertFalse(app.buttons["card-docs-site"].exists)
    }

    /// desk's stream dropped and its tries ran past 20 s: its dot is grey, its cards stay dimmed
    /// and say since when, and a send is refused before it leaves the phone.
    @MainActor
    func testAnUnreachableHostDimsAndRefuses() {
        let app = launched(extra: ["-demoAsleep", "-demoActLog"])
        let desk = app.staticTexts["computer-desk"]
        XCTAssertTrue(desk.label.contains("can't reach yet"), desk.label)
        XCTAssertTrue(app.staticTexts["computer-build-box"].label.contains("live"), app.debugDescription)
        let card = app.buttons["card-rate-limits"]
        XCTAssertTrue(card.label.contains("Can't reach desk yet · seen"), card.label)
        XCTAssertFalse(app.buttons["card-invoice-pdf"].label.contains("reach"), "a live computer's card looks unreachable")
        keep(app, "9 can't reach")

        openSheet(app, "ios-native-list")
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
        XCTAssertTrue(app.staticTexts["Needs you · 5"].exists)
    }

    /// desk never answered and build-box has nothing left: the screen does not say `Nothing needs
    /// you` alone, it says desk cannot be reached yet.
    @MainActor
    func testAnUnreachedComputerIsNotNothingNeedsYou() {
        let app = launched(extra: ["-demoSilent"], title: "Needs you · 2")
        XCTAssertTrue(app.staticTexts["computer-desk"].label.contains("can't reach yet"), app.debugDescription)
        app.buttons["clear-all"].tap()
        let clearAll = app.buttons["Clear all"]
        XCTAssertTrue(clearAll.waitForExistence(timeout: 5), app.debugDescription)
        clearAll.tap()
        XCTAssertTrue(app.staticTexts["Nothing needs you"].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertTrue(app.staticTexts["Can't reach desk yet · trying again"].exists, app.debugDescription)
        keep(app, "10 unreached")
    }

    /// A slow drag from the element's right side, by `dx` points.
    @MainActor
    private func swipe(_ element: XCUIElement, by dx: CGFloat) {
        XCTAssertTrue(element.waitForExistence(timeout: 5), "nothing to swipe")
        let start = element.coordinate(withNormalizedOffset: CGVector(dx: dx < 0 ? 0.8 : 0.2, dy: 0.5))
        start.press(forDuration: 0.05, thenDragTo: start.withOffset(CGVector(dx: dx, dy: 0)))
    }

    /// A card in a folded pile is under the pile: the pile opens first.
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
    /// The demo on Needs you once its cards came: five, or for a test whose count moves at
    /// launch (`title` nil), the pile that is always there.
    private func launched(extra: [String] = [], title: String? = "Needs you · 5") -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-openDemoHost"] + extra
        app.launch()
        let shown = title.map { app.staticTexts[$0] } ?? app.buttons["pile-ios-native-list"]
        XCTAssertTrue(shown.waitForExistence(timeout: 30), app.debugDescription)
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
