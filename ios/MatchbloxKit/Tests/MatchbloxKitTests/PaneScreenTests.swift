import XCTest
import MatchbloxKit

final class PaneScreenTests: XCTestCase {
    private let esc: UInt8 = 0x1b

    private func snapshot(
        seq: UInt64 = 5, cursorX: Int = 2, cursorY: Int = 1, alt: Bool = false, cursorOn: Bool = true,
        keypadCursor: Bool = false, keypad: Bool = false, scrollUpper: Int = 0, scrollLower: Int = 9,
        text: String = "one\ntwo\n> \n"
    ) -> PaneSnapshot {
        PaneSnapshot(
            seq: seq, cols: 40, rows: 10, cursorX: cursorX, cursorY: cursorY, alt: alt, cursorOn: cursorOn,
            keypadCursor: keypadCursor, keypad: keypad, scrollUpper: scrollUpper, scrollLower: scrollLower, text: text
        )
    }

    private func live(_ stream: String, _ snap: PaneSnapshot? = nil) -> PaneScreen {
        var screen = PaneScreen(name: "api", host: "desk")
        _ = screen.apply(.opened(PaneOpened(stream: stream, snapshot: snap ?? snapshot())))
        return screen
    }

    private func output(_ stream: String, _ seq: UInt64, _ text: String) -> PaneEvent {
        .output(PaneOutput(stream: stream, seq: seq, data: Data(text.utf8)))
    }

    private func bytes(_ text: String) -> [UInt8] { Array(text.utf8) }

    /// A key typed on screen A goes to A's stream only, and none is kept once A closes, so the
    /// next screen never sends it to another session.
    func testInputCarriesOnlyThisScreensStream() {
        var screen = live("s-a")
        XCTAssertEqual(screen.input([0x6c]), PaneInput(stream: "s-a", data: Data([0x6c])))
        screen.close()
        XCTAssertNil(screen.input([0x6c]))
        XCTAssertNil(PaneScreen(name: "api", host: "desk").input([0x6c]), "no stream before the open")
    }

    /// Another session's output never draws on this screen nor moves its order.
    func testOutputOfAnotherStreamIsIgnored() {
        var screen = live("s-a")
        let before = screen
        XCTAssertNil(screen.apply(output("s-b", 6, "secret")))
        XCTAssertNil(screen.apply(.output(PaneOutput(stream: "s-b", seq: 6, reset: snapshot(seq: 6)))))
        XCTAssertEqual(screen, before)
    }

    func testSnapshotFeedsOneResetFrame() {
        var screen = PaneScreen(name: "api", host: "desk")
        let frame = screen.apply(.opened(PaneOpened(stream: "s-a", snapshot: snapshot())))
        XCTAssertEqual(frame, [esc] + bytes("c") + bytes("one\r\ntwo\r\n> ") + [esc] + bytes("[2;3H"))
        XCTAssertEqual(screen.phase, .live)
        XCTAssertEqual(screen.stream, "s-a")
        XCTAssertEqual(screen.seq, 5)
        XCTAssertEqual(screen.lastFeed, frame)
    }

    func testResumeContinuesInOrder() {
        var screen = live("s-a")
        XCTAssertNil(screen.apply(.opened(PaneOpened(stream: "s-a", resumed: true))))
        XCTAssertEqual(screen.apply(output("s-a", 6, "six")), bytes("six"))
        XCTAssertNil(screen.apply(output("s-a", 6, "six")), "a duplicate")
        XCTAssertEqual(screen.apply(output("s-a", 7, "seven")), bytes("seven"))
        XCTAssertEqual(screen.seq, 7)
        XCTAssertFalse(screen.needsSnapshot)

        XCTAssertNil(screen.apply(output("s-a", 9, "nine")), "a gap")
        XCTAssertTrue(screen.needsSnapshot)
        XCTAssertNil(screen.apply(output("s-a", 8, "eight")), "nothing draws until a fresh screen")

        let reset = screen.apply(.output(PaneOutput(stream: "s-a", seq: 10, reset: snapshot(seq: 10))))
        XCTAssertEqual(reset.map { Array($0.prefix(2)) }, [esc] + bytes("c"))
        XCTAssertFalse(screen.needsSnapshot)
        XCTAssertEqual(screen.seq, 10)
        XCTAssertEqual(screen.lastFeed, reset)
    }

    func testDropDimsAndKeepsTheFrame() {
        var screen = live("s-a")
        _ = screen.apply(output("s-a", 6, "six"))
        let frame = screen.lastFeed
        XCTAssertNil(screen.apply(.dimmed))
        XCTAssertEqual(screen.phase, .dimmed)
        XCTAssertEqual(screen.lastFeed, frame)
        XCTAssertEqual(screen.reach, "Can't reach desk · trying again")
        XCTAssertNil(screen.input([0x6c]), "a stale screen takes no keys")

        XCTAssertNil(screen.apply(.live))
        XCTAssertEqual(screen.phase, .live)
        XCTAssertNil(screen.reach)
    }

    /// A long session keeps its fresh screen and at most `keptOutput` after it: the output that
    /// passes the bound still draws, the kept bytes drop back to the fresh screen, and nothing
    /// more draws until the next one replaces it.
    func testKeptOutputIsCapped() {
        var screen = live("s-a")
        let frame = screen.lastFeed
        let half = String(repeating: "x", count: PaneScreen.keptOutput / 2)
        XCTAssertEqual(screen.apply(output("s-a", 6, half)), bytes(half))
        XCTAssertEqual(screen.apply(output("s-a", 7, half)), bytes(half))
        XCTAssertEqual(screen.lastFeed, frame + bytes(half + half), "up to the bound the output is kept")
        XCTAssertFalse(screen.needsSnapshot)

        XCTAssertEqual(screen.apply(output("s-a", 8, "past")), bytes("past"), "the output past the bound still draws")
        XCTAssertEqual(screen.lastFeed, frame, "only the fresh screen is kept")
        XCTAssertTrue(screen.needsSnapshot)
        XCTAssertNil(screen.apply(output("s-a", 9, "nine")), "nothing draws until a fresh screen")
        XCTAssertNil(screen.apply(.dimmed))
        XCTAssertEqual(screen.lastFeed, frame, "a dimmed screen keeps a whole frame")

        XCTAssertNil(screen.apply(.live))
        let reset = screen.apply(.output(PaneOutput(stream: "s-a", seq: 10, reset: snapshot(seq: 10, text: "fresh\n"))))
        XCTAssertEqual(screen.lastFeed, reset)
        XCTAssertFalse(screen.needsSnapshot)
        XCTAssertEqual(screen.apply(output("s-a", 11, "on")), bytes("on"))
        XCTAssertEqual(screen.lastFeed, (reset ?? []) + bytes("on"))
    }

    private func frame(_ snap: PaneSnapshot) -> [UInt8] {
        var screen = PaneScreen(name: "api", host: "desk")
        return screen.apply(.opened(PaneOpened(stream: "s-a", snapshot: snap))) ?? []
    }

    private func ends(_ frame: [UInt8], with tail: String) -> Bool {
        frame.count >= tail.utf8.count && Array(frame.suffix(tail.utf8.count)) == bytes(tail)
    }

    func testSnapshotSetsTheModes() {
        let cursor = "\u{1b}[2;3H"
        XCTAssertTrue(ends(frame(snapshot(cursorOn: false)), with: cursor + "\u{1b}[?25l"))
        XCTAssertTrue(ends(frame(snapshot(keypadCursor: true)), with: cursor + "\u{1b}[?1h"))
        XCTAssertTrue(ends(frame(snapshot(keypad: true)), with: cursor + "\u{1b}="))
        XCTAssertTrue(ends(frame(snapshot(scrollUpper: 2, scrollLower: 9)), with: cursor + "\u{1b}[3;10r" + cursor))
        XCTAssertTrue(ends(frame(snapshot()), with: "> " + cursor), "default modes and a full-screen region add nothing")
    }

    /// A full-screen agent that reads the mouse (Claude Code) has no scrollback: the snapshot turns
    /// its mouse modes on, so the match head and a swipe reach it as wheel events.
    func testSnapshotSetsTheMouseModes() {
        var snap = snapshot()
        snap.mouseAny = true
        snap.mouseSGR = true
        XCTAssertTrue(ends(frame(snap), with: "\u{1b}[2;3H\u{1b}[?1003h\u{1b}[?1006h"))
        snap = snapshot()
        snap.mouseStandard = true
        snap.mouseButton = true
        XCTAssertTrue(ends(frame(snap), with: "\u{1b}[2;3H\u{1b}[?1000h\u{1b}[?1002h"))
    }

    /// An older computer's snapshot has no mouse fields: it reads as no mouse.
    func testASnapshotWithNoMouseFieldsReadsNoMouse() throws {
        let json = Data(#"{"seq":1,"cols":40,"rows":10,"cursor_x":0,"cursor_y":0,"alt":true,"cursor_on":true,"keypad_cursor":false,"keypad":false,"scroll_upper":0,"scroll_lower":9,"text":""}"#.utf8)
        let snap = try JSONDecoder().decode(PaneSnapshot.self, from: json)
        XCTAssertFalse(snap.mouseStandard || snap.mouseButton || snap.mouseAny || snap.mouseSGR)
    }

    /// In the alternate screen, the history goes to the main screen's scrollback and the screen's
    /// rows to the alternate screen, from its top.
    func testAlternateScreenComesBeforeTheScreenLines() {
        let history = (1...3).map { "h\($0)" }
        let rows = (1...10).map { "r\($0)" }
        let text = (history + rows).joined(separator: "\n") + "\n"
        let got = frame(snapshot(alt: true, text: text))
        let want = [esc] + bytes("c") + bytes("h1\r\nh2\r\nh3\r\n") + [esc] + bytes("[?1049h") + [esc] + bytes("[H")
            + bytes(rows.joined(separator: "\r\n")) + [esc] + bytes("[2;3H")
        XCTAssertEqual(got, want)
    }

    func testGoneEndsAndRefusedSaysPair() {
        var gone = PaneScreen(name: "api", host: "desk")
        XCTAssertNil(gone.apply(.opened(PaneOpened(stream: "", code: PaneCode.gone))))
        XCTAssertEqual(gone.phase, .ended("api ended on desk"))

        var refused = PaneScreen(name: "api", host: "desk")
        _ = refused.apply(.opened(PaneOpened(stream: "", code: PaneCode.refused)))
        XCTAssertEqual(refused.phase, .refused("Can't open api on desk. Run matchblox pair on desk again."))

        var ended = live("s-a")
        XCTAssertNil(ended.apply(.ended(why: "gone")))
        XCTAssertEqual(ended.phase, .ended("api ended on desk"))
        XCTAssertNil(ended.input([0x6c]))
    }

    /// The desk never listed the session to this phone: its own words, never "ended".
    func testNotListedSaysSo() {
        var screen = PaneScreen(name: "api", host: "build-box")
        XCTAssertNil(screen.apply(.opened(PaneOpened(stream: "", code: PaneCode.notListed))))
        XCTAssertEqual(screen.phase, .refused("That session is not on this list"))
        XCTAssertNil(screen.input([0x6c]))
    }

    /// The desk lost build-box while the session shows: the last screen stays, dimmed, under the
    /// line, and takes no key; once the desk reaches build-box again it is live with no tap.
    func testADroppedMachineSaysReconnecting() {
        var screen = PaneScreen(name: "api", host: "build-box")
        _ = screen.apply(.opened(PaneOpened(stream: "s-a", snapshot: snapshot())))
        XCTAssertNil(screen.apply(.machineDropped))
        XCTAssertEqual(screen.phase, .dimmed)
        XCTAssertEqual(screen.reach, "build-box dropped — reconnecting")
        XCTAssertTrue(screen.reconnecting)
        XCTAssertNil(screen.input([0x6c]))

        XCTAssertNil(screen.apply(.machineBack))
        XCTAssertEqual(screen.phase, .live)
        XCTAssertNil(screen.reach)
        XCTAssertFalse(screen.reconnecting)
        XCTAssertNotNil(screen.input([0x6c]))

        var ended = PaneScreen(name: "api", host: "build-box")
        _ = ended.apply(.ended(why: PaneCode.gone))
        XCTAssertNil(ended.apply(.machineDropped))
        XCTAssertEqual(ended.phase, .ended("api ended on build-box"))
    }

    /// A relayed stream the desk ends for its machine (removed, blocked or lost past the grace)
    /// says the desk's words: the session itself did not end.
    func testAMachineTheDeskLostSaysWhy() {
        var screen = live("s-a")
        _ = screen.apply(.ended(why: "build-box is not reachable: the link ended"))
        XCTAssertEqual(screen.phase, .refused("build-box is not reachable: the link ended"))
        XCTAssertNil(screen.input([0x6c]))
    }

    func testEachCodeSaysItsLine() {
        let lines = [
            PaneCode.noTmux: "api runs outside tmux on desk. Run it inside tmux to open it here.",
            PaneCode.tmux: "Update tmux on desk to 3.2 or later to open sessions in Pocket",
            "matchblox": "Update matchblox on desk to open sessions in Pocket",
            "pocket": "Update Pocket to open sessions on desk",
            PaneCode.full: "Pocket holds 8 sessions on desk. An unused one closes within 30 s; then tap Try again.",
            "": "Can't open api on desk. Tap Try again.",
        ]
        for (code, line) in lines {
            var screen = PaneScreen(name: "api", host: "desk")
            _ = screen.apply(.refused(code: code))
            XCTAssertEqual(screen.phase, .refused(line), code)
        }
    }

    /// No refusal is a dead end: each line names what to do, and none sends the owner to a
    /// console the default mode never shows.
    func testEveryRefusalNamesItsFix() {
        let codes = [PaneCode.noTmux, PaneCode.tmux, PaneCode.refused, PaneCode.full, "matchblox", "pocket", "", "later"]
        var events = codes.map { PaneEvent.refused(code: $0) }
        let failures: [ConnectFailure] = [.hostKeyChanged, .refused, .unreachable, .closed("eof")]
        events += failures.map { .stopped(line: Opening.feedStopLine($0, host: "desk")) }
        events += [.stopped(line: Opening.faceIDLine), .stopped(line: Opening.keyLockedLine(host: "desk"))]
        for event in events {
            var screen = PaneScreen(name: "api", host: "desk")
            _ = screen.apply(event)
            guard case .refused(let line) = screen.phase else {
                XCTFail("\(event) did not refuse: \(screen.phase)")
                continue
            }
            XCTAssertTrue(["Try again", "Update", "Run"].contains { line.contains($0) }, line)
            XCTAssertFalse(line.localizedCaseInsensitiveContains("console"), line)
        }
    }

    /// A host with no link on this phone can't be dialled: the line names pairing, never Try again.
    func testANotPairedHostSaysToPairAndOffersNoTryAgain() {
        var screen = PaneScreen(name: "api", host: "desk")
        _ = screen.apply(.stopped(line: PaneScreen.notPairedLine(host: "desk")))
        XCTAssertEqual(screen.phase, .refused("desk is not paired on this phone. Pair it from home."))
    }

    func testAnErrWithNoCodeSaysTheHostsWords() {
        var screen = PaneScreen(name: "api", host: "desk")
        _ = screen.apply(.opened(PaneOpened(stream: "", err: "tmux timed out")))
        XCTAssertEqual(screen.phase, .refused("Can't open api on desk: tmux timed out. Tap Try again."))
    }

    /// A session opened from a link has no name until the feed gives it: its lines read well
    /// without one, and a line written after the name came names it.
    func testASessionWithNoNameYetReadsWell() {
        var screen = PaneScreen(name: "", host: "desk")
        XCTAssertEqual(screen.openingLine, "Opening a session on desk…")
        var gone = screen
        _ = gone.apply(.refused(code: PaneCode.gone))
        guard case .ended(let goneLine) = gone.phase else { return XCTFail("not ended: \(gone.phase)") }
        XCTAssertEqual(goneLine, "A session ended on desk")
        for line in [screen.openingLine, goneLine] {
            XCTAssertFalse(line.contains("  ") || line.hasPrefix(" "), line)
        }

        screen.name = "api"
        XCTAssertEqual(screen.openingLine, "Opening api on desk…")
        _ = screen.apply(.refused(code: PaneCode.gone))
        XCTAssertEqual(screen.phase, .ended("api ended on desk"))
    }
}
