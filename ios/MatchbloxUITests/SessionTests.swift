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
        toTheConsole(app)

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

    /// The raw console, too, shrinks above the keyboard: its last row, where the agent's input
    /// line is, ends above the keyboard and the belt on it.
    @MainActor
    func testTheRawConsoleShowsAboveTheKeyboard() {
        let app = XCUIApplication()
        app.launchArguments = ["-openDemoHost", "-rawConsole", "-uiTestTerminalText"]
        app.launch()
        toTheConsole(app)
        let terminal = app.descendants(matching: .any)["demo-terminal"]
        XCTAssertTrue(terminal.waitForExistence(timeout: 30), app.debugDescription)

        app.buttons["Show keyboard"].firstMatch.tap()
        app.dismissKeyboardTip()
        let keyboard = app.keyboards.firstMatch
        XCTAssertTrue(keyboard.waitForExistence(timeout: 10), "no keyboard rose: \(app.debugDescription)")
        let hide = app.buttons["Hide keyboard"].firstMatch
        XCTAssertTrue(hide.waitForExistence(timeout: 10), app.debugDescription)

        let rows = app.descendants(matching: .any)["ui-test-rows"]
        var last = CGRect.null
        let top = min(keyboard.frame.minY, hide.frame.minY)
        let deadline = Date().addingTimeInterval(10)
        repeat {
            last = (rows.value as? String ?? "").components(separatedBy: "\n").compactMap { row -> CGRect? in
                guard let tab = row.firstIndex(of: "\t") else { return nil }
                let numbers = row[..<tab].split(separator: " ").compactMap { Double($0) }
                guard numbers.count == 4 else { return nil }
                return CGRect(x: numbers[0], y: numbers[1], width: numbers[2], height: numbers[3])
            }.max { $0.maxY < $1.maxY } ?? .null
            if !last.isNull, last.maxY <= top, terminal.frame.maxY <= top { break }
            Thread.sleep(forTimeInterval: 0.25)
        } while Date() < deadline
        XCTAssertFalse(last.isNull, "the console shows no rows: \(rows.value ?? "nil")")
        XCTAssertLessThanOrEqual(last.maxY, top, "the console's last row \(last) is under the keyboard and its belt, from \(top)")
        XCTAssertLessThanOrEqual(terminal.frame.maxY, top, "the console \(terminal.frame) runs under the keyboard and its belt, from \(top)")
    }

    /// The app switcher keeps a snapshot of the screen: away from it, the privacy cover hides the
    /// pane, and back on it the pane shows again.
    @MainActor
    func testTheAppSwitcherSeesNoPane() {
        let app = launched(extra: ["-uiTestCoverLog"])
        let terminal = openSession(app, "api-fix")
        sendToTheBackground(app)
        app.activate()
        let log = app.descendants(matching: .any)["ui-test-log"]
        XCTAssertTrue(log.waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertTrue((log.value as? String ?? "").contains("cover"), "the cover never showed: \(log.value ?? "nil")")
        XCTAssertTrue(app.descendants(matching: .any)["privacy-cover"].waitForNonExistence(timeout: 10), app.debugDescription)
        XCTAssertTrue(terminal.waitForExistence(timeout: 10), app.debugDescription)
    }

    /// A tap on a working row opens the session screen on that agent's pane: no console.
    @MainActor
    func testATapOpensTheSessionScreen() {
        let app = launched()
        row(app, "pocket").tap()
        let terminal = app.descendants(matching: .any)["session-terminal"]
        XCTAssertTrue(terminal.waitForExistence(timeout: 10), app.debugDescription)
        expect(terminal, holds: "pocket · matchblox · desk")
        XCTAssertFalse(app.descendants(matching: .any)["demo-terminal"].exists, "the console opened")
    }

    /// A Claude or Codex session opens in its chat, the terminal one tap away (the owner,
    /// 2026-12-17). A session of any other agent opens in its terminal, with no toggle.
    @MainActor
    func testDefaultView() {
        let app = launched()
        row(app, "api-fix").press(forDuration: 1.0)
        let mode = app.buttons["chat-mode"]
        XCTAssertTrue(mode.waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertEqual(mode.value as? String, "Chat")
        XCTAssertTrue(chatOpening(app).waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertFalse(app.descendants(matching: .any)["session-terminal"].exists, "the terminal opened under the chat")

        app.buttons["back-needs-you"].tap()
        expectNeedsYou(app)
        _ = openSession(app, "pocket")
        XCTAssertFalse(app.buttons["chat-mode"].exists, "a session with no chat offers one")
    }

    /// Chat and terminal are two views of one running agent: each shows at once, the pane goes
    /// on ticking, and the chat comes back as it was, with no opening line.
    @MainActor
    func testTheToggleKeepsTheAgentRunning() {
        let app = launched()
        row(app, "api-fix").press(forDuration: 1.0)
        let said = chatOpening(app)
        XCTAssertTrue(said.waitForExistence(timeout: 10), app.debugDescription)

        app.toTheTerminal()
        let terminal = app.descendants(matching: .any)["session-terminal"]
        XCTAssertTrue(terminal.waitForExistence(timeout: 10), app.debugDescription)
        let seen = newestTick(in: terminal, after: 0, timeout: 20)
        XCTAssertGreaterThan(seen, 0, "the pane never ticked: \(terminal.value ?? "nil")")

        let mode = app.buttons["chat-mode"]
        mode.tap()
        XCTAssertTrue(said.waitForExistence(timeout: 1), "the chat did not come back at once: \(app.debugDescription)")
        XCTAssertFalse(app.staticTexts["Opening chat…"].exists, "the chat opened again")

        mode.tap()
        XCTAssertTrue(terminal.waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertGreaterThan(newestTick(in: terminal, after: seen, timeout: 20), seen,
                             "the agent's pane stopped: \(terminal.value ?? "nil")")
    }

    /// The chat's sidebar has Agent, Change and Ship, and its one gold button is the next act:
    /// a tap opens the review of the session's change (#757).
    @MainActor
    func testTheSidebarShowsItsThreeSections() {
        let app = launched()
        _ = openSession(app, "api-fix")
        let mode = app.buttons["chat-mode"]
        XCTAssertTrue(mode.waitForExistence(timeout: 10))
        mode.tap()
        let details = app.buttons["chat-context"]
        XCTAssertTrue(details.waitForExistence(timeout: 5))
        details.tap()
        let sidebar = app.descendants(matching: .any).matching(identifier: "chat-context-sidebar").firstMatch
        XCTAssertTrue(sidebar.waitForExistence(timeout: 5))
        for title in ["Agent", "Change", "Ship"] {
            XCTAssertTrue(app.staticTexts[title].exists, "no \(title) section: \(app.debugDescription)")
        }
        XCTAssertTrue(app.staticTexts["fix/retry-policy · against main"].exists, app.debugDescription)
        let next = app.buttons["chat-context-next"]
        XCTAssertTrue(next.exists, app.debugDescription)
        XCTAssertEqual(next.label, "Review 3 files")

        next.tap()
        let opened = app.descendants(matching: .any).matching(
            NSPredicate(format: "identifier IN %@", ["review-note", "review-range", "review-line"])).firstMatch
        XCTAssertTrue(opened.waitForExistence(timeout: 10), "the next act does not open the review: \(app.debugDescription)")
    }

    /// A turn is its message, one line for its work, and its answer: the steps stay under the
    /// line until a tap opens them (#758).
    @MainActor
    func testATurnFoldsItsWork() {
        let app = launched()
        _ = openSession(app, "api-fix")
        let mode = app.buttons["chat-mode"]
        XCTAssertTrue(mode.waitForExistence(timeout: 10))
        mode.tap()
        XCTAssertTrue(chatOpening(app).waitForExistence(timeout: 5), app.debugDescription)
        let line = app.buttons["chat-work-line"]
        XCTAssertTrue(line.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(line.label, "Worked 2m 14s · 9 steps")
        let step = app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", "backoff.go")).firstMatch
        XCTAssertFalse(step.exists, "a step shows before its fold opens: \(app.debugDescription)")
        XCTAssertTrue(app.staticTexts.containing(NSPredicate(format: "label BEGINSWITH %@", "The client now retries")).firstMatch.exists,
                      "the answer is folded: \(app.debugDescription)")

        line.tap()
        XCTAssertTrue(step.waitForExistence(timeout: 5), "the line does not open its steps: \(app.debugDescription)")
    }

    /// A turn that changed files says how many, and a tap opens the review of the session's
    /// change (#758).
    @MainActor
    func testChangedFilesOpenTheReview() {
        let app = launched()
        _ = openSession(app, "api-fix")
        let mode = app.buttons["chat-mode"]
        XCTAssertTrue(mode.waitForExistence(timeout: 10))
        mode.tap()
        let changed = app.buttons["chat-changed-files"]
        XCTAssertTrue(changed.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(changed.label, "Changed 3 files")

        changed.tap()
        let opened = app.descendants(matching: .any).matching(
            NSPredicate(format: "identifier IN %@", ["review-note", "review-range", "review-line"])).firstMatch
        XCTAssertTrue(opened.waitForExistence(timeout: 10), "the changed files do not open the review: \(app.debugDescription)")
    }

    /// A review the app sent shows in the chat as one card of the builder's, with its count.
    @MainActor
    func testASentReviewIsACard() {
        let app = launched()
        _ = openSession(app, "api-fix")
        let mode = app.buttons["chat-mode"]
        XCTAssertTrue(mode.waitForExistence(timeout: 10))
        mode.tap()
        let card = app.staticTexts["chat-review-card"]
        XCTAssertTrue(card.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(card.label, "Review · 2 comments")
    }

    /// The review opened from the sidebar is covered in the app switcher too: it shows over the
    /// session screen's own cover.
    @MainActor
    func testTheAppSwitcherSeesNoReview() {
        let app = launched(extra: ["-uiTestCoverLog"])
        _ = openSession(app, "api-fix")
        let mode = app.buttons["chat-mode"]
        XCTAssertTrue(mode.waitForExistence(timeout: 10))
        mode.tap()
        app.buttons["chat-context"].tap()
        let next = app.buttons["chat-context-next"]
        XCTAssertTrue(next.waitForExistence(timeout: 5), app.debugDescription)
        next.tap()
        let opened = app.descendants(matching: .any).matching(
            NSPredicate(format: "identifier IN %@", ["review-note", "review-range", "review-line"])).firstMatch
        XCTAssertTrue(opened.waitForExistence(timeout: 10), app.debugDescription)
        sendToTheBackground(app)
        app.activate()
        let log = app.descendants(matching: .any)["ui-test-log"]
        XCTAssertTrue(log.waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertTrue((log.value as? String ?? "").contains("review-cover"), "the review's cover never showed: \(log.value ?? "nil")")
        XCTAssertTrue(app.descendants(matching: .any)["review-privacy-cover"].waitForNonExistence(timeout: 10), "the cover stays")
    }

    @MainActor
    func testChatDemoKeepsTheConversationWhenTheHarnessChanges() {
        let app = launched()
        _ = openSession(app, "api-fix")
        let mode = app.buttons["chat-mode"]
        XCTAssertTrue(mode.waitForExistence(timeout: 10))
        mode.tap()

        let original = app.staticTexts.containing(NSPredicate(format: "label BEGINSWITH %@", "Fix the retry loop.")).firstMatch
        XCTAssertTrue(original.waitForExistence(timeout: 5))
        XCTAssertFalse(app.descendants(matching: .any)["session-terminal"].isHittable)
        XCTAssertTrue(app.buttons["chat-send"].isHittable)

        let details = app.buttons["chat-context"]
        XCTAssertTrue(details.isHittable)
        XCTAssertEqual(details.frame.midY, mode.frame.midY, accuracy: 1)
        XCTAssertFalse(app.buttons["chat-reload"].exists)
        details.tap()
        let sidebar = app.descendants(matching: .any).matching(identifier: "chat-context-sidebar").firstMatch
        XCTAssertTrue(sidebar.waitForExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts["Ship"].exists)
        XCTAssertTrue(details.isHittable)
        details.tap()
        XCTAssertTrue(sidebar.waitForNonExistence(timeout: 5))

        mode.tap()
        XCTAssertTrue(app.descendants(matching: .any)["session-terminal"].waitForExistence(timeout: 5))
        mode.tap()
        XCTAssertTrue(original.waitForExistence(timeout: 5))

        let chip = app.buttons["chat-agent-chip"]
        var confirm = openHandOff(app)
        XCTAssertFalse(confirm.isEnabled, "the button is on before a pick")
        let grok = app.buttons["handoff-row-cursor-agent-personal"]
        XCTAssertTrue(grok.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertTrue(app.buttons["handoff-row-codex-work"].exists)
        XCTAssertTrue(app.buttons["handoff-row-opencode-host credentials"].exists)
        snapshot(app, "Choose a handoff target")

        grok.tap()
        XCTAssertTrue(waitForLabel(confirm, "Hand off to Grok Build · personal"), confirm.label)
        app.buttons["handoff-cancel"].tap()
        XCTAssertTrue(confirm.waitForNonExistence(timeout: 5), "Cancel left the sheet open")
        let arrivals = app.descendants(matching: .any).matching(identifier: "handoff-arrival")
        XCTAssertFalse(app.descendants(matching: .any)["handoff-card"].exists, "Cancel started a hand off")
        XCTAssertFalse(arrivals.firstMatch.exists)

        confirm = openHandOff(app)
        grok.tap()
        confirm.tap()
        XCTAssertTrue(arrivals.firstMatch.waitForExistence(timeout: 15), app.debugDescription)
        XCTAssertTrue(original.exists)
        XCTAssertEqual(chip.value as? String, "personal")

        confirm = openHandOff(app)
        XCTAssertTrue(app.buttons["handoff-row-claude-work"].waitForExistence(timeout: 5), app.debugDescription)
        app.buttons["handoff-row-opencode-host credentials"].tap()
        confirm.tap()
        XCTAssertTrue(arrivals.element(boundBy: 1).waitForExistence(timeout: 15), app.debugDescription)

        app.buttons["chat-send"].tap()
        let reply = app.staticTexts.containing(NSPredicate(format: "label BEGINSWITH %@", "Add a test for HTTP 401.")).firstMatch
        XCTAssertTrue(reply.waitForExistence(timeout: 5))
        XCTAssertTrue(arrivals.element(boundBy: 1).exists)
        snapshot(app, "Conversation after two handoffs")
    }

    /// The chip by the input opens the hand off's sheet: what runs now with its limits, and the
    /// choices. An account of the same login takes no pick. Another account of the same agent
    /// keeps the conversation: the card shows the three steps, then the chat says who goes on.
    @MainActor
    func testHandOffPicksAnAccount() {
        let app = launched()
        openChat(app)
        let chip = app.buttons["chat-agent-chip"]
        XCTAssertTrue(chip.waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertEqual(chip.value as? String, "work")

        let confirm = openHandOff(app)
        XCTAssertFalse(confirm.isEnabled, "the button is on before a pick")
        let now = app.descendants(matching: .any)["handoff-now"]
        XCTAssertTrue(now.label.contains("Claude Code · work"), now.label)
        XCTAssertTrue(now.label.contains("week 84%"), now.label)
        let spare = app.descendants(matching: .any)["handoff-row-claude-spare"]
        XCTAssertTrue(spare.label.contains("Same login as work. The limits are the same."), spare.label)
        XCTAssertFalse(app.buttons["handoff-row-claude-spare"].exists, "a row that cannot help is a button")

        let personal = app.buttons["handoff-row-claude-personal"]
        XCTAssertTrue(personal.label.contains("week 11%"), personal.label)
        personal.tap()
        XCTAssertTrue(personal.isSelected)
        XCTAssertTrue(waitForLabel(confirm, "Continue on personal"), confirm.label)
        XCTAssertFalse(app.descendants(matching: .any)["handoff-note"].exists, "a move takes a note")
        snapshot(app, "The hand off sheet with an account picked")

        confirm.tap()
        let card = app.descendants(matching: .any)["handoff-card"]
        XCTAssertTrue(card.waitForExistence(timeout: 5), app.debugDescription)
        let steps = app.descendants(matching: .any).matching(NSPredicate(format: "identifier BEGINSWITH %@", "handoff-step-"))
        XCTAssertEqual(steps.count, 3, app.debugDescription)

        let arrival = app.descendants(matching: .any)["handoff-arrival"]
        XCTAssertTrue(arrival.waitForExistence(timeout: 15), app.debugDescription)
        XCTAssertTrue(arrival.label.hasPrefix("Claude Code · work → Claude Code · personal · "), arrival.label)
        XCTAssertTrue(card.waitForNonExistence(timeout: 5), "the card stayed after the arrival")
        XCTAssertTrue(chatOpening(app).exists, "the move lost the conversation")
        XCTAssertEqual(chip.value as? String, "personal")
        XCTAssertTrue(app.descendants(matching: .any)["chat-draft"].exists, "the input did not come back")
        snapshot(app, "The agent goes on, on another account")
    }

    /// While the agent works, a hand off waits for the turn's end: the chip says so, the input
    /// stays on, and "Do not hand off" drops it.
    @MainActor
    func testAWaitingHandOffIsDropped() {
        let app = launched(extra: ["-demoSlowTurn"])
        openChat(app)
        app.buttons["chat-send"].tap()
        let reply = app.staticTexts.containing(NSPredicate(format: "label BEGINSWITH %@", "Add a test for HTTP 401.")).firstMatch
        XCTAssertTrue(reply.waitForExistence(timeout: 5), app.debugDescription)

        let confirm = openHandOff(app)
        let after = app.buttons["handoff-when-after"]
        XCTAssertTrue(after.waitForExistence(timeout: 5), "the sheet does not ask when: " + app.debugDescription)
        XCTAssertTrue(after.isSelected)
        app.buttons["handoff-row-codex-work"].tap()
        XCTAssertTrue(waitForLabel(confirm, "Hand off after this turn"), confirm.label)
        confirm.tap()

        let drop = app.buttons["handoff-drop"]
        XCTAssertTrue(drop.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(drop.label, "Do not hand off")
        let chip = app.buttons["chat-agent-chip"]
        XCTAssertEqual(chip.value as? String, "work, after this turn")
        XCTAssertTrue(app.descendants(matching: .any)["chat-draft"].exists, "the input is off while the hand off waits")
        snapshot(app, "A hand off waits for the turn's end")

        drop.tap()
        XCTAssertTrue(app.descendants(matching: .any)["handoff-card"].waitForNonExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(chip.value as? String, "work")
        XCTAssertFalse(app.descendants(matching: .any)["handoff-arrival"].exists, "a dropped hand off arrived")
    }

    /// With `-demoHandoffFails` the new agent does not start. The card says so in the host's
    /// words, the input is off, and "Start Claude Code again" brings the input back.
    @MainActor
    func testAFailedStartRecovers() {
        let app = launched(extra: ["-demoHandoffFails"])
        openChat(app)
        let confirm = openHandOff(app)
        app.buttons["handoff-row-codex-work"].tap()
        XCTAssertTrue(waitForLabel(confirm, "Hand off to Codex · work"), confirm.label)
        confirm.tap()

        let restart = app.buttons["handoff-restart"]
        XCTAssertTrue(restart.waitForExistence(timeout: 15), app.debugDescription)
        XCTAssertEqual(restart.label, "Start Claude Code again")
        XCTAssertTrue(app.staticTexts["Codex did not start"].exists, app.debugDescription)
        XCTAssertFalse(app.buttons["handoff-retry"].exists, "the host reads no choices for a pane with no agent")
        XCTAssertEqual(app.staticTexts["chat-input-off"].label, "No agent runs")
        XCTAssertFalse(app.descendants(matching: .any)["chat-draft"].exists, "the input is on with no agent")
        snapshot(app, "The new agent did not start")

        restart.tap()
        XCTAssertTrue(app.descendants(matching: .any)["chat-draft"].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertFalse(app.descendants(matching: .any)["handoff-card"].exists)
        XCTAssertEqual(app.buttons["chat-agent-chip"].value as? String, "work")
        XCTAssertTrue(chatOpening(app).exists, "the conversation is gone")
    }

    /// Opens the hand off's sheet from the chip by the input, at its full height, and gives its
    /// button.
    @MainActor
    private func openHandOff(_ app: XCUIApplication) -> XCUIElement {
        let chip = app.buttons["chat-agent-chip"]
        XCTAssertTrue(chip.waitForExistence(timeout: 10), app.debugDescription)
        chip.tap()
        let confirm = app.buttons["chat-confirm-handoff"]
        XCTAssertTrue(confirm.waitForExistence(timeout: 5), "the tap on the chip opened no sheet: " + app.debugDescription)
        app.staticTexts["handoff-title"].swipeUp()
        return confirm
    }

    /// A permission is a card under the chat, with the agent's own options: Allow, Allow always,
    /// and Deny with a typed reason, which goes to the agent as a message.
    @MainActor
    func testAPermissionIsAnsweredInTheChat() {
        let app = launched()
        openChat(app)

        preview(app, "Agent asks a permission")
        XCTAssertTrue(app.staticTexts["go test ./internal/retry/..."].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertFalse(app.buttons["chat-send"].exists, "the composer shows under a prompt")
        app.buttons["prompt-option-1"].tap()
        expectChosen(app, "Yes")

        preview(app, "Agent asks a permission")
        app.buttons["prompt-option-2"].tap()
        let send = app.buttons["Send"].firstMatch
        XCTAssertTrue(send.waitForExistence(timeout: 5), "don't ask again asks first: " + app.debugDescription)
        send.tap()
        expectChosen(app, "Yes, and don't ask again for go test commands in this folder")

        preview(app, "Agent asks a permission")
        app.buttons["prompt-option-3"].tap()
        let reason = app.descendants(matching: .any)["prompt-typed"]
        XCTAssertTrue(reason.waitForExistence(timeout: 5), app.debugDescription)
        reason.tap()
        reason.typeText("Run only the retry tests")
        app.buttons["prompt-send"].tap()
        expectChosen(app, "No, and tell Claude what to do differently")
        XCTAssertTrue(app.staticTexts["Run only the retry tests"].waitForExistence(timeout: 5), "the reason did not go as a message")
        snapshot(app, "A permission answered three ways")
    }

    /// Two questions are stepped through on the card: several answers to the first, a typed
    /// "Other" answer to the second, then one send.
    @MainActor
    func testTwoQuestionsAreSteppedThroughInTheChat() {
        let app = launched()
        openChat(app)

        preview(app, "Agent asks two questions")
        XCTAssertTrue(app.staticTexts["Question 1 of 2"].waitForExistence(timeout: 5), app.debugDescription)
        app.buttons["prompt-option-1"].tap()
        app.buttons["prompt-option-2"].tap()
        XCTAssertTrue(app.buttons["prompt-option-2"].isSelected)
        app.buttons["prompt-next"].tap()

        XCTAssertTrue(app.staticTexts["Where should the test live?"].waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertTrue(app.staticTexts["Which cases should the retry test cover?"].waitForNonExistence(timeout: 5),
                      "the first question did not give way")
        XCTAssertTrue(app.staticTexts["Question 2 of 2"].exists)
        app.buttons["prompt-other"].tap()
        let other = app.descendants(matching: .any)["prompt-other-text"]
        XCTAssertTrue(other.waitForExistence(timeout: 5), app.debugDescription)
        other.tap()
        other.typeText("integration_test.go")
        app.buttons["prompt-next"].tap()
        expectChosen(app, "HTTP 401, Timeout · integration_test.go")
        snapshot(app, "Two questions answered")
    }

    /// The plan shows in the card in the agent's words, and one tap approves it.
    @MainActor
    func testThePlanIsApprovedInTheChat() {
        let app = launched()
        openChat(app)

        preview(app, "Agent shows its plan")
        let plan = app.staticTexts.containing(NSPredicate(format: "label CONTAINS %@", "Retry timeouts only")).firstMatch
        XCTAssertTrue(plan.waitForExistence(timeout: 5), app.debugDescription)
        app.buttons["prompt-option-2"].tap()
        expectChosen(app, "Yes, and manually approve edits")
        snapshot(app, "The plan approved")
    }

    /// A plan option that lets the agent run without asking asks "Runs without asking. Send?"
    /// first, as the mode chip does: Cancel sends nothing and keeps the card, Send answers.
    @MainActor
    func testAWideningPlanOptionAsksFirst() {
        let app = launched()
        openChat(app)

        preview(app, "Agent shows its plan")
        let option = app.buttons["prompt-option-1"]
        XCTAssertTrue(option.waitForExistence(timeout: 5), app.debugDescription)
        option.tap()
        XCTAssertTrue(app.staticTexts["Runs without asking. Send?"].waitForExistence(timeout: 5), app.debugDescription)
        app.buttons["Cancel"].firstMatch.tap()
        XCTAssertTrue(app.staticTexts["Runs without asking. Send?"].waitForNonExistence(timeout: 5), app.debugDescription)
        XCTAssertTrue(option.exists, "a cancelled option keeps the card")
        XCTAssertFalse(app.staticTexts["You chose Yes, and auto-accept edits"].exists, "a cancelled option sent an answer")

        option.tap()
        let send = app.buttons["Send"].firstMatch
        XCTAssertTrue(send.waitForExistence(timeout: 5), app.debugDescription)
        send.tap()
        expectChosen(app, "Yes, and auto-accept edits")
        snapshot(app, "A widening plan option confirmed")
    }

    /// The agent's todo list is pinned above the input and ticks off as it works; a tap folds
    /// it to "n of 4 done". Its Progress line is a slim bar at the top that names the step.
    @MainActor
    func testTheTodoListAndProgressArePinnedInTheChat() {
        let app = launched()
        openChat(app)
        XCTAssertFalse(app.descendants(matching: .any)["todo-card"].exists, "no list before the agent writes one")
        XCTAssertFalse(app.descendants(matching: .any)["chat-progress"].exists, "no bar before a Progress line")

        previewState(app, "Agent works through its todo list")
        let summary = app.buttons["todo-summary"]
        XCTAssertTrue(summary.waitForExistence(timeout: 5), app.debugDescription)
        let ticking = NSPredicate(format: "label MATCHES %@", "[1-3] of 4 done")
        XCTAssertEqual(XCTWaiter.wait(for: [XCTNSPredicateExpectation(predicate: ticking, object: summary)], timeout: 5), .completed,
                       "an item ticks off: " + summary.label)
        XCTAssertEqual(app.descendants(matching: .any).matching(identifier: "todo-item").count, 4)
        let bar = app.descendants(matching: .any)["chat-progress"]
        XCTAssertTrue(bar.exists, app.debugDescription)
        let filled = bar.value as? String ?? ""
        XCTAssertTrue(filled.contains(" of 4, "), "the bar counts and names the step: " + filled)
        snapshot(app, "The todo list and the bar")

        summary.tap()
        XCTAssertTrue(waitForValue(summary, "Folded"), app.debugDescription)
        XCTAssertEqual(app.descendants(matching: .any).matching(identifier: "todo-item").count, 0, "a folded list shows one line")
        XCTAssertTrue(waitForLabel(summary, "4 of 4 done", timeout: 10), "the folded line still counts: " + summary.label)
        snapshot(app, "The todo list folded and done")
    }

    /// The agent's plan is a card in the chat. While its prompt asks to approve it, the card
    /// folds to its first line; once answered, it opens with the plan.
    @MainActor
    func testThePlanIsACardInTheChat() {
        let app = launched()
        openChat(app)

        preview(app, "Agent shows its plan")
        let fold = app.buttons["plan-card-fold"]
        XCTAssertTrue(fold.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertTrue(waitForValue(fold, "Folded"), "the prompt card shows the plan meanwhile")
        app.buttons["prompt-option-2"].tap()
        expectChosen(app, "Yes, and manually approve edits")
        XCTAssertTrue(waitForValue(fold, "Open"), app.debugDescription)
        let step = app.staticTexts.containing(NSPredicate(format: "label CONTAINS %@", "Keep the limit of three attempts")).firstMatch
        XCTAssertTrue(step.waitForExistence(timeout: 5), app.debugDescription)
        snapshot(app, "The plan card")
    }

    /// The folder trust prompt and any other menu are cards with their own options too.
    @MainActor
    func testTheTrustPromptAndAMenuAreAnsweredInTheChat() {
        let app = launched()
        openChat(app)

        preview(app, "Agent asks to trust the folder")
        XCTAssertTrue(app.staticTexts["Do you trust the files in this folder?"].waitForExistence(timeout: 5), app.debugDescription)
        app.buttons["prompt-option-1"].tap()
        expectChosen(app, "Yes, proceed")

        preview(app, "Agent shows a menu")
        XCTAssertTrue(app.staticTexts["Pick a branch to compare"].waitForExistence(timeout: 5), app.debugDescription)
        app.buttons["prompt-option-2"].tap()
        expectChosen(app, "release-1.2")
        snapshot(app, "The trust prompt and a menu answered")
    }

    /// The chip by the input switches Claude's mode: plan at a tap, with its own placeholder;
    /// auto only after "Runs without asking. Switch?", and then the amber line.
    @MainActor
    func testTheModeChipSwitchesTheAgentsMode() {
        let app = launched()
        openChat(app)

        let chip = app.buttons["agent-mode"]
        XCTAssertTrue(chip.waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertEqual(chip.value as? String, "Manual")
        pickMode(app, "Plan")
        XCTAssertTrue(waitForValue(chip, "Plan"), app.debugDescription)
        let draft = app.descendants(matching: .any)["chat-draft"]
        XCTAssertEqual(draft.label, "Plan with Claude…", "the draft names the mode it writes in")

        pickMode(app, "Auto")
        XCTAssertTrue(app.staticTexts["Runs without asking. Switch?"].waitForExistence(timeout: 5), app.debugDescription)
        app.buttons["Cancel"].firstMatch.tap()
        XCTAssertEqual(chip.value as? String, "Plan", "a cancelled widening keeps the mode")

        pickMode(app, "Auto")
        let confirm = app.buttons["Switch to Auto"].firstMatch
        XCTAssertTrue(confirm.waitForExistence(timeout: 5), app.debugDescription)
        confirm.tap()
        XCTAssertTrue(waitForValue(chip, "Auto"), app.debugDescription)
        XCTAssertTrue(app.staticTexts["Runs without asking"].waitForExistence(timeout: 5), app.debugDescription)
        snapshot(app, "Auto mode by the input")
    }

    @MainActor
    private func pickMode(_ app: XCUIApplication, _ label: String) {
        app.buttons["agent-mode"].tap()
        let item = app.buttons[label].firstMatch
        XCTAssertTrue(item.waitForExistence(timeout: 5), app.debugDescription)
        item.tap()
    }

    @MainActor
    private func waitForValue(_ element: XCUIElement, _ value: String) -> Bool {
        let match = NSPredicate(format: "value == %@", value)
        return XCTWaiter.wait(for: [XCTNSPredicateExpectation(predicate: match, object: element)], timeout: 5) == .completed
    }

    /// Opens api-fix, the demo's chat.
    @MainActor
    private func openChat(_ app: XCUIApplication) {
        row(app, "api-fix").press(forDuration: 1.0)
        XCTAssertTrue(chatOpening(app).waitForExistence(timeout: 10), app.debugDescription)
    }

    /// Has the demo's agent put a prompt, from the chat's details, once the last answer settled.
    @MainActor
    private func preview(_ app: XCUIApplication, _ title: String) {
        previewState(app, title)
        XCTAssertTrue(app.descendants(matching: .any)["prompt-card"].waitForExistence(timeout: 5), app.debugDescription)
    }

    /// Picks a session state for the demo's agent, from the chat's details.
    @MainActor
    private func previewState(_ app: XCUIApplication, _ title: String) {
        XCTAssertTrue(app.buttons["chat-send"].waitForExistence(timeout: 10), "the composer did not come back: " + app.debugDescription)
        app.buttons["chat-context"].tap()
        let menu = app.buttons["Preview a session state"]
        XCTAssertTrue(menu.waitForExistence(timeout: 5), app.debugDescription)
        menu.tap()
        let item = app.buttons[title]
        XCTAssertTrue(item.waitForExistence(timeout: 5), app.debugDescription)
        item.tap()
    }

    @MainActor
    private func waitForLabel(_ element: XCUIElement, _ label: String, timeout: TimeInterval = 5) -> Bool {
        let match = NSPredicate(format: "label == %@", label)
        return XCTWaiter.wait(for: [XCTNSPredicateExpectation(predicate: match, object: element)], timeout: timeout) == .completed
    }

    /// The card turned into the one line of the answer.
    @MainActor
    private func expectChosen(_ app: XCUIApplication, _ answer: String) {
        XCTAssertTrue(app.staticTexts["You chose " + answer].waitForExistence(timeout: 5), app.debugDescription)
    }

    @MainActor
    private func snapshot(_ app: XCUIApplication, _ name: String) {
        let shot = XCTAttachment(screenshot: app.screenshot())
        shot.name = name
        shot.lifetime = .keepAlways
        add(shot)
    }

    /// The top bar shows the session's dot, as the desk names its state: pocket works.
    @MainActor
    func testTheTopBarShowsTheSessionsDot() {
        let app = launched()
        row(app, "pocket").tap()
        let dot = app.descendants(matching: .any)["session-dot"]
        XCTAssertTrue(dot.waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertEqual(dot.label, "working")
    }

    @MainActor
    func testBackReturnsToNeedsYou() {
        let app = launched()
        let terminal = openSession(app, "api-fix")
        let back = app.buttons["back-needs-you"]
        XCTAssertEqual(back.label, "Sessions")
        XCTAssertGreaterThanOrEqual(back.frame.height, 44)
        XCTAssertGreaterThanOrEqual(back.frame.width, 44)
        back.tap()
        expectNeedsYou(app)
        XCTAssertFalse(terminal.isHittable, "the list did not come over the session")
    }

    /// A session's belt is the agent's: with Board picked for the console, it shows Steer, whose
    /// Escape and Interrupt the agent needs, and no console key. Escape and Interrupt rest beside
    /// the home row, so neither needs a turn of the belt. Its ◂ goes back to Needs you, and types
    /// nothing into the agent.
    @MainActor
    func testTheSessionBeltIsTheAgents() {
        let app = launched(extra: ["-belt.layout", "board"])
        let terminal = openSession(app, "pocket")
        XCTAssertTrue(app.buttons["Layouts, steer"].firstMatch.waitForExistence(timeout: 5), app.debugDescription)
        for key in ["Back to matchblox", "Up", "Down", "Return", "Escape", "Interrupt"] {
            let button = app.buttons[key].firstMatch
            XCTAssertTrue(button.waitForExistence(timeout: 5), "no \(key) key at rest on a session's belt: \(app.debugDescription)")
            XCTAssertTrue(button.isHittable, "\(key) is not on the screen at rest")
        }
        XCTAssertFalse(app.buttons["Tab"].exists, "Tab rests on the screen: it waits one page on")
        XCTAssertFalse(app.buttons["menu"].exists, "a console key shows on a session's belt")
        app.buttons["Back to matchblox"].firstMatch.tap()
        expectNeedsYou(app)
        XCTAssertFalse(terminal.isHittable, "the list did not come over the session")
    }

    @MainActor
    func testASwipeFromTheLeftEdgeBringsTheList() {
        let app = launched()
        let terminal = openSession(app, "api-fix")
        swipeInFromTheLeftEdge(app)
        expectNeedsYou(app)
        XCTAssertFalse(terminal.isHittable, "the list did not come over the session")
    }

    /// BOX on the belt opens home over the session, and `‹` goes back to the session as it was.
    @MainActor
    func testBoxFromASessionGoesBackToIt() {
        let app = launched()
        let terminal = openSession(app, "pocket")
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
        let back = app.buttons["back-session"]
        XCTAssertTrue(back.waitForExistence(timeout: 5), app.debugDescription)
        XCTAssertEqual(back.label, "Back to pocket")
        XCTAssertTrue(back.isHittable, "the way back is off screen")
        XCTAssertFalse(app.buttons["settings-back"].exists, "a second back, to Needs you, sits beside the way back to the session")
        back.tap()
        XCTAssertTrue(terminal.waitForExistence(timeout: 10), "‹ did not go back to the session: \(app.debugDescription)")
        expect(terminal, holds: "pocket · ")
        XCTAssertTrue(app.buttons["back-needs-you"].exists, app.debugDescription)
        XCTAssertFalse(app.staticTexts["▰ matchblox"].exists, "home stayed over the session")
    }

    /// A computer whose matchblox is too old stays on Needs you, its row says so, and no
    /// console opens in its place.
    @MainActor
    func testAnOutdatedHostStaysOnNeedsYou() {
        let app = XCUIApplication()
        app.launchArguments = ["-openDemoHost", "-demoOldHost"]
        app.launch()
        let line = app.staticTexts["Update matchblox on desk for the native list"]
        XCTAssertTrue(line.waitForExistence(timeout: 30), app.debugDescription)
        XCTAssertFalse(app.descendants(matching: .any)["demo-terminal"].waitForExistence(timeout: 3), "the console opened")
        XCTAssertTrue(app.buttons["chip-all"].exists, app.debugDescription)
    }

    /// A session that ended before the tap goes back to Needs you, which says so.
    @MainActor
    func testAGoneSessionGoesBackWithItsLine() {
        let app = launched(extra: ["-demoGone"])
        row(app, "migrate").tap()
        XCTAssertTrue(app.staticTexts["migrate ended on desk"].waitForExistence(timeout: 10), app.debugDescription)
        expectNeedsYou(app)
        XCTAssertFalse(app.descendants(matching: .any)["session-terminal"].exists, app.debugDescription)
    }

    /// The demo drops its link 3 s after the open and takes no dial for 2 s: the last screen
    /// stays, dimmed, under a line and Try again, and once the link is back it is live with no tap.
    @MainActor
    func testADropDimsAndComesBack() {
        let app = launched(extra: ["-demoLinkDrop"])
        let terminal = openSession(app, "api-fix")
        let line = app.staticTexts["Can't reach desk · trying again"]
        XCTAssertTrue(line.waitForExistence(timeout: 20), app.debugDescription)
        XCTAssertTrue(app.buttons["Try again"].exists, app.debugDescription)
        XCTAssertTrue((terminal.value as? String ?? "").contains("api-fix · "),
                      "the dimmed screen lost its lines: \(terminal.value ?? "nil")")

        XCTAssertTrue(line.waitForNonExistence(timeout: 7), "the line stayed: \(app.debugDescription)")
        XCTAssertFalse(app.buttons["Try again"].exists, app.debugDescription)
        app.buttons["Show keyboard"].firstMatch.tap()
        app.dismissKeyboardTip()
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 10), "no keyboard rose: \(app.debugDescription)")
        app.typeText("live-again")
        expect(terminal, holds: "live-again")
    }

    /// A tap on a build-box row that asks nothing opens its session through desk, as a desk
    /// row does: the pane is build-box's, it types, it scrolls back into its history, and ◂
    /// goes home.
    @MainActor
    func testRemoteSessionOpensAndGoesBack() {
        let app = launched()
        row(app, "api-fix", on: "build-box").tap()
        app.toTheTerminal()
        let terminal = app.descendants(matching: .any)["session-terminal"]
        XCTAssertTrue(terminal.waitForExistence(timeout: 10), app.debugDescription)
        expect(terminal, holds: "api-fix · billing · build-box")

        app.buttons["Show keyboard"].firstMatch.tap()
        app.dismissKeyboardTip()
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 10), "no keyboard rose: \(app.debugDescription)")
        app.typeText("over-desk")
        expect(terminal, holds: "over-desk")
        app.buttons["Hide keyboard"].firstMatch.tap()
        XCTAssertTrue(app.keyboards.firstMatch.waitForNonExistence(timeout: 10), app.debugDescription)

        var shown = settled(terminal).compactMap(lineNumber)
        for _ in 0..<15 where (shown.min() ?? Int.max) > 280 {
            terminal.swipeDown()
            shown = settled(terminal).compactMap(lineNumber)
        }
        XCTAssertLessThanOrEqual(shown.min() ?? Int.max, 280, "the session did not scroll back: \(terminal.value ?? "nil")")

        app.buttons["back-needs-you"].tap()
        expectNeedsYou(app)
        XCTAssertFalse(terminal.isHittable, "the list did not come over the session")
        XCTAssertTrue(app.descendants(matching: .any)["row-build-box-api-fix"].exists, app.debugDescription)
    }

    /// The demo desk loses build-box 3 s after its session opens, for 5 s: the last screen
    /// stays, dimmed, under "build-box dropped — reconnecting" with no Try again, and once desk
    /// reaches build-box again it is live with no tap.
    @MainActor
    func testDroppedLinkSaysReconnecting() {
        let app = launched(extra: ["-demoDropPane"])
        let terminal = openSession(app, "api-fix", on: "build-box")
        let line = app.staticTexts["build-box dropped — reconnecting"]
        XCTAssertTrue(line.waitForExistence(timeout: 20), app.debugDescription)
        XCTAssertFalse(app.buttons["Try again"].exists, "Try again redials desk, which is not what dropped")
        XCTAssertTrue((terminal.value as? String ?? "").contains("api-fix · "),
                      "the dimmed screen lost its lines: \(terminal.value ?? "nil")")

        XCTAssertTrue(line.waitForNonExistence(timeout: 15), "the line stayed: \(app.debugDescription)")
        app.buttons["Show keyboard"].firstMatch.tap()
        app.dismissKeyboardTip()
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 10), "no keyboard rose: \(app.debugDescription)")
        app.typeText("back-again")
        expect(terminal, holds: "back-again")
    }

    /// A session that ends while open goes back to Needs you, which says so. Task 30 built this;
    /// it stays as the guard of the screen's ended phase.
    @MainActor
    func testAnEndedSessionGoesBackWithItsLine() {
        let app = launched(extra: ["-demoEnd"])
        _ = openSession(app, "pocket")
        XCTAssertTrue(app.staticTexts["pocket ended on desk"].waitForExistence(timeout: 5), app.debugDescription)
        expectNeedsYou(app)
        XCTAssertFalse(app.descendants(matching: .any)["session-terminal"].exists, app.debugDescription)
    }

    /// Back on the screen past the link's 30 s background grace: the same session shows, caught
    /// up with what the demo pane printed meanwhile, and no feed in between left it blank.
    @MainActor
    func testReturnShowsTheSameSessionCurrent() {
        let app = launched(extra: ["-uiTestFrameLog"])
        let terminal = openSession(app, "api-fix")
        let seen = newestTick(in: terminal, after: 0, timeout: 20)
        XCTAssertGreaterThan(seen, 0, "the pane never ticked: \(terminal.value ?? "nil")")
        let log = app.descendants(matching: .any)["ui-test-log"]
        XCTAssertTrue(log.waitForExistence(timeout: 10), app.debugDescription)
        let before = (log.value as? String ?? "").split(separator: " ").count

        sendToTheBackground(app)
        Thread.sleep(forTimeInterval: 40)
        app.activate()

        XCTAssertTrue(terminal.waitForExistence(timeout: 10), app.debugDescription)
        expect(terminal, holds: "api-fix · ")
        let now = newestTick(in: terminal, after: seen, timeout: 30)
        XCTAssertGreaterThan(now, seen, "the screen is not current: \(terminal.value ?? "nil")")
        let between = (log.value as? String ?? "").split(separator: " ").dropFirst(before)
        XCTAssertTrue(between.contains("frame"), "no feed since the return: \(log.value ?? "nil")")
        XCTAssertFalse(between.contains("empty"), "a blank frame showed: \(log.value ?? "nil")")
    }

    /// A computer whose matchblox streams no panes: the session screen says to update it in place
    /// of the pane, `‹` stays, and no console opens.
    @MainActor
    func testAnOldComputerSaysUpdate() {
        let app = launched(extra: ["-demoNoPanes"])
        row(app, "api-fix").press(forDuration: 1.0)
        app.toTheTerminal()
        let line = app.staticTexts["Update matchblox on desk to open sessions in Pocket"]
        XCTAssertTrue(line.waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertTrue(app.buttons["back-needs-you"].isHittable, app.debugDescription)
        XCTAssertFalse(app.descendants(matching: .any)["demo-terminal"].exists, "the console opened")
        XCTAssertFalse(app.descendants(matching: .any)["session-terminal"].exists, "the pane still shows")
    }

    /// The phone keeps no pane text on disk: after a session was open and closed, no file of the
    /// app's data container holds the demo pane's marker.
    @MainActor
    func testNoPaneTextOnDisk() {
        let app = launched(extra: ["-uiTestScanContainer"])
        let terminal = openSession(app, "api-fix")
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
        let terminal = openSession(app, "api-fix")
        swipeInFromTheLeftEdge(app)
        expectNeedsYou(app)
        XCTAssertFalse(terminal.isHittable, "the list did not come over the session")
        let words = app.descendants(matching: .any)["ui-test-log"].value as? String ?? ""
        XCTAssertFalse(words.contains("selected"), "the swipe selected text: \(words)")
        XCTAssertFalse(words.contains("sent"), "the swipe sent keys: \(words)")
    }

    /// An open that takes a moment says what it opens, and the line goes once the pane draws.
    @MainActor
    func testOpeningSaysItsNameAfterAMoment() {
        let app = launched(extra: ["-demoSlowOpen"])
        row(app, "migrate").tap()
        let line = app.staticTexts["Opening migrate on desk…"]
        XCTAssertTrue(line.waitForExistence(timeout: 2), app.debugDescription)
        let terminal = app.descendants(matching: .any)["session-terminal"]
        expect(terminal, holds: "migrate · billing · desk")
        XCTAssertTrue(line.waitForNonExistence(timeout: 5), "the line stayed over the pane")
    }

    /// A snapshot past the cap, as a broken host might send, keeps 2000 lines of history over
    /// the screen and no more. migrate sends 2620 lines: `line 1` … `line 2600` and its
    /// 20-line screen. The demo's pane takes the phone's rows, so a terminal of N rows keeps the
    /// last 2000 + N of them, and the count is checked against the phone's rows.
    @MainActor
    func testScrollbackStopsAtTheCap() {
        let app = launched()
        let terminal = openSession(app, "migrate")
        var shown = settled(terminal)
        var still = 0
        for _ in 0..<80 where still < 2 {
            terminal.swipeDown(velocity: .fast)
            let now = settled(terminal)
            still = now.first == shown.first ? still + 1 : 0
            shown = now
        }
        guard let top = shown.first, let oldest = lineNumber(top) else {
            return XCTFail("the top shows no history line: \(shown)")
        }
        let held = 2620 - oldest + 1
        let cap = 2000 + shown.count
        XCTAssertLessThanOrEqual(held, cap, "the terminal holds more than the cap: its top is \(top), \(shown.count) rows")
        XCTAssertGreaterThan(held, 2000, "the terminal holds less than the cap: its top is \(top), \(shown.count) rows")
    }

    /// Native gestures through the history: swipes with momentum reach `line 1000` of 1500. A hold
    /// on `1000`, clear of the left edge where the swipe back wins, selects the word; its start
    /// handle drags to the line's first letter, and Copy puts `line 1000` on the pasteboard.
    @MainActor
    func testScrollBack500LinesAndCopy() {
        let app = launched(extra: ["-uiTestPasteboard"])
        let terminal = openSession(app, "api-fix")
        let target = "line 1000"
        var shown = settled(terminal)
        for _ in 0..<40 where !shown.contains(where: { $0.trimmingCharacters(in: .whitespaces) == target }) {
            if let last = shown.compactMap(lineNumber).last, last < 1000 {
                terminal.swipeUp()
            } else {
                terminal.swipeDown()
            }
            shown = settled(terminal)
        }
        XCTAssertTrue(shown.contains { $0.trimmingCharacters(in: .whitespaces) == target },
                      "40 swipes did not reach \(target): \(shown)")

        let rows = (app.descendants(matching: .any)["ui-test-rows"].value as? String ?? "").components(separatedBy: "\n")
        guard let row = rows.first(where: { $0.components(separatedBy: "\t").last?.trimmingCharacters(in: .whitespaces) == target }),
              let tab = row.firstIndex(of: "\t") else {
            return XCTFail("no row holds \(target): \(rows)")
        }
        let numbers = row[..<tab].split(separator: " ").compactMap { Double($0) }
        guard numbers.count == 4 else { return XCTFail("the row has no frame: \(row)") }
        let frame = CGRect(x: numbers[0], y: numbers[1], width: numbers[2], height: numbers[3])
        let text = row[row.index(after: tab)...]
        let cell = frame.width / Double(text.count)
        guard let number = text.range(of: "1000") else { return XCTFail("the row has no 1000: \(row)") }
        let word = Double(text.distance(from: text.startIndex, to: number.lowerBound))
        let held = frame.minX + cell * (word + 1.5)
        XCTAssertGreaterThan(held, 30, "the hold is in the left edge, where the swipe back wins")
        let origin = app.coordinate(withNormalizedOffset: .zero)
        origin.withOffset(CGVector(dx: held, dy: frame.midY)).press(forDuration: 1.2)
        XCTAssertNotNil(copyItem(in: app), "no Copy after the hold: \(app.debugDescription)")
        let rowsAfterHold = (app.descendants(matching: .any)["ui-test-rows"].value as? String ?? "")
            .components(separatedBy: "\n")
            .filter { ["line 999", "line 1000"].contains(($0.components(separatedBy: "\t").last ?? "").trimmingCharacters(in: .whitespaces)) }

        // The start handle stands on the word's first letter, at the row's top; the lower half of
        // the row is clear of the menu over it.
        let handle = origin.withOffset(CGVector(dx: frame.minX + cell * word, dy: frame.minY + frame.height * 0.75))
        handle.press(forDuration: 0.1, thenDragTo: origin.withOffset(CGVector(dx: frame.minX, dy: frame.minY + frame.height * 0.75)))

        guard let copy = copyItem(in: app) else { return XCTFail("no Copy after the handle's drag: \(app.debugDescription)") }
        copy.tap()
        let pasteboard = app.descendants(matching: .any)["ui-test-pasteboard"]
        XCTAssertTrue(pasteboard.waitForExistence(timeout: 5), app.debugDescription)
        let copied = XCTNSPredicateExpectation(predicate: NSPredicate(format: "value == %@", target), object: pasteboard)
        XCTAssertEqual(XCTWaiter().wait(for: [copied], timeout: 5), .completed,
                       "the pasteboard does not hold exactly \(target): \(pasteboard.value ?? "nil"); held \(row), then \(rowsAfterHold)")
    }

    /// The keyboard rises over the bottom of the screen: the pane shrinks above it and the belt,
    /// and the agent's input line, where typed text shows, stays in view under the top bar.
    @MainActor
    func testTypedTextShowsAboveTheKeyboard() {
        let app = launched()
        _ = openSession(app, "pocket")
        app.buttons["Show keyboard"].firstMatch.tap()
        app.dismissKeyboardTip()
        XCTAssertTrue(app.buttons["Hide keyboard"].firstMatch.waitForExistence(timeout: 10), app.debugDescription)
        let keyboard = app.keyboards.firstMatch
        XCTAssertTrue(keyboard.waitForExistence(timeout: 10), "no keyboard rose: \(app.debugDescription)")
        app.typeText("hello")

        let bar = app.buttons["back-needs-you"].frame.maxY
        let rows = app.descendants(matching: .any)["ui-test-rows"]
        var shown = CGRect.null
        let deadline = Date().addingTimeInterval(10)
        repeat {
            shown = helloRow(in: rows.value as? String ?? "")
            if !shown.isNull, shown.minY >= bar - 1, shown.maxY <= keyboard.frame.minY { break }
            Thread.sleep(forTimeInterval: 0.25)
        } while Date() < deadline
        XCTAssertFalse(shown.isNull, "no row holds hello: \(rows.value ?? "nil")")
        XCTAssertGreaterThanOrEqual(shown.minY, bar - 1, "hello's row \(shown) is under the top bar, which ends at \(bar)")
        XCTAssertLessThanOrEqual(shown.maxY, keyboard.frame.minY,
                                 "hello's row \(shown) is under the keyboard, which starts at \(keyboard.frame.minY)")
        // One band only: the belt stands on the keyboard, with no key bar of SwiftTerm's between.
        let belt = app.otherElements["session-belt"].frame
        XCTAssertGreaterThanOrEqual(belt.maxY, keyboard.frame.minY - 2,
                                    "a band stands between the belt \(belt) and the keyboard at \(keyboard.frame.minY)")
    }

    /// A held delete on the phone's keyboard repeats over the agent's own text, with nothing typed
    /// (the owner, 2026-12-05: "holding the belt delete key works but not my keyboard key"). The
    /// keyboard repeats only while the view's text document holds text before the cursor.
    @MainActor
    func testAHeldKeyboardDeleteRepeats() {
        let app = launched(extra: ["-uiTestCoverLog"])
        _ = openSession(app, "pocket")
        app.buttons["Show keyboard"].firstMatch.tap()
        app.dismissKeyboardTip()
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 10), "no keyboard rose: \(app.debugDescription)")
        let delete = app.keys["delete"]
        XCTAssertTrue(delete.waitForExistence(timeout: 5), app.debugDescription)

        delete.press(forDuration: 3)

        let log = app.descendants(matching: .any)["ui-test-log"]
        let sent = (log.value as? String ?? "").split(separator: " ").filter { $0 == "sent" }.count
        XCTAssertGreaterThanOrEqual(sent, 5, "a held delete sent \(sent) keys: \(log.value ?? "nil")")
    }

    // MARK: Helpers

    /// The terminal's lines once a swipe's momentum has stopped: two reads alike.
    @MainActor
    private func settled(_ terminal: XCUIElement) -> [String] {
        var last = terminal.value as? String ?? ""
        let deadline = Date().addingTimeInterval(5)
        repeat {
            Thread.sleep(forTimeInterval: 0.4)
            let now = terminal.value as? String ?? ""
            if now == last { break }
            last = now
        } while Date() < deadline
        return last.components(separatedBy: "\n")
    }

    /// The frame of the row that holds `hello`, from `ui-test-rows`; null when none does.
    private func helloRow(in rows: String) -> CGRect {
        guard let row = rows.components(separatedBy: "\n").first(where: { $0.contains("hello") }),
              let tab = row.firstIndex(of: "\t") else { return .null }
        let numbers = row[..<tab].split(separator: " ").compactMap { Double($0) }
        guard numbers.count == 4 else { return .null }
        return CGRect(x: numbers[0], y: numbers[1], width: numbers[2], height: numbers[3])
    }

    /// The newest `tick N` the terminal shows once it is past `after`, or the newest at `timeout`.
    @MainActor
    private func newestTick(in terminal: XCUIElement, after: Int, timeout: TimeInterval) -> Int {
        let deadline = Date().addingTimeInterval(timeout)
        var newest = 0
        repeat {
            newest = (terminal.value as? String ?? "").components(separatedBy: "\n").compactMap { line -> Int? in
                let text = line.trimmingCharacters(in: .whitespaces)
                guard text.hasPrefix("tick ") else { return nil }
                return Int(text.dropFirst("tick ".count))
            }.max() ?? 0
            if newest > after { return newest }
            Thread.sleep(forTimeInterval: 0.5)
        } while Date() < deadline
        return newest
    }

    /// N of a history line `line N`.
    private func lineNumber(_ line: String) -> Int? {
        let text = line.trimmingCharacters(in: .whitespaces)
        guard text.hasPrefix("line ") else { return nil }
        return Int(text.dropFirst("line ".count))
    }

    /// The edit menu's Copy within 5 seconds, as a menu item or a button: the item's type in the
    /// accessibility tree differs between iOS versions.
    @MainActor
    private func copyItem(in app: XCUIApplication) -> XCUIElement? {
        let deadline = Date().addingTimeInterval(5)
        repeat {
            for copy in [app.menuItems["Copy"].firstMatch, app.buttons["Copy"].firstMatch] where copy.exists { return copy }
            Thread.sleep(forTimeInterval: 0.25)
        } while Date() < deadline
        return nil
    }

    /// The demo on home once its list came, its terminal's lines readable.
    @MainActor
    private func launched(extra: [String] = []) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-openDemoHost", "-uiTestTerminalText"] + extra
        app.launch()
        XCTAssertTrue(app.descendants(matching: .any)["row-desk-api-fix"].waitForExistence(timeout: 30), app.debugDescription)
        return app
    }

    /// A row by its machine and name, scrolled into view.
    @MainActor
    private func row(_ app: XCUIApplication, _ name: String, on machine: String = "desk") -> XCUIElement {
        let row = app.descendants(matching: .any)["row-\(machine)-\(name)"]
        for _ in 0..<10 {
            if row.waitForExistence(timeout: 2), row.isHittable { return row }
            app.swipeUp(velocity: .slow)
        }
        XCTFail("no row \(name) on \(machine): \(app.debugDescription)")
        return row
    }

    /// Opens the session's terminal with a long press on its row, which opens a row that asks
    /// too, and waits for its pane's first line. api-fix, the demo's chat, opens in its chat.
    @MainActor
    private func openSession(_ app: XCUIApplication, _ name: String, on machine: String = "desk") -> XCUIElement {
        row(app, name, on: machine).press(forDuration: 1.0)
        if name == "api-fix" { app.toTheTerminal() }
        let terminal = app.descendants(matching: .any)["session-terminal"]
        XCTAssertTrue(terminal.waitForExistence(timeout: 10), app.debugDescription)
        expect(terminal, holds: "\(name) · ")
        return terminal
    }

    /// The demo chat's first message.
    @MainActor
    private func chatOpening(_ app: XCUIApplication) -> XCUIElement {
        app.staticTexts.containing(NSPredicate(format: "label BEGINSWITH %@", "Fix the retry loop.")).firstMatch
    }

    /// Raw console on: home's ⚙, then the demo computer, opens its console.
    @MainActor
    private func toTheConsole(_ app: XCUIApplication) {
        let settings = app.buttons["settings"]
        XCTAssertTrue(settings.waitForExistence(timeout: 30), "home did not show: " + app.debugDescription)
        settings.tap()
        let demo = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "demo, ")).firstMatch
        XCTAssertTrue(demo.waitForExistence(timeout: 10), app.debugDescription)
        demo.tap()
    }

    @MainActor
    private func expect(_ terminal: XCUIElement, holds text: String) {
        let shown = XCTNSPredicateExpectation(predicate: NSPredicate(format: "value CONTAINS %@", text), object: terminal)
        XCTAssertEqual(XCTWaiter().wait(for: [shown], timeout: 10), .completed,
                       "the terminal does not show \(text): \(terminal.value ?? "nil")")
    }

    @MainActor
    private func expectNeedsYou(_ app: XCUIApplication) {
        XCTAssertTrue(app.buttons["chip-all"].waitForExistence(timeout: 10), app.debugDescription)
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
