import CryptoKit
import XCTest
@testable import MatchbloxKit
import struct MatchbloxKit.Host

final class IslandLookTests: XCTestCase {
    let utc = TimeZone(identifier: "UTC")!
    let names = IslandNames(sessions: [3: "api"], accounts: [1: "Max"], machines: ["0badc0de": "build-box"])

    func fixture() throws -> IslandState { try PushFixture.load("content-state") }

    func top(_ state: String, pct: Int = 45, out: Date? = nil) -> IslandState.Top {
        IslandState.Top(n: 3, state: state, pct: pct, out: out)
    }

    func state(_ dots: String, wait: Int = 0, burn: Int = 0, top: IslandState.Top? = nil, more: Int = 0) -> IslandState {
        var s = IslandState(host: "f10f7812", burn: burn, wait: wait, top: top, accounts: [], stoker: false)
        s.dots = dots
        s.more = more
        return s
    }

    // MARK: the dots (owner, 2026-12-05)

    func testEachLetterIsADotAndAnUnknownOneIsIdle() {
        XCTAssertEqual(IslandLook.dots(state("wbidoz")), [.waits, .works, .idle, .done, .out, .idle])
    }

    /// An older desk sends no dots: its counts give them, the waits first.
    func testAnOldDeskDotsItsCounts() throws {
        let old = #"{"host":"f10f7812","burn":2,"wait":1,"accounts":[],"stoker":false}"#
        let s = try JSONDecoder().decode(IslandState.self, from: Data(old.utf8))
        XCTAssertEqual(s.dots, "")
        XCTAssertEqual(s.more, 0)
        XCTAssertNil(s.back)
        XCTAssertEqual(IslandLook.dots(s), [.waits, .works, .works])
    }

    func testTheDotsRoundTrip() throws {
        var s = state("wwbi", more: 3)
        s.back = Date(timeIntervalSince1970: 1_792_600_800)
        let again = try JSONDecoder().decode(IslandState.self, from: JSONEncoder().encode(s))
        XCTAssertEqual(again, s)
        let go = #"{"host":"f10f7812","burn":0,"wait":0,"accounts":[],"stoker":false,"dots":"oo","back":"2026-10-21T16:40:00Z"}"#
        let read = try JSONDecoder().decode(IslandState.self, from: Data(go.utf8))
        XCTAssertEqual(read.dots, "oo")
        XCTAssertEqual(read.back, Date(timeIntervalSince1970: 1_792_600_800))
    }

    /// The compact shows ten in the desk's order, every wait among them, and the rest as `+N`
    /// with the sessions past the desk's 24.
    func testTheCompactShowsTenWithEveryWaitAndCountsTheRest() {
        let few = IslandLook.dotsShown(state("wbid"), max: IslandLook.compactDots)
        XCTAssertEqual(few.dots, [.waits, .works, .idle, .done])
        XCTAssertEqual(few.more, 0)
        XCTAssertNil(IslandLook.moreText(few.more))

        let many = IslandLook.dotsShown(state(String(repeating: "b", count: 12) + "w" + "ii", more: 2), max: 10)
        XCTAssertEqual(many.dots.count, 10)
        XCTAssertEqual(many.dots.last, .waits, "the wait is shown, in its place")
        XCTAssertEqual(Array(many.dots.prefix(9)), Array(repeating: .works, count: 9))
        XCTAssertEqual(many.more, 7)
        XCTAssertEqual(IslandLook.moreText(many.more), "+7")

        let waits = IslandLook.dotsShown(state(String(repeating: "w", count: 12)), max: 10)
        XCTAssertEqual(waits.dots, Array(repeating: .waits, count: 10))
        XCTAssertEqual(waits.more, 2)
    }

    /// The compact fills from the camera outward: two dots a column, the first column nearest it.
    func testTheCompactFillsFromTheCameraOutward() {
        let slots = (0..<10).map { IslandLook.compactSlot($0) }
        XCTAssertEqual(slots.map { $0.column }, [0, 0, 1, 1, 2, 2, 3, 3, 4, 4])
        XCTAssertEqual(slots.map { $0.row }, [0, 1, 0, 1, 0, 1, 0, 1, 0, 1])
    }

    /// The slots go by rank (#621): waits, then works, then done, then idle, in the desk's order.
    /// Go's TestIslandDotsFillByRank pins the same input.
    func testTheSlotsGoByRank() {
        let shown = IslandLook.dotsShown(state("wiidbiwdibbiiwidbbbi"), max: 10)
        XCTAssertEqual(String(shown.dots.map(\.rawValue)), "wdbwbbwbbb")
        XCTAssertEqual(shown.more, 10)
    }

    /// One line, edge to edge (#701): every dot that fits the width, then room for `+N`.
    func testOneLineHoldsWhatFitsItsWidth() {
        func fit(_ count: Int, left: Int = 0, width: Double, size: Double) -> Int {
            IslandLook.lineFit(count: count, left: left, width: width, size: size, gap: size * 0.45, charWidth: 7.2)
        }
        XCTAssertEqual(fit(40, width: 343, size: 9), 24, "a 375 pt lock screen")
        XCTAssertEqual(fit(20, width: 150, size: 7), 12, "the Watch's Smart Stack")
        XCTAssertEqual(fit(5, width: 150, size: 7), 5, "few sessions: all of them")
        XCTAssertEqual(fit(5, left: 3, width: 150, size: 7), 5, "room for +3 beside them")
        XCTAssertEqual(fit(66, left: 9, width: 343, size: 9), 24)
        XCTAssertEqual(fit(0, width: 343, size: 9), 0)
        XCTAssertEqual(fit(3, width: 0, size: 9), 0)
    }

    // MARK: the limit bars (owner, 2026-12-10: approach B)

    /// Friday 2026-12-11, 12:00 UTC.
    let noon = Date(timeIntervalSince1970: 1_796_990_400)

    func account(_ n: Int, _ pct: Int, idle: Bool = false, name: String = "5h", resets: Date? = nil) -> AccountUse {
        AccountUse(n: n, windows: [WindowUse(name: name, pct: pct, resets: resets), WindowUse(name: "wk", pct: 95)], lasts: true, idle: idle)
    }

    func testEachSubscriptionWithAFiveHourWindowHasABar() {
        var s = state("bi", burn: 1)
        s.accounts = [account(1, 72, resets: noon), account(2, 40, name: "mo"), account(3, 91)]
        XCTAssertEqual(IslandLook.limitBars(s), [.init(account: 1, pct: 72, resets: noon, hot: false),
                                                 .init(account: 3, pct: 91, resets: nil, hot: true)])
        s.accounts = []
        XCTAssertEqual(IslandLook.limitBars(s), [], "no window: no bar")
    }

    func testABarAtNinetyIsRedAndASpentOneIsFull() {
        var s = state("b", burn: 1)
        var spent = WindowUse(name: "5h", pct: 100)
        spent.spent = true
        s.accounts = [account(1, 89), account(2, 90), AccountUse(n: 3, windows: [spent], lasts: false)]
        XCTAssertEqual(IslandLook.limitBars(s).map(\.hot), [false, true, true])
        XCTAssertEqual(IslandLook.limitBars(s).last?.pct, 100)
    }

    func testTheBarSaysItsNamePercentAndReset() {
        let b = IslandLook.LimitBar(account: 1, pct: 72, resets: noon.addingTimeInterval(5 * 3600 + 40 * 60), hot: false)
        XCTAssertEqual(IslandLook.barText(b, names: names, now: noon, zone: utc), "Max 72% · 17:40")
        let late = IslandLook.LimitBar(account: 1, pct: 72, resets: noon.addingTimeInterval(13 * 3600 + 10 * 60), hot: false)
        XCTAssertEqual(IslandLook.barText(late, names: names, now: noon, zone: utc), "Max 72% · Sat 01:10")
        XCTAssertEqual(IslandLook.barText(.init(account: 9, pct: 5, resets: nil, hot: false), names: names, now: noon, zone: utc), "account 9 5%")
    }

    func testTheExpandedIslandShowsTwoBarsThenMore() {
        var s = state("b", burn: 1)
        s.accounts = [account(1, 10), account(2, 20), account(3, 30)]
        let shown = IslandLook.barsShown(s, max: IslandLook.barsExpanded)
        XCTAssertEqual(shown.bars.map(\.account), [1, 2])
        XCTAssertEqual(shown.more, 1)
        XCTAssertEqual(IslandLook.barsShown(s, max: IslandLook.barsSmall).more, 2)
    }

    func testTheGlanceCountsTheDesksCap() {
        let s = state(String(repeating: "b", count: 66), more: 9)
        XCTAssertEqual(IslandLook.dotsShown(s, max: IslandLook.glanceDots).more, 9, "the desk's cap shows as +9")
    }

    /// The lock screen fits 160 pt: two bars a line, and one line who needs you less for each
    /// line of bars.
    func testTheLockScreenTradesLinesForBars() {
        var s = state("wwwb", burn: 1)
        s.needs = (1...3).map { IslandState.Need(n: $0, kind: "command") }
        XCTAssertEqual(IslandLook.lockLines(s, names: names).count, 3, "no bars: three lines")
        s.accounts = [account(1, 10)]
        XCTAssertEqual(IslandLook.lockBarLines(s), 1)
        XCTAssertEqual(IslandLook.lockLines(s, names: names).count, 2)
        s.accounts = [account(1, 10), account(2, 20), account(3, 30)]
        XCTAssertEqual(IslandLook.lockBarLines(s), 2)
        XCTAssertEqual(IslandLook.lockLines(s, names: names).count, 1)
    }

    func testRedAndYellowGlowAndTheRestAreFlat() {
        XCTAssertEqual(IslandLook.glow(.waits), 0.60)
        XCTAssertEqual(IslandLook.glow(.works), 0.48)
        for d in [IslandLook.Dot.idle, .done, .out] { XCTAssertNil(IslandLook.glow(d)) }
    }

    func testALimitStopsTheAgentsOnlyWhenNoneWorks() {
        var stopped = state("oowi")
        stopped.accounts = [account(1, 100, idle: true), account(2, 20, idle: true)]
        XCTAssertTrue(IslandLook.stopped(stopped))
        XCTAssertFalse(IslandLook.stopped(state("ob", burn: 1)), "work still runs")
    }

    func testALimitSaysWhenTheAgentsComeBack() {
        let at = Date(timeIntervalSince1970: 1_792_600_800)  // 16:40 UTC
        var s = state("oo")
        s.back = at
        XCTAssertEqual(IslandLook.back(s, zone: utc), "Back at 16:40")
        XCTAssertEqual(IslandLook.beside(s, zone: utc), .back("16:40"))
        s.back = nil
        s.accounts = [account(1, 100, idle: true, resets: at.addingTimeInterval(600))]
        XCTAssertEqual(IslandLook.back(s, zone: utc), "Back at 16:50", "the window the limit filled resets")
        s.accounts = []
        XCTAssertEqual(IslandLook.back(s, zone: utc), "Back soon")
    }

    // MARK: beside the camera

    func testBesideTheCameraWaitsThenWorkThenTheReturn() {
        XCTAssertEqual(IslandLook.beside(state("wwbo", wait: 2, burn: 1)), .waits(2))
        XCTAssertEqual(IslandLook.beside(state("wwbo", wait: 2, burn: 1))?.text, "╿ 2")
        XCTAssertEqual(IslandLook.beside(state("bbid", burn: 2)), .works(2))
        XCTAssertEqual(IslandLook.beside(state("bbid", burn: 2))?.text, "✦ 2")
        XCTAssertNil(IslandLook.beside(state("iid")))
        XCTAssertEqual(IslandLook.beside(state("", wait: 1)), .waits(1), "an older desk's count")
    }

    // MARK: who needs you

    func testWhatNeedsYouIsWorded() {
        XCTAssertEqual(IslandLook.ask("command"), "asks to run a command")
        XCTAssertEqual(IslandLook.ask("question"), "asks you a question")
        XCTAssertEqual(IslandLook.ask("review"), "waits for your review")
        XCTAssertEqual(IslandLook.ask("done"), "finished its turn")
    }

    /// The expanded island names the next session that needs the owner, its machine when it is
    /// not the desk's own, what it asks and `Answer`; a finished turn opens.
    func testTheExpandedIslandNamesTheNextSessionAndItsMachine() {
        var t = top("waits")
        t.host = "0badc0de"
        t.asks = true
        var s = state("wb", wait: 1, burn: 1, top: t)
        s.needs = [.init(n: 3, kind: "question", host: "0badc0de")]
        XCTAssertEqual(IslandLook.next(s, names: names), .init(name: "api", machine: "build-box", detail: "asks you a question", button: "Answer"))
        s.top = top("done")
        s.needs = [.init(n: 3, kind: "done")]
        XCTAssertEqual(IslandLook.next(s, names: names), .init(name: "api", detail: "finished its turn", button: "Open"))
    }

    func testTheExpandedIslandSaysWorkLimitOrQuiet() {
        XCTAssertEqual(IslandLook.next(state("bbb", burn: 3, top: top("burns")), names: names), .init(name: "api and 2 more", button: "Open"))
        XCTAssertEqual(IslandLook.next(state("b", burn: 1, top: top("burns")), names: names).name, "api")
        var stopped = state("oo", top: top("out"))
        stopped.back = Date(timeIntervalSince1970: 1_792_600_800)
        XCTAssertEqual(IslandLook.next(stopped, names: names, zone: utc), .init(name: "Back at 16:40"))
        XCTAssertEqual(IslandLook.next(state("ii", top: top("idle")), names: names), .init(name: "All quiet"))
        XCTAssertEqual(IslandLook.next(state(""), names: names), .init(name: "All quiet"))
    }

    /// The lock screen: up to three sessions that need the owner, each on its machine; else one line.
    func testTheLockScreenListsThreeThatNeedYouElseOneLine() {
        var s = state("wwwwb", wait: 4, burn: 1, top: top("waits"))
        s.need = 4
        s.needs = [.init(n: 3, kind: "question"), .init(n: 4, kind: "command", host: "0badc0de"), .init(n: 5, kind: "done")]
        XCTAssertEqual(IslandLook.lockLines(s, names: names), [
            .init(name: "api", detail: "asks you a question"),
            .init(name: "session 4", machine: "build-box", detail: "asks to run a command"),
            .init(name: "session 5", detail: "finished its turn"),
        ])
        XCTAssertEqual(IslandLook.lockLines(state("bbb", burn: 3, top: top("burns")), names: names), [.init(name: "api and 2 more work")])
        XCTAssertEqual(IslandLook.lockLines(state("b", burn: 1, top: top("burns")), names: names), [.init(name: "api works")])
        XCTAssertEqual(IslandLook.lockLines(state("i"), names: names), [.init(name: "All quiet")])
        XCTAssertEqual(IslandLook.smallLine(s, names: names), .init(name: "api", detail: "asks you a question"))
    }

    /// The desk names another machine by its tag, never by name: the phone maps the tag back
    /// from the names the desk sent. A tag it does not know shows no machine, never the tag.
    func testAMachineTagShowsItsNameAndAnUnknownOneShowsNothing() {
        XCTAssertEqual(names.machine("0badc0de"), "build-box")
        XCTAssertNil(names.machine("12345678"))
        XCTAssertNil(names.machine(""))
        var s = state("w", wait: 1, top: top("waits"))
        s.top?.host = "12345678"
        s.top?.id = "11a43da8125d"
        s.needs = [.init(n: 3, kind: "question", host: "12345678")]
        XCTAssertEqual(IslandLook.next(s, names: names), .init(name: "api", detail: "asks you a question", button: "Open"))
        XCTAssertEqual(IslandLook.lockLines(s, names: names), [.init(name: "api", detail: "asks you a question")])
        let url = IslandLook.link(s, names: names)?.absoluteString ?? ""
        XCTAssertEqual(url, "matchblox://open?host=f10f7812", "an unknown machine opens Needs you, not a session on the desk")
        XCTAssertFalse(url.contains("12345678"))
    }

    /// The names the desk sends on registering carry the machines by tag; an older desk sends none.
    func testTheRegisterReplyCarriesTheMachines() throws {
        let reply = try JSONDecoder().decode(RegisterReply.self, from: Data(#"{"ok":true,"sessions":{},"accounts":{},"machines":{"0badc0de":"build-box"}}"#.utf8))
        XCTAssertEqual(reply.machines, ["0badc0de": "build-box"])
        let old = try JSONDecoder().decode(RegisterReply.self, from: Data(#"{"ok":true,"sessions":{},"accounts":{}}"#.utf8))
        XCTAssertEqual(old.machines, [:])
        let kept = try JSONDecoder().decode(IslandNames.self, from: JSONEncoder().encode(names))
        XCTAssertEqual(kept, names)
        let older = try JSONDecoder().decode(IslandNames.self, from: Data(#"{"sessions":{},"accounts":{}}"#.utf8))
        XCTAssertEqual(older.machines, [:])
    }

    func testAnOldStateHasNoNeeds() throws {
        let old = #"{"host":"f10f7812","burn":0,"wait":0,"accounts":[],"stoker":false}"#
        let s = try JSONDecoder().decode(IslandState.self, from: Data(old.utf8))
        XCTAssertEqual(s.need, 0)
        XCTAssertEqual(s.needs, [])
    }

    func testAnUnknownNumberShowsItsNumber() {
        XCTAssertEqual(IslandLook.next(state("w", wait: 1, top: IslandState.Top(n: 12, state: "waits", pct: 0)), names: names).name, "session 12")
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
        s.top?.host = "0badc0de"
        s.top?.asks = true
        let url = try XCTUnwrap(IslandLook.link(s, names: names))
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
        XCTAssertEqual(IslandLook.link(s, names: names)?.absoluteString, "matchblox://open?host=f10f7812&id=11a43da8125d&machine=build-box")
        s.top?.host = ""
        XCTAssertEqual(IslandLook.link(s, names: names)?.absoluteString, "matchblox://open?host=f10f7812&id=11a43da8125d")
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
        s.wait = 0
        s.top = nil
        XCTAssertEqual(IslandLook.usageCompact(s)?.waits, false)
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

    /// The tray's match is lit while it burns: out only when it went out or nothing runs. An idle
    /// top needs nothing: a tap opens Needs you.
    func testTheMatchIsLitWhileASessionLives() {
        XCTAssertEqual(IslandLook.state(top("idle")), .idle)
        for s in ["burns", "waits", "done", "idle"] { XCTAssertTrue(IslandLook.lit(IslandLook.state(top(s))), s) }
        XCTAssertFalse(IslandLook.lit(IslandLook.state(top("out"))))
        XCTAssertFalse(IslandLook.lit(IslandLook.state(nil)))
        let s = IslandState(host: "f10f7812", burn: 0, wait: 0, top: top("idle"), accounts: [], stoker: false)
        XCTAssertEqual(IslandLook.link(s)?.absoluteString, "matchblox://open?host=f10f7812")
    }

    /// The loading screen's dots are the rows' dots as the desk names them, in its order; past
    /// the cap every wait stays, as on the island.
    func testTheLoadingDotsAreTheRowsDots() {
        let rows = ["w", "b", "i", "d", "o", "", "x"].map { PhoneSession(pane: "%1", name: "s", host: "desk", word: "idle", dot: $0) }
        XCTAssertEqual(IslandLook.dots(of: rows), [.waits, .works, .idle, .done, .out, .idle, .idle])

        let many = (0..<30).map { PhoneSession(pane: "%\($0)", name: "s", host: "desk", word: "idle", dot: $0 == 29 ? "w" : "b") }
        let shown = IslandLook.dots(of: many)
        XCTAssertEqual(shown.count, IslandLook.wideDots)
        XCTAssertEqual(shown.last, .waits, "the wait past the cap stays")
    }

    /// The shared vector carries each row's dot: the desk's island letters for the same list.
    func testTheVectorsRowsCarryTheIslandsDots() throws {
        let desk = try PhoneState.decodeList(testdata("phone/demo.json"))[0]
        XCTAssertEqual(String(desk.sessions.map(\.dot).joined()), "wwbidwdbibibbiiii")
    }

    /// Each group's name has its dot, in the island's colours; an older desk's names have none.
    func testEachGroupHasItsDot() {
        XCTAssertEqual(IslandLook.dot(ofGroup: "NEEDS YOU"), .waits)
        XCTAssertEqual(IslandLook.dot(ofGroup: "WORKING"), .works)
        XCTAssertEqual(IslandLook.dot(ofGroup: "QUIET"), .idle)
        XCTAssertEqual(IslandLook.dot(ofGroup: "HELD"), .done)
        XCTAssertNil(IslandLook.dot(ofGroup: "READY"))
    }
}
