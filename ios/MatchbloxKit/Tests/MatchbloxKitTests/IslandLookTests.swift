import CryptoKit
import XCTest
@testable import MatchbloxKit
import struct MatchbloxKit.Host

final class IslandLookTests: XCTestCase {
    let utc = TimeZone(identifier: "UTC")!
    let names = IslandNames(sessions: [3: "api"], accounts: [1: "Max"])

    func fixture() throws -> IslandState { try PushFixture.load("content-state") }

    func top(_ state: String, pct: Int = 45, out: Date? = nil) -> IslandState.Top {
        IslandState.Top(n: 3, state: state, pct: pct, out: out)
    }

    func testEachStateHasItsWordsAndMatch() {
        let out = Date(timeIntervalSince1970: 1_792_600_800)  // 2026-10-21 16:40 UTC
        XCTAssertEqual(IslandLook.word(top("burns"), zone: utc), "✦ burns")
        XCTAssertEqual(IslandLook.word(top("waits"), zone: utc), "╿ waits")
        XCTAssertEqual(IslandLook.word(top("done"), zone: utc), "╿ done")
        XCTAssertEqual(IslandLook.word(top("out", out: out), zone: utc), "out until 16:40")
        XCTAssertEqual(IslandLook.word(nil, zone: utc), "")
        XCTAssertEqual(IslandLook.compact(top("burns"), names: names), "api")
        XCTAssertEqual(IslandLook.compact(top("out", out: out), names: names, zone: utc), "out 16:40")
        XCTAssertEqual(IslandLook.compact(nil, names: names), "quiet")
        XCTAssertEqual(IslandLook.match(top("burns", pct: 62)), .init(state: .burns, front: 0.62))
        XCTAssertEqual(IslandLook.match(top("burns", pct: 0)), .init(state: .burns, front: 0.03))
        XCTAssertEqual(IslandLook.match(top("done", pct: 40)).front, 1)
        XCTAssertEqual(IslandLook.match(top("sleeps")).state, .quiet)
        XCTAssertEqual(IslandLook.match(nil).state, .quiet)
    }

    // MARK: what needs you (2026-11-27)

    func needing(_ need: Int, _ kinds: [String]) -> IslandState {
        var s = IslandState(host: "f10f7812", burn: 1, wait: 0, top: top("waits"), accounts: [], stoker: false)
        s.need = need
        s.needs = kinds.enumerated().map { IslandState.Need(n: $0.offset + 3, kind: $0.element) }
        return s
    }

    func testWhatNeedsYouIsWorded() {
        XCTAssertEqual(IslandLook.ask("command"), "asks to run a command")
        XCTAssertEqual(IslandLook.ask("question"), "asks you a question")
        XCTAssertEqual(IslandLook.ask("done"), "finished its turn")
    }

    func testTheCompactNamesOneAndCountsMore() {
        XCTAssertEqual(IslandLook.attention(needing(1, ["question"]), names: names), "api")
        XCTAssertEqual(IslandLook.attention(needing(4, ["question", "command", "done"]), names: names), "╿ 4")
        XCTAssertNil(IslandLook.attention(needing(0, []), names: names))
    }

    func testThreeRowsThenMore() {
        let r = IslandLook.rows(needing(4, ["question", "command", "done"]), names: names)
        XCTAssertEqual(r.rows.map(\.name), ["api", "session 4", "session 5"])
        XCTAssertEqual(r.rows.map(\.ask), ["asks you a question", "asks to run a command", "finished its turn"])
        XCTAssertEqual(r.more, "+ 1 more")
        XCTAssertNil(IslandLook.rows(needing(2, ["done", "done"]), names: names).more)
    }

    func testTheLimitsLineLeavesOutIdleAndSpent() {
        var s = needing(0, [])
        var spent = WindowUse(name: "mo", pct: 100)
        spent.spent = true
        s.accounts = [
            AccountUse(n: 1, windows: [WindowUse(name: "5h", pct: 62), WindowUse(name: "wk", pct: 30)], lasts: true),
            AccountUse(n: 2, windows: [spent], lasts: true),
            AccountUse(n: 3, windows: [WindowUse(name: "wk", pct: 90)], lasts: true, idle: true),
        ]
        XCTAssertEqual(IslandLook.limitsLine(s), "5h 62%")
        s.accounts[0].idle = true
        XCTAssertNil(IslandLook.limitsLine(s))
    }

    func testAnOldStateHasNoNeeds() throws {
        let old = #"{"host":"f10f7812","burn":0,"wait":0,"accounts":[],"stoker":false}"#
        let s = try JSONDecoder().decode(IslandState.self, from: Data(old.utf8))
        XCTAssertEqual(s.need, 0)
        XCTAssertEqual(s.needs, [])
    }

    func testTheLockScreenHasNoPercentButTheExpandedHas() {
        XCTAssertNil(IslandLook.who(top("burns", pct: 62), names: names).detail)
        XCTAssertEqual(IslandLook.expandedWho(top("burns", pct: 62), names: names).detail, "62%")
        XCTAssertEqual(IslandLook.who(top("waits"), names: names).detail, "waits for you")
        XCTAssertEqual(IslandLook.who(nil, names: names).name, "All quiet")
    }

    func testAnUnknownNumberShowsItsNumber() {
        let t = IslandState.Top(n: 12, state: "waits", pct: 0)
        XCTAssertEqual(IslandLook.who(t, names: names).name, "session 12")
        XCTAssertEqual(names.account(3), "account 3")
    }

    func testTheStateGoesStaleWhenTheBreakThroughEnds() throws {
        let s = try fixture()  // wait_at 15:00
        let at = try XCTUnwrap(s.waitAt)
        XCTAssertEqual(IslandLook.staleDate(s, now: at.addingTimeInterval(10)), at.addingTimeInterval(60))
        XCTAssertNil(IslandLook.staleDate(s, now: at.addingTimeInterval(60)))
        var none = s
        none.waitAt = nil
        XCTAssertNil(IslandLook.staleDate(none, now: at))
    }

    func testAWaitingSessionIsAnswered() {
        XCTAssertEqual(IslandLook.button(top("waits")), "Answer")
        XCTAssertEqual(IslandLook.button(top("burns")), "Open")
        XCTAssertEqual(IslandLook.button(nil), "Open")
    }

    /// The link opens the top session by its id, and Needs you when nothing is on top.
    func testTheLinkOpensTheTopSession() throws {
        let s = try fixture()
        XCTAssertEqual(IslandLook.link(s)?.absoluteString, "matchblox://open?host=f10f7812&id=11a43da8125d")
        var none = s
        none.top = nil
        XCTAssertEqual(IslandLook.link(none)?.absoluteString, "matchblox://open?host=f10f7812")
    }

    /// The island's top on another machine: the tap names it through the desk, and an asking top
    /// opens its answer sheet; one that asks nothing opens the session.
    func testIslandLinkOpensTheTopRowOnItsMachine() throws {
        var s = try fixture()
        s.top?.host = "build-box"
        s.top?.asks = true
        let url = try XCTUnwrap(IslandLook.link(s))
        XCTAssertEqual(url.absoluteString, "matchblox://open?host=f10f7812&id=11a43da8125d&machine=build-box&ask=1")
        let link = try XCTUnwrap(OpenLink(url: url))
        XCTAssertEqual(link.machine, "build-box")
        XCTAssertTrue(link.ask)
        let desk = Host(label: "desk", address: "desk.local", port: 22, user: "dev",
                        fingerprint: "SHA256:8Q94EgAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")
        XCTAssertEqual(Router.target(of: link, hosts: [desk]),
                       SessionTarget(host: desk, id: "11a43da8125d", name: "", machine: "build-box"))
        var onBox = PhoneSession(id: "11a43da8125d", pane: "%3", name: "question", host: "build-box", word: "idle")
        XCTAssertTrue(link.names(onBox))
        onBox.host = "laptop"
        XCTAssertFalse(link.names(onBox), "the same id on another machine is another session")

        s.top?.asks = false
        XCTAssertEqual(IslandLook.link(s)?.absoluteString, "matchblox://open?host=f10f7812&id=11a43da8125d&machine=build-box")
        s.top?.host = ""
        XCTAssertEqual(IslandLook.link(s)?.absoluteString, "matchblox://open?host=f10f7812&id=11a43da8125d")
    }

    /// A face that shows nothing (a host not followed) opens nothing on a tap.
    func testNothingShownLinksNowhere() throws {
        let s = try fixture()
        XCTAssertNil(IslandLook.link(s, face: .nothing))
        XCTAssertEqual(IslandLook.link(s, face: .sessions), IslandLook.link(s))
        XCTAssertEqual(IslandLook.link(s, face: .usage), IslandLook.link(s))
    }

    func testTheUsageCompactShowsTheTightestAndTheWait() throws {
        var s = try fixture()
        let c = try XCTUnwrap(IslandLook.usageCompact(s))
        XCTAssertTrue(c.waits)
        XCTAssertEqual(c.text, "5h 93%")
        XCTAssertTrue(IslandLook.anythingOn(s))
        s.wait = 0
        s.top = nil
        XCTAssertEqual(IslandLook.usageCompact(s)?.waits, false)
        XCTAssertFalse(IslandLook.anythingOn(s))
        s.accounts = []
        XCTAssertNil(IslandLook.usageCompact(s))
    }

    func testBarsHaveEightCells() {
        XCTAssertEqual(IslandLook.cells(0).filled, 0)
        XCTAssertEqual(IslandLook.cells(61).filled, 5)
        XCTAssertEqual(IslandLook.cells(92).filled, 7)
        XCTAssertEqual(IslandLook.cells(100).filled, 8)
        XCTAssertEqual(IslandLook.cells(140).empty, 0)
    }

    /// A month is not a week: its line names the reset.
    func testAMonthNamesItsResetNotTheWeek() {
        let now = Date(timeIntervalSince1970: 1_795_651_200)  // 2026-11-26 00:00 UTC
        let resets = Date(timeIntervalSince1970: 1_797_544_786)  // 2026-12-17 21:59 UTC
        let a = AccountUse(n: 2, windows: [WindowUse(name: "mo", pct: 100, resets: resets)], lasts: true)
        XCTAssertEqual(IslandLook.forecast(a, now: now, zone: utc)?.text, "resets Dec 17")
        XCTAssertEqual(IslandLook.forecast(a, now: now, zone: utc)?.out, false)
    }

    func testForecastAndResets() throws {
        let s = try fixture()
        let now = Date(timeIntervalSince1970: 1_792_594_800)  // 2026-10-21 15:00 UTC
        XCTAssertEqual(IslandLook.forecast(s.accounts[0], now: now, zone: utc)?.text, "lasts the week")
        let out = try XCTUnwrap(IslandLook.forecast(s.accounts[1], now: now, zone: utc))
        XCTAssertEqual(out.text, "out ~16:15")
        XCTAssertTrue(out.out)
        XCTAssertEqual(IslandLook.resets(s.accounts[0].windows[0], now: now, zone: utc), "17:00")
        XCTAssertEqual(IslandLook.resets(s.accounts[0].windows[1], now: now, zone: utc), "Mon 09:00")
    }

    /// The lock screen shows up to 4 accounts, one line each from 3 on; the expanded island 2.
    func testTheLockScreenShowsUpToFourAccounts() throws {
        var s = try fixture()
        XCTAssertEqual(IslandLook.shown(s, expanded: false).count, 2)
        XCTAssertFalse(IslandLook.oneLine(s))
        s.accounts = (1...5).map { AccountUse(n: $0, windows: s.accounts[1].windows, lasts: false) }
        XCTAssertEqual(IslandLook.shown(s, expanded: false).map(\.n), [1, 2, 3, 4])
        XCTAssertEqual(IslandLook.shown(s, expanded: true).map(\.n), [1, 2])
        XCTAssertTrue(IslandLook.oneLine(s))
        XCTAssertEqual(IslandLook.fullest(s.accounts[0]), s.accounts[1].windows.max { $0.pct < $1.pct })
    }

    func testTheFollowedHostIsComparedByItsEightCharacters() throws {
        let pairs = try JSONDecoder().decode([[String: String]].self, from: PushFixture.data("host8"))
        for p in pairs {
            XCTAssertEqual(IslandShelf.followed(IslandPrefs(choice: .host(p["fingerprint"]!))), p["host8"])
        }
        XCTAssertNil(IslandShelf.followed(IslandPrefs(choice: FollowChoice.none)))
    }

    // MARK: the buzz

    struct Vector: Decodable {
        let privateKey: Data
        let plain: String
        let sealed: Data
        enum CodingKeys: String, CodingKey { case privateKey = "private_key", plain, sealed }
    }

    func testTheBuzzPayloadParses() throws {
        let raw = try PushFixture.data("buzz")
        let userInfo: [AnyHashable: Any] = ["aps": ["mutable-content": 1], "buzz": try JSONSerialization.jsonObject(with: raw)]
        let e = try XCTUnwrap(BuzzPayload.event(userInfo))
        XCTAssertEqual(e.host, "f10f7812")
        XCTAssertEqual(e.n, 3)
        XCTAssertEqual(e.sealed.count, 32)
        XCTAssertNil(BuzzPayload.event(["aps": [:]]))
        XCTAssertNil(BuzzPayload.event(["buzz": ["host": "f10f7812", "n": 3, "sealed": "not base64!"]]))
    }

    func testTheSealedBuzzOpensToItsLineAndLink() throws {
        let v: Vector = try PushFixture.load("seal-vector")
        let key = try Curve25519.KeyAgreement.PrivateKey(rawRepresentation: v.privateKey)
        let userInfo: [AnyHashable: Any] = ["buzz": ["host": "f10f7812", "n": 3, "sealed": v.sealed.base64EncodedString()]]
        let got = try XCTUnwrap(BuzzPayload.open(userInfo) { try openBuzz($0, key: key) })
        XCTAssertEqual(got.body, v.plain)
        XCTAssertEqual(got.link.absoluteString, "matchblox://open?host=f10f7812")
    }

    func testALockedPhoneShowsThePlaceholderNotTheLine() {
        XCTAssertEqual(BuzzPayload.category, "buzz")
        XCTAssertEqual(BuzzPayload.hiddenBody, "An agent needs you")
    }

    func testABuzzThatDoesNotOpenKeepsThePlaceholder() throws {
        let v: Vector = try PushFixture.load("seal-vector")
        let other = Curve25519.KeyAgreement.PrivateKey()
        let userInfo: [AnyHashable: Any] = ["buzz": ["host": "f10f7812", "n": 3, "sealed": v.sealed.base64EncodedString()]]
        XCTAssertNil(BuzzPayload.open(userInfo) { try openBuzz($0, key: other) })
        let badHost: [AnyHashable: Any] = ["buzz": ["host": "XYZ", "n": 3, "sealed": v.sealed.base64EncodedString()]]
        let key = try Curve25519.KeyAgreement.PrivateKey(rawRepresentation: v.privateKey)
        XCTAssertNil(BuzzPayload.open(badHost) { try openBuzz($0, key: key) })
    }

    /// The match is lit while a session lives (owner, 2026-11-27): out only when a limit
    /// stops it or no session runs.
    func testTheMatchIsLitWhileASessionLives() {
        XCTAssertEqual(IslandLook.state(top("idle")), .idle)
        for s in ["burns", "waits", "done", "idle"] { XCTAssertTrue(IslandLook.lit(IslandLook.state(top(s))), s) }
        XCTAssertFalse(IslandLook.lit(IslandLook.state(top("out"))))
        XCTAssertFalse(IslandLook.lit(IslandLook.state(nil)))
        // Nothing needs you: no name on the compact (that is the sign of one need),
        // "idle" said once on the lock screen, and a tap opens the console (review).
        XCTAssertEqual(IslandLook.word(top("idle")), "")
        XCTAssertEqual(IslandLook.compact(top("idle"), names: names), "")
        let s = IslandState(host: "f10f7812", burn: 0, wait: 0, top: top("idle"), accounts: [], stoker: false)
        XCTAssertEqual(IslandLook.link(s)?.absoluteString, "matchblox://open?host=f10f7812")
        XCTAssertEqual(IslandLook.who(top("idle"), names: names).name, "api")
        XCTAssertEqual(IslandLook.who(top("idle"), names: names).detail, "idle")
    }
}
