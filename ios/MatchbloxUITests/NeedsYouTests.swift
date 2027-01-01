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
        XCTAssertEqual(group(app, "NEEDS YOU").label, "NEEDS YOU, 7")

        let names = ["NEEDS YOU", "WORKING", "QUIET", "HELD"]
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

    /// A review that waits is a row of NEEDS YOU in the desk's order, never a REVIEW group of its
    /// own (owner, 2026-12-05): pocket works, so its review leads NEEDS YOU; docs's sits right
    /// after docs, and the header counts docs once.
    @MainActor
    func testAReviewIsARowOfNeedsYou() {
        let app = launched(extra: ["-demoReview"])
        let needs = group(app, "NEEDS YOU")
        XCTAssertTrue(needs.waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertFalse(group(app, "REVIEW").exists, "a REVIEW group shows")
        XCTAssertEqual(needs.label, "NEEDS YOU, 8")
        let pocket = app.descendants(matching: .any)["review-pocket"]
        XCTAssertTrue(pocket.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertGreaterThan(pocket.frame.minY, needs.frame.minY, "pocket's review is not in NEEDS YOU")
        XCTAssertLessThan(pocket.frame.minY, row(app, "desk", "api-fix").frame.minY, "pocket's review does not lead NEEDS YOU")
        keep(app, "a review in NEEDS YOU")

        let docs = row(app, "desk", "docs")
        let review = app.descendants(matching: .any)["review-docs"]
        XCTAssertTrue(review.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(review.frame.minY, docs.frame.maxY, accuracy: 12, "docs's review is not right after docs")
        XCTAssertFalse(group(app, "REVIEW").exists, "a REVIEW group shows")
    }

    /// A branch ready for review is a quiet row right after its own session's row (#618): it adds
    /// no count to NEEDS YOU and makes no REVIEW group. A tap opens the review.
    @MainActor
    func testAReadyBranchIsAQuietRowUnderItsSession() {
        let plain = launched()
        let plainNeeds = group(plain, "NEEDS YOU")
        XCTAssertTrue(plainNeeds.waitForExistence(timeout: 10), plain.debugDescription)
        let plainCount = plainNeeds.label
        plain.terminate()

        let app = launched(extra: ["-demoReady"])
        let needs = group(app, "NEEDS YOU")
        XCTAssertTrue(needs.waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertFalse(group(app, "REVIEW").exists, "a REVIEW group shows")
        let docs = row(app, "desk", "docs")
        let ready = app.descendants(matching: .any)["ready-docs-docs-quick-start"]
        XCTAssertTrue(ready.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(ready.frame.minY, docs.frame.maxY, accuracy: 12, "docs's ready branch is not right after docs")
        XCTAssertTrue(ready.label.hasPrefix("docs, Ready for review · "), ready.label)
        let rewrite = app.descendants(matching: .any)["ready-api-fix-api-fix-retry"]
        XCTAssertTrue(rewrite.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertTrue(rewrite.label.contains("Rewrites history · drops 2 commits"), rewrite.label)
        XCTAssertEqual(needs.label, plainCount, "a ready branch adds to NEEDS YOU's count")
        keep(app, "a ready branch under its session")

        ready.tap()
        let opened = app.descendants(matching: .any).matching(
            NSPredicate(format: "identifier IN %@", ["review-note", "review-range"])).firstMatch
        XCTAssertTrue(opened.waitForExistence(timeout: 10), "a tap does not open the review: \(app.debugDescription)")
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

    /// A row that asks opens its answer; a row in NEEDS YOU whose turn ended, and a working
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
        XCTAssertGreaterThan(migrate.frame.minY, group(app, "NEEDS YOU").frame.minY, "migrate is not in NEEDS YOU")
        let working = group(app, "WORKING")
        for _ in 0..<5 where !working.exists {
            app.swipeUp(velocity: .slow)
        }
        XCTAssertLessThan(migrate.frame.minY, working.frame.minY, "migrate is not in NEEDS YOU")

        let terminal = app.descendants(matching: .any)["session-terminal"]
        migrate.tap()
        XCTAssertTrue(terminal.waitForExistence(timeout: 10), app.debugDescription)
        expect(terminal, holds: "migrate · ")
        XCTAssertFalse(app.staticTexts["sheet-name"].exists, "a turn that ended opened a sheet")
        app.buttons["back-needs-you"].tap()
        XCTAssertFalse(terminal.isHittable, "the list did not come over the session")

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
        app.toTheTerminal()
        let terminal = app.descendants(matching: .any)["session-terminal"]
        XCTAssertTrue(terminal.waitForExistence(timeout: 10), app.debugDescription)
        expect(terminal, holds: "api-fix · billing · desk")
        XCTAssertFalse(app.staticTexts["sheet-name"].exists, "a long press opened the sheet")
    }

    @MainActor
    func testStokerIsOffByDefaultAndRemembersTheSetting() {
        let app = launched(extra: ["-resetStokerPreference"])
        let match = app.descendants(matching: .any)["stoker-match"]
        XCTAssertFalse(match.exists)

        let setting = app.descendants(matching: .any)["show-stoker"]
        app.buttons["settings"].tap()
        XCTAssertTrue(setting.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(setting.value as? String, "off")
        setting.tap()
        app.buttons["settings-back"].tap()
        XCTAssertTrue(match.waitForExistence(timeout: 5))
        XCTAssertTrue(match.isHittable)

        app.terminate()
        app.launchArguments = ["-openDemoHost"]
        app.launch()
        XCTAssertTrue(match.waitForExistence(timeout: 10), app.debugDescription)
        app.buttons["settings"].tap()
        XCTAssertTrue(setting.waitForExistence(timeout: 5))
        XCTAssertEqual(setting.value as? String, "on")
        setting.tap()
        app.buttons["settings-back"].tap()
        XCTAssertTrue(app.buttons["chip-all"].waitForExistence(timeout: 5))
        XCTAssertFalse(match.exists)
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

    /// build-box is paired directly too, and desk reaches it with the same host key: its rows
    /// and its chip show once, through desk. ⚙ says so and removes the direct pairing, after it
    /// asks.
    @MainActor
    func testDirectPairingShowsOnce() {
        let app = launched(extra: ["-demoDirectBuildBox"])
        let question = app.descendants(matching: .any).matching(identifier: "row-build-box-question")
        XCTAssertTrue(question.firstMatch.waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertEqual(question.count, 1, "build-box's row shows twice")
        XCTAssertEqual(app.buttons.matching(identifier: "chip-build-box").count, 1, app.debugDescription)
        XCTAssertFalse(app.staticTexts["build-box: not reachable — desk tries again"].exists)
        XCTAssertTrue(app.staticTexts["limits"].label.contains("42%"), "All shows desk's limits: \(app.staticTexts["limits"].label)")
        keep(app, "7 one pairing")

        app.buttons["settings"].tap()
        let notice = app.staticTexts["build-box now comes through desk"]
        XCTAssertTrue(notice.waitForExistence(timeout: 5), app.debugDescription)
        let remove = app.buttons["Remove the direct pairing"]
        XCTAssertTrue(remove.exists, app.debugDescription)
        remove.tap()
        let keepIt = app.buttons["direct-remove-keep"]
        XCTAssertTrue(keepIt.waitForExistence(timeout: 5), "the remove did not ask")
        keepIt.tap()
        XCTAssertTrue(notice.exists, "keep removed the pairing")
        keep(app, "8 the notice")

        remove.tap()
        app.buttons["direct-remove-confirm"].tap()
        XCTAssertTrue(app.staticTexts["The direct pairing of build-box is removed."].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertFalse(notice.exists, "the notice stays after the remove")

        app.buttons["settings-back"].tap()
        XCTAssertTrue(question.firstMatch.waitForExistence(timeout: 10), "build-box's rows went with the direct pairing")
        XCTAssertEqual(question.count, 1)
    }

    /// Before the first list, home shows the island's dots and what it waits for; then the list.
    @MainActor
    func testHomeLoadsAsTheIslandsDots() {
        let app = launched(extra: ["-demoListLate"], rows: false)
        let loading = app.staticTexts["loading"]
        XCTAssertTrue(loading.waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertEqual(loading.label, "Loading sessions…")
        keep(app, "0 loading dots")
        XCTAssertTrue(row(app, "desk", "api-fix").waitForExistence(timeout: 20), app.debugDescription)
        let gone = NSPredicate(format: "exists == false")
        expectation(for: gone, evaluatedWith: loading)
        waitForExpectations(timeout: 5)
    }

    /// ⚙ opens settings, and its back, top left where iOS puts it, returns home.
    @MainActor
    func testSettingsHasAWayBack() {
        let app = launched()
        let settings = app.buttons["settings"]
        XCTAssertTrue(settings.waitForExistence(timeout: 10), app.debugDescription)
        settings.tap()
        let back = app.buttons["settings-back"]
        XCTAssertTrue(back.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(back.label, "Back to Needs you")
        XCTAssertGreaterThanOrEqual(back.frame.height, 44)
        XCTAssertLessThan(back.frame.minX, app.frame.width / 2, "the back is not on the left")
        back.tap()
        XCTAssertTrue(settings.waitForExistence(timeout: 5), "settings did not go back home: " + app.debugDescription)
        XCTAssertTrue(row(app, "desk", "api-fix").exists, app.debugDescription)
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

    /// The desk answers a pick seconds later, once its keys are typed: until then the sheet
    /// shows the option on its way, then closes.
    @MainActor
    func testASentPickShowsAsSending() {
        let app = launched(extra: ["-demoActLog", "-demoSlowPick"])
        openSheet(app, "build-box", "question")
        let first = app.buttons["option-1"]
        XCTAssertTrue(first.waitForExistence(timeout: 5), app.debugDescription)
        first.tap()
        XCTAssertTrue(app.staticTexts["tap again to send"].waitForExistence(timeout: 5), app.debugDescription)
        first.tap()
        XCTAssertTrue(app.staticTexts["sending…"].waitForExistence(timeout: 2), "no word that the answer is on its way: \(app.debugDescription)")
        XCTAssertEqual(first.value as? String, "sending")
        XCTAssertTrue(app.staticTexts["sheet-name"].waitForNonExistence(timeout: 10), "the sheet stayed: \(app.debugDescription)")
        XCTAssertEqual(app.staticTexts["demo-acts"].label, "1 acts sent")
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
        XCTAssertEqual(group(app, "NEEDS YOU").label, "NEEDS YOU, 8")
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

    // MARK: Swipes

    /// Hostile: a full left swipe never kills. Kill asks first, naming the session and its
    /// machine; Cancel sends nothing; Kill sends the desk's kill, with its confirm and `anyway`.
    @MainActor
    func testKillAlwaysAsks() {
        let app = launched(extra: ["-demoActLog"])
        let acts = app.staticTexts["demo-acts"]
        swipe(row(app, "build-box", "api-fix"), left: true, full: true)
        expect(acts, says: "1 acts sent")
        XCTAssertEqual(last(app), "snooze:%4 host=build-box text=15m confirm= id=36a41287087d", "a full left swipe sent more than a snooze")
        XCTAssertFalse(app.staticTexts["Kill api-fix on build-box?"].exists, "a full swipe asked to kill")
        XCTAssertTrue(app.staticTexts["undo-line"].waitForNonExistence(timeout: 8), app.debugDescription)

        swipe(row(app, "build-box", "api-fix"), left: true, full: false)
        tapSwipe(app, "Kill")
        let title = app.staticTexts["Kill api-fix on build-box?"]
        XCTAssertTrue(title.waitForExistence(timeout: 5), app.debugDescription)
        keep(app, "11 kill asks")
        dialogButton(app, "Cancel").tap()
        XCTAssertTrue(title.waitForNonExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(acts.label, "1 acts sent", "Cancel sent an act")
        XCTAssertTrue(row(app, "build-box", "api-fix").exists, app.debugDescription)

        swipe(row(app, "build-box", "api-fix"), left: true, full: false)
        tapSwipe(app, "Kill")
        XCTAssertTrue(title.waitForExistence(timeout: 5), app.debugDescription)
        dialogButton(app, "Kill").tap()
        expect(acts, says: "2 acts sent")
        XCTAssertEqual(last(app), "kill:%4 host=build-box text=anyway confirm=y id=36a41287087d")
        XCTAssertTrue(app.descendants(matching: .any)["row-build-box-api-fix"].waitForNonExistence(timeout: 5), "the killed row stays")
    }

    /// Another agent starts in the pane while the kill dialog is up: Kill names the agent the
    /// dialog asked about, which the desk refuses as ended, and the new agent's row stays.
    @MainActor
    func testKillActsOnTheAgentItNamed() {
        let app = launched(extra: ["-demoActLog", "-demoSwapAgent"])
        swipe(row(app, "build-box", "api-fix"), left: true, full: false)
        tapSwipe(app, "Kill")
        XCTAssertTrue(app.staticTexts["Kill api-fix on build-box?"].waitForExistence(timeout: 5), app.debugDescription)
        // The demo starts another agent in the pane 1 s after the dialog opens.
        Thread.sleep(forTimeInterval: 3)
        dialogButton(app, "Kill").tap()
        expect(app.staticTexts["demo-acts"], says: "1 acts sent")
        XCTAssertEqual(last(app), "kill:%4 host=build-box text=anyway confirm=y id=36a41287087d", "the kill named another agent")
        let ended = app.staticTexts.containing(NSPredicate(format: "label CONTAINS %@", "That session ended")).firstMatch
        XCTAssertTrue(ended.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertTrue(row(app, "build-box", "api-fix").exists, "the new agent's row went")
    }

    /// A full right swipe holds the row on its machine: it moves to HELD, and `Held · Undo`
    /// lets it go again, back to its group.
    @MainActor
    func testFullSwipeRightHolds() {
        let app = launched(extra: ["-demoActLog"])
        swipe(row(app, "build-box", "question"), left: false, full: true)
        expect(app.staticTexts["demo-acts"], says: "1 acts sent")
        XCTAssertEqual(last(app), "park:%3 host=build-box text=on confirm= id=16f9d9591599")
        XCTAssertTrue(app.staticTexts["undo-line"].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(app.staticTexts["undo-line"].label, "Held")
        keep(app, "12 held, undo")
        app.buttons["undo"].tap()
        expect(app.staticTexts["demo-acts"], says: "2 acts sent")
        XCTAssertEqual(last(app), "park:%3 host=build-box text=off confirm= id=16f9d9591599", "Undo does not let go")

        // The line shows for 5 s from the hold. XCUITest's own lag only lengthens what it
        // measures, so the line must last 4.5 s from the swipe and be gone by 9 s.
        let swiped = Date()
        swipe(row(app, "build-box", "question"), left: false, full: true)
        expect(app.staticTexts["demo-acts"], says: "3 acts sent")
        let undo = app.staticTexts["undo-line"]
        XCTAssertTrue(undo.waitForExistence(timeout: 2), app.debugDescription)
        XCTAssertTrue(undo.waitForNonExistence(timeout: 9), "Held · Undo stays past 5 s")
        XCTAssertGreaterThan(Date().timeIntervalSince(swiped), 4.5, "Held · Undo went before 5 s")
        let held = row(app, "build-box", "question")
        XCTAssertGreaterThan(held.frame.minY, group(app, "HELD").frame.minY, "the held row is not in HELD")
        XCTAssertEqual(group(app, "HELD").label, "HELD, 2")
    }

    /// A full left swipe snoozes the row for 15 min.
    @MainActor
    func testFullSwipeLeftSnoozes15m() {
        let app = launched(extra: ["-demoActLog"])
        swipe(row(app, "desk", "migrate"), left: true, full: true)
        expect(app.staticTexts["demo-acts"], says: "1 acts sent")
        XCTAssertEqual(last(app), "snooze:%3 host= text=15m confirm= id=cb3d218f65b7")
        XCTAssertTrue(app.staticTexts["undo-line"].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(app.staticTexts["undo-line"].label, "Snoozed 15 min")
        expect(row(app, "desk", "migrate"), says: "Held until")
    }

    /// The swipes work while the desk sends states, as a real desk does while an agent works
    /// (0.9.14 lost them on a phone: the demo's desk sent no state while the swipe tests ran).
    @MainActor
    func testSwipesWorkWhileTheDeskSendsStates() {
        let app = launched(extra: ["-demoActLog", "-demoTicks"])
        swipe(row(app, "desk", "migrate"), left: true, full: true)
        expect(app.staticTexts["demo-acts"], says: "1 acts sent")
        XCTAssertEqual(last(app), "snooze:%3 host= text=15m confirm= id=cb3d218f65b7")
        swipe(row(app, "build-box", "question"), left: true, full: false)
        tapSwipe(app, "Snooze")
        XCTAssertTrue(app.staticTexts["Snooze question"].waitForExistence(timeout: 5), app.debugDescription)
        for end in ["15 min", "1 h", "Until it asks again"] {
            XCTAssertTrue(dialogButton(app, end).exists, "Snooze does not offer \(end): \(app.debugDescription)")
        }
    }

    /// Snooze offers 15 min, 1 h and until it asks again; each sends its end.
    @MainActor
    func testSnoozeOffersThreeTimes() {
        let app = launched(extra: ["-demoActLog"])
        swipe(row(app, "build-box", "question"), left: true, full: false)
        tapSwipe(app, "Snooze")
        XCTAssertTrue(app.staticTexts["Snooze question"].waitForExistence(timeout: 5), app.debugDescription)
        for end in ["15 min", "1 h", "Until it asks again"] {
            XCTAssertTrue(dialogButton(app, end).exists, "Snooze does not offer \(end): \(app.debugDescription)")
        }
        keep(app, "13 snooze ends")
        dialogButton(app, "1 h").tap()
        expect(app.staticTexts["demo-acts"], says: "1 acts sent")
        XCTAssertEqual(last(app), "snooze:%3 host=build-box text=1h confirm= id=16f9d9591599")

        swipe(row(app, "build-box", "question"), left: true, full: false)
        tapSwipe(app, "Snooze")
        XCTAssertTrue(app.staticTexts["Snooze question"].waitForExistence(timeout: 5), app.debugDescription)
        dialogButton(app, "Until it asks again").tap()
        expect(app.staticTexts["demo-acts"], says: "2 acts sent")
        XCTAssertEqual(last(app), "snooze:%3 host=build-box text=asks confirm= id=16f9d9591599")
    }

    /// A chain draws as one block under its head line, and QUIET folds into one line that opens
    /// on a tap.
    @MainActor
    func testAChainDrawsAsABlockAndQuietFolds() {
        let app = launched()
        // c1's head row is the stoker's agent: the block's head line is that row.
        let head = app.descendants(matching: .any)["row-desk-stoker-s1"]
        XCTAssertTrue(head.waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertTrue(head.label.contains("≋ chain-a") && head.label.contains("step"), head.label)
        let fold = app.buttons["fold-quiet"]
        for _ in 0..<10 where !(fold.exists && fold.isHittable) {
            app.swipeUp(velocity: .slow)
        }
        XCTAssertTrue(fold.isHittable, app.debugDescription)
        XCTAssertEqual(fold.value as? String, "closed")
        XCTAssertFalse(app.descendants(matching: .any)["row-desk-cold"].exists, "a closed fold shows its rows")
        fold.tap()
        XCTAssertTrue(row(app, "desk", "cold").exists)
        keep(app, "chain block and quiet fold")
    }

    /// The search finds a row in a closed fold. With no match on the chosen machine it offers
    /// every machine, and Cancel brings the whole list back.
    @MainActor
    func testSearchFindsAcrossFoldsAndMachines() {
        let app = launched()
        XCTAssertFalse(element(app, "row-desk-cold").exists, "cold is not in a closed fold")
        app.buttons["search"].tap()
        let field = app.textFields["search-field"]
        XCTAssertTrue(field.waitForExistence(timeout: 5), app.debugDescription)
        field.typeText("cold")
        XCTAssertTrue(element(app, "row-desk-cold").waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertFalse(element(app, "row-desk-api-fix").exists, "a row that does not match shows")
        keep(app, "search finds a folded row")

        app.buttons["chip-build-box"].tap()
        let none = app.staticTexts["no-match"]
        XCTAssertTrue(none.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(none.label, "No session matches “cold” on build-box")
        keep(app, "search with no match")
        app.buttons["search-all"].tap()
        XCTAssertTrue(element(app, "row-desk-cold").waitForExistence(timeout: 5), app.debugDescription)

        app.buttons["search-cancel"].tap()
        XCTAssertTrue(element(app, "row-desk-api-fix").waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertFalse(field.exists, "Cancel leaves the field up")
    }

    /// A machine with no row at all still says what the search looked for, and offers every machine.
    @MainActor
    func testSearchOnAMachineWithNoRowsOffersEveryMachine() {
        let app = launched(extra: ["-demoBuildBoxDown"])
        app.buttons["chip-build-box"].tap()
        app.buttons["search"].tap()
        let field = app.textFields["search-field"]
        XCTAssertTrue(field.waitForExistence(timeout: 5), app.debugDescription)
        field.typeText("cold")
        XCTAssertTrue(app.buttons["search-all"].waitForExistence(timeout: 5), app.debugDescription)
        app.buttons["search-all"].tap()
        XCTAssertTrue(element(app, "row-desk-cold").waitForExistence(timeout: 5), app.debugDescription)
    }

    @MainActor
    func testSearchFindsABranchAndAPullRequest() {
        let app = launched(extra: ["-demoReady", "-demoShip"])
        app.buttons["search"].tap()
        let field = app.textFields["search-field"]
        XCTAssertTrue(field.waitForExistence(timeout: 5), app.debugDescription)
        field.typeText("#219")
        XCTAssertTrue(element(app, "row-desk-ember-billing").waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertFalse(element(app, "row-desk-kindle-web").exists, "another pull request shows")
        field.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: 4) + "quick-start")
        XCTAssertTrue(element(app, "ready-docs-docs-quick-start").waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertFalse(element(app, "row-desk-ember-billing").exists, "the last search still shows")
    }

    // MARK: Helpers

    @MainActor
    private func element(_ app: XCUIApplication, _ id: String) -> XCUIElement {
        app.descendants(matching: .any)[id]
    }

    /// A row by its machine and name, scrolled into view.
    @MainActor
    private func row(_ app: XCUIApplication, _ host: String, _ name: String) -> XCUIElement {
        let row = app.descendants(matching: .any)["row-\(host)-\(name)"]
        for _ in 0..<10 {
            if row.waitForExistence(timeout: 2), row.isHittable, clearOfTheMatch(app, row) { return row }
            app.swipeUp(velocity: .slow)
        }
        XCTFail("no row \(name) on \(host): \(app.debugDescription)")
        return row
    }

    /// The row lies wholly above the match at the bottom of Needs you. A row the list is still
    /// carrying past the match can be hittable at its edge while a swipe at its middle lands on
    /// the match: the list ends above the match only once it stops.
    @MainActor
    private func clearOfTheMatch(_ app: XCUIApplication, _ row: XCUIElement) -> Bool {
        let match = app.descendants(matching: .any)["stoker-match"]
        return !match.exists || row.frame.maxY <= match.frame.minY
    }

    @MainActor
    private func group(_ app: XCUIApplication, _ name: String) -> XCUIElement {
        app.descendants(matching: .any)["group-\(name)"]
    }

    /// A swipe on a row: a full one runs the edge's action, a short one shows the buttons.
    @MainActor
    private func swipe(_ row: XCUIElement, left: Bool, full: Bool) {
        let from = row.coordinate(withNormalizedOffset: CGVector(dx: left ? 0.95 : 0.05, dy: 0.5))
        let by = row.frame.width * (full ? 0.9 : 0.45) * (left ? -1 : 1)
        from.press(forDuration: 0.05, thenDragTo: from.withOffset(CGVector(dx: by, dy: 0)),
                   withVelocity: full ? .fast : .slow, thenHoldForDuration: full ? 0 : 0.2)
    }

    @MainActor
    private func tapSwipe(_ app: XCUIApplication, _ label: String) {
        let button = app.buttons[label].firstMatch
        XCTAssertTrue(button.waitForExistence(timeout: 5), "no \(label) swipe button: \(app.debugDescription)")
        button.tap()
    }

    /// A button of the confirmation dialog, not the swipe button of the same name.
    @MainActor
    private func dialogButton(_ app: XCUIApplication, _ label: String) -> XCUIElement {
        let sheet = app.sheets.firstMatch
        XCTAssertTrue(sheet.waitForExistence(timeout: 5), "no dialog: \(app.debugDescription)")
        return sheet.buttons[label]
    }

    /// Every field of the last act the demo received.
    @MainActor
    private func last(_ app: XCUIApplication) -> String {
        app.staticTexts["demo-act-last"].value as? String ?? ""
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

    /// Settings shows the app icon as one row; it opens a drawer of every colour set of the mark,
    /// the mark itself chosen, and Done closes it (the owner, 2026-12-05: "a second level option
    /// from a drawer").
    @MainActor
    func testSettingsListsEveryAppIcon() {
        let app = launched()
        app.buttons["settings"].tap()
        let row = app.buttons["app-icon-row"]
        if !row.waitForExistence(timeout: 5) { app.swipeUp() }
        XCTAssertTrue(row.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(row.value as? String, "Four red")
        let mark = app.buttons["app-icon-four-red"]
        XCTAssertFalse(mark.exists, "the icons show before the row's tap")

        row.tap()
        XCTAssertTrue(mark.waitForExistence(timeout: 5), app.debugDescription)
        let icons = app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH %@ AND identifier != %@", "app-icon-", "app-icon-row"))
        XCTAssertEqual(icons.count, 16, app.debugDescription)
        XCTAssertEqual(mark.label, "Four red")
        XCTAssertTrue(mark.isSelected, "the mark is not the chosen icon")

        app.buttons["Done"].tap()
        XCTAssertTrue(mark.waitForNonExistence(timeout: 5), "Done left the drawer open")
    }

}
