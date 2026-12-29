import XCTest
import MatchbloxKit

final class DeskListTests: XCTestCase {
    private func desk() throws -> PhoneState {
        try PhoneState.decodeList(testdata("phone/demo.json"))[0]
    }

    private func row(_ name: String, _ host: String, _ group: String) -> PhoneSession {
        var s = PhoneSession(id: name, pane: "%1", name: name, host: host, word: "idle")
        s.group = group
        return s
    }

    /// The service's hello line, with these fields after its version.
    private func hello(_ fields: String) -> Data {
        Data((#"{"kind":"hello","body":{"version":\#(PhoneStream.version),"# + fields + "}}\n").utf8)
    }

    func testDeskListKeepsTheDesksOrder() throws {
        let state = try desk()
        let list = DeskList(state: state, chip: .all)
        XCTAssertFalse(list.outdated)
        XCTAssertEqual(list.groups.flatMap(\.rows), state.sessions, "every row, in the file's order")
        XCTAssertEqual(list.groups.map(\.name), ["NEEDS YOU", "WORKING", "QUIET", "HELD"])
        XCTAssertEqual(list.groups.map(\.rows.count), [7, 6, 3, 1])
        for group in list.groups {
            XCTAssertTrue(group.rows.allSatisfy { $0.group == group.name }, group.name)
        }
        XCTAssertEqual(list.meters, state.meters, "All shows the paired machine's limits")
        XCTAssertEqual(list.hosts.map(\.name), ["desk", "build-box"])

        // The phone never sorts: a group the desk names again starts again, where the desk put it.
        let again = PhoneState(host: "desk", sessions: [
            row("b", "desk", "WORKING"), row("a", "desk", "NEEDS YOU"), row("c", "desk", "WORKING"),
        ])
        let split = DeskList(state: again, chip: .all)
        XCTAssertEqual(split.groups.map(\.name), ["WORKING", "NEEDS YOU", "WORKING"])
        XCTAssertEqual(split.groups.map { $0.rows.map(\.name) }, [["b"], ["a"], ["c"]])
    }

    /// A review is a row of NEEDS YOU in the desk's order (owner, 2026-12-05): right after its
    /// session's row, or at the top when its session is not in NEEDS YOU.
    func testAReviewSitsInNeedsYouInTheDesksOrder() {
        var asks = row("asks", "desk", "NEEDS YOU")
        var done = row("done", "desk", "NEEDS YOU")
        let remote = row("done-there", "build-box", "NEEDS YOU")
        asks.own = true
        done.own = true
        let rows = [asks, done, remote]
        // done's review follows done; works' session works, so its review leads; done-there is
        // another machine's session, whose review is never this computer's.
        let got = DeskList.needsYou(rows, reviews: ["done", "works", "done-there"], session: { $0 })
        XCTAssertEqual(got, [
            .review("works"), .review("done-there"), .session(asks), .session(done), .review("done"), .session(remote),
        ])
        XCTAssertEqual(DeskList.needsYou(rows, reviews: [String](), session: { $0 }), rows.map { DeskList.Entry<String>.session($0) })
        XCTAssertEqual(DeskList.needsYou([], reviews: ["works"], session: { $0 }), [.review("works")])
    }

    /// A machine the desk names like itself but does not list has no limits of its own: never the
    /// desk's.
    func testAMachineNamedLikeTheDeskGetsNoDeskLimits() {
        let own = [PhoneMeter(account: "Max", window: "5h", percent: 42)]
        let state = PhoneState(host: "build-box", sessions: [row("question", "build-box", "NEEDS YOU")], meters: own,
                               hosts: [PhoneHost(name: "desk", reachable: true, meters: own)])
        XCTAssertEqual(DeskList(state: state, chip: .machine("build-box")).meters, [])
    }

    func testAChipShowsOneMachine() throws {
        let state = try desk()
        let list = DeskList(state: state, chip: .machine("build-box"))
        let rows = list.groups.flatMap(\.rows)
        XCTAssertEqual(rows, state.sessions.filter { $0.host == "build-box" })
        XCTAssertEqual(rows.map(\.name), ["question", "api-fix", "stoker", "chain-y", "chain-x", "review", "notes"])
        XCTAssertEqual(list.groups.map(\.name), ["NEEDS YOU", "WORKING", "QUIET"], "no group without its rows")
        XCTAssertEqual(list.meters.map(\.account), ["Pro", "Pro"])
        XCTAssertEqual(list.meters.map(\.percent), [63, 30])
        XCTAssertEqual(list.hosts.map(\.name), ["build-box"])

        let home = DeskList(state: state, chip: .machine("desk"))
        XCTAssertTrue(home.groups.flatMap(\.rows).allSatisfy { $0.host == "desk" })
        XCTAssertEqual(home.groups.map(\.name), ["NEEDS YOU", "WORKING", "QUIET", "HELD"])
        XCTAssertEqual(home.meters, state.meters)

        var down = state
        down.hosts[1].reachable = false
        down.hosts[1].why = "not reachable — desk tries again"
        down.sessions.removeAll { $0.host == "build-box" }
        let gone = DeskList(state: down, chip: .machine("build-box"))
        XCTAssertTrue(gone.groups.isEmpty)
        XCTAssertEqual(gone.hosts.first?.why, "not reachable — desk tries again")
        XCTAssertFalse(gone.hosts.first?.reachable ?? true)
    }

    func testAnOldDeskHasNoList() async throws {
        let (input, feed) = AsyncStream<Data>.makeStream()
        let stream = PhoneStream(input: input, write: { _ in }, now: { Date() })
        var events = stream.events().makeAsyncIterator()
        feed.yield(hello(#""host":"desk","phone":true,"panes":true"#))
        let live = await events.next()
        XCTAssertEqual(live, .live(host: "desk", panes: true, list: false))

        guard case .live(_, _, let list)? = live else { return XCTFail("not live: \(String(describing: live))") }
        let old = PhoneState(host: "desk", sessions: [PhoneSession(pane: "%1", name: "api-fix", host: "desk", word: "idle")])
        let shown = DeskList(state: old, chip: .all, list: list)
        XCTAssertTrue(shown.outdated)
        XCTAssertEqual(shown.groups.flatMap(\.rows), old.sessions, "the sessions the old desk still sends")

        let (newInput, newFeed) = AsyncStream<Data>.makeStream()
        let newer = PhoneStream(input: newInput, write: { _ in }, now: { Date() })
        var newEvents = newer.events().makeAsyncIterator()
        newFeed.yield(hello(#""host":"desk","phone":true,"panes":true,"list":true"#))
        let newLive = await newEvents.next()
        XCTAssertEqual(newLive, .live(host: "desk", panes: true, list: true))
        XCTAssertFalse(DeskList(state: try desk(), chip: .all, list: true).outdated)
    }

    /// A held session shows only in HELD: its ask raises no banner (owner, 2026-12-09).
    func testAHeldSessionThatAsksAsksYouNothing() {
        var asking = PhoneSession(pane: "%1", name: "api-fix", host: "desk", word: "idle", group: DeskList.needsYou, asks: true)
        XCTAssertTrue(asking.asksYou)
        asking.group = DeskList.held
        XCTAssertFalse(asking.asksYou)
    }

    /// A section only a later computer has goes to its place in the desk's order (#684).
    func testASecondComputersWorkingGoesAboveHeld() {
        XCTAssertEqual(DeskList.place("WORKING", among: ["NEEDS YOU", "QUIET", "HELD"]), 1)
        XCTAssertEqual(DeskList.place("WORKING", among: ["HELD"]), 0)
        XCTAssertEqual(DeskList.place("HELD", among: ["NEEDS YOU", "WORKING"]), 2)
        XCTAssertEqual(DeskList.place("NEEDS YOU", among: ["WORKING", "HELD"]), 0)
    }

    /// A group a newer desk names and this app does not know stays above HELD.
    func testANewGroupNameGoesBeforeHeld() {
        XCTAssertEqual(DeskList.place("LATER", among: ["NEEDS YOU", "QUIET", "HELD"]), 2)
        XCTAssertEqual(DeskList.place("LATER", among: ["NEEDS YOU", "QUIET"]), 2)
    }

    /// A branch ready for review sits right after its own session's row, in any group (#618). A
    /// branch whose session is another machine's, or is not listed, shows nowhere, as on the desk.
    func testReadyGoesRightAfterItsSession() {
        var api = row("api", "desk", "WORKING")
        var docs = row("docs", "desk", "WORKING")
        let web = row("web", "build-box", "WORKING")
        api.own = true
        docs.own = true
        let rows: [DeskList.Entry<String>] = [.session(api), .session(docs), .session(web)]
        let got = DeskList.under(rows, ready: ["docs-a", "docs-b", "web-c", "gone-d"], session: { String($0.split(separator: "-")[0]) })
        XCTAssertEqual(got, [.session(api), .session(docs), .ready("docs-a"), .ready("docs-b"), .session(web)])
    }

    /// NEEDS YOU's own placing stays: a ready branch follows its session's review.
    func testReadyFollowsAReviewThatWaits() {
        var docs = row("docs", "desk", "NEEDS YOU")
        docs.own = true
        let needs = DeskList.needsYou([docs], reviews: ["docs"], session: { $0 })
        XCTAssertEqual(DeskList.under(needs, ready: ["docs-a"], session: { String($0.split(separator: "-")[0]) }),
                       [.session(docs), .review("docs"), .ready("docs-a")])
    }

    func testNoReadyLeavesRowsAsTheyAre() {
        let rows: [DeskList.Entry<String>] = [.session(row("api", "desk", "WORKING")), .review("x")]
        XCTAssertEqual(DeskList.under(rows, ready: [], session: { $0 }), rows)
    }

    /// SHIP stands under NEEDS YOU. A desk older than it sends no such group, and the others
    /// keep their places.
    func testShipStandsUnderNeedsYou() {
        XCTAssertEqual(DeskList.place("SHIP", among: ["NEEDS YOU", "WORKING", "QUIET", "HELD"]), 1)
        XCTAssertEqual(DeskList.place("SHIP", among: ["WORKING", "QUIET"]), 0)
        XCTAssertEqual(DeskList.place("WORKING", among: ["NEEDS YOU", "SHIP", "QUIET"]), 2)
        XCTAssertEqual(DeskList.place("QUIET", among: ["NEEDS YOU", "WORKING", "HELD"]), 2)
        XCTAssertNotNil(IslandLook.dot(ofGroup: "SHIP"))
    }

    /// A row of SHIP carries its place and its pull request, there and back.
    func testARowOfShipIsRead() throws {
        let line = #"{"id":"a1","pane":"%1","name":"kindle-web","host":"desk","word":"idle","group":"SHIP","ship":{"n":3,"number":205,"word":"ci 14/30","open":5,"place":2500,"old":"2026-12-29T14:33:00Z"}}"#
        let row = try JSONDecoder().decode(PhoneSession.self, from: Data(line.utf8))
        let ship = try XCTUnwrap(row.ship)
        XCTAssertEqual(ship.line, "#205 ci 14/30 · 1 of 5")
        XCTAssertEqual(ship.spoken(at: 3), "3 in SHIP, #205, ci 14/30, 5 open")
        XCTAssertEqual(ship.place, 2500)
        XCTAssertNotNil(ship.old)
        XCTAssertEqual(try JSONDecoder().decode(PhoneSession.self, from: JSONEncoder().encode(row)), row)
        XCTAssertEqual(PhoneShip(number: 214, word: "merge?", can: true).spoken(at: 1), "1 in SHIP, #214, can merge")
    }

    /// A list held under the finger keeps its rows, and its numbers run from the top.
    func testTheNumbersAreOfTheRowsAsDrawn() {
        func waits(_ name: String, _ n: Int) -> PhoneSession {
            var s = row(name, "desk", "SHIP")
            s.ship = PhoneShip(n: n, number: 200 + n, word: "merge?", can: true)
            return s
        }
        let held = ListHold.order(
            shown: [ListHold.Group(name: "SHIP", ids: ["a", "b", "c"])], fresh: [ListHold.Group(name: "SHIP", ids: ["c", "a", "b"])]
        )
        XCTAssertEqual(held[0].ids, ["a", "b", "c"])
        let fresh = ["c": waits("c", 1), "a": waits("a", 2), "b": waits("b", 3)]
        var turns = DeskList.Turns()
        XCTAssertEqual(held[0].ids.compactMap { fresh[$0].map { turns.next($0, link: 0).ship?.n ?? 0 } }, [1, 2, 3])
        XCTAssertEqual(turns.next(waits("z", 9), link: 1).ship?.n, 1, "another paired desk has its own order")
        XCTAssertNil(turns.next(row("q", "desk", "QUIET"), link: 0).ship)
    }
}
