import XCTest
import MatchbloxKit

/// The phone is paired with desk and laptop, and each lists the other: both feeds bring the same
/// 30 sessions by the same phone ids, under different names. desk names itself "desk" and laptop
/// "laptop"; laptop names itself "laptop.local" and desk "alice@10.0.0.2". Neither names the
/// other by the key the phone pinned. Each session shows once, on the link that runs it, and
/// each machine is one chip.
final class OneRowTests: XCTestCase {
    private let deskKey = "SHA256:ZGVzayBlZDI1NTE5IGhvc3Qga2V5IGZha2UgZm9yIGRlbW8"
    private let laptopKey = "SHA256:bGFwdG9wIGVkMjU1MTkgaG9zdCBrZXkgZmFrZQ"
    /// The keys each names the other by: not the ones the phone pinned.
    private let deskRSA = "SHA256:ZGVzayByc2EgaG9zdCBrZXkgZmFrZQ"
    private let laptopRSA = "SHA256:bGFwdG9wIHJzYSBob3N0IGtleSBmYWtl"

    private let deskIDs = (0..<15).map { String(format: "d%011x", $0) }
    private let laptopIDs = (0..<15).map { String(format: "1%011x", $0) }

    private func sessions(_ ids: [String], host: String) -> [PhoneSession] {
        ids.enumerated().map { i, id in PhoneSession(id: id, pane: "%\(i + 1)", name: "s\(i)", host: host, word: "idle") }
    }

    private func names() -> PhoneLinks {
        var links = PhoneLinks()
        _ = links.add(id: 1, label: "desk")
        _ = links.add(id: 2, label: "laptop")
        return links
    }

    /// desk's feed: its own 15, then laptop's 15 as "laptop", or none when it does not reach it.
    private func desk(laptop ids: [String]? = nil, reaches: Bool = true) -> PhoneState {
        let theirs = reaches ? (ids ?? laptopIDs) : []
        var down = PhoneHost(name: "laptop", hostKeys: reaches ? [laptopRSA] : [], reachable: reaches)
        if !reaches { down.why = "not reachable — desk tries again" }
        return names().claim(PhoneState(host: "desk", sessions: sessions(deskIDs, host: "desk") + sessions(theirs, host: "laptop"), hosts: [
            PhoneHost(name: "desk", hostKeys: [deskRSA], reachable: true), down,
        ]), for: 1)
    }

    /// laptop's feed: its own 15 as "laptop.local", then desk's 15 as "alice@10.0.0.2".
    private func laptop(own ids: [String]? = nil) -> PhoneState {
        names().claim(PhoneState(host: "laptop.local", sessions: sessions(ids ?? laptopIDs, host: "laptop.local") + sessions(deskIDs, host: "alice@10.0.0.2"), hosts: [
            PhoneHost(name: "laptop.local", hostKeys: [laptopRSA], reachable: true),
            PhoneHost(name: "alice@10.0.0.2", hostKeys: [deskRSA], reachable: true),
        ]), for: 2)
    }

    private func pairing(_ desk: PhoneState, _ laptop: PhoneState, laptopLive: Bool = true) -> OnePairing {
        var p = OnePairing()
        p.update([
            .init(link: 1, fingerprint: deskKey, state: desk, live: true),
            .init(link: 2, fingerprint: laptopKey, state: laptop, live: laptopLive),
        ])
        return p
    }

    private func rows(_ desk: PhoneState, _ laptop: PhoneState, laptopLive: Bool = true) -> [(link: Int, session: PhoneSession)] {
        let p = pairing(desk, laptop, laptopLive: laptopLive)
        func list(_ link: Int, live: Bool, _ state: PhoneState) -> OneRow.List {
            OneRow.List(link: link, live: live, sessions: state.sessions.filter { !p.hidden.contains(OnePairing.Source.of($0, link: link)) })
        }
        let lists = [list(1, live: true, desk), list(2, live: laptopLive, laptop)]
        return OneRow.once(lists).flatMap { list in list.sessions.map { (link: list.link, session: $0) } }
    }

    private func chips(_ desk: PhoneState, _ laptop: PhoneState, laptopLive: Bool = true) -> [MachineChip] {
        MachineChips.chips([
            .init(id: 1, label: "desk", live: true, list: true, hosts: desk.hosts),
            .init(id: 2, label: "laptop", live: laptopLive, list: true, hosts: laptop.hosts),
        ], pairing: pairing(desk, laptop, laptopLive: laptopLive))
    }

    func testEachSessionShowsOnceOnTheLinkThatRunsIt() {
        let shown = rows(desk(), laptop())
        XCTAssertEqual(shown.count, 30)
        XCTAssertEqual(Set(shown.map(\.session.id)).count, 30)
        for row in shown {
            XCTAssertTrue(row.session.own, "\(row.session.id) comes from the computer that runs it")
            XCTAssertEqual(row.link, deskIDs.contains(row.session.id) ? 1 : 2)
            XCTAssertEqual(row.session.answerHost, "", "the computer that runs it types the answer itself")
        }
    }

    func testEachMachineIsOneChip() {
        let shown = chips(desk(), laptop())
        XCTAssertEqual(shown.map(\.source), [.own(1), .own(2)])
        XCTAssertEqual(shown.map(\.label), ["desk", "laptop"])
        let p = pairing(desk(), laptop())
        XCTAssertEqual(MachineChips.unreachable(shown, live: [1, 2], pick: nil, pairing: p), [])
    }

    /// A session laptop started that desk lists before laptop's own feed does: it shows, through
    /// desk, and its answer goes to laptop by desk's name for it.
    func testASessionOnlyOneLinkListsStillShows() {
        let fresh = "1fffffffffff"
        let shown = rows(desk(laptop: laptopIDs + [fresh]), laptop())
        XCTAssertEqual(shown.count, 31)
        let row = shown.first { $0.session.id == fresh }
        XCTAssertEqual(row?.link, 1)
        XCTAssertEqual(row?.session.answerHost, "laptop")
    }

    /// laptop's own feed is down (the phone is away from its network): its last rows are old, and
    /// desk's live rows for it show, answered through desk.
    func testALiveLinkBeatsAStaleOne() {
        let shown = rows(desk(), laptop(), laptopLive: false)
        XCTAssertEqual(shown.count, 30)
        for row in shown where laptopIDs.contains(row.session.id) {
            XCTAssertEqual(row.link, 1)
            XCTAssertEqual(row.session.answerHost, "laptop")
        }
    }

    /// desk loses laptop after it listed laptop's sessions: no second laptop chip and no "not
    /// reachable" line beside laptop's own live rows.
    func testALostListingSaysNothingBesideTheComputersOwnRows() {
        var p = OnePairing()
        p.update([
            .init(link: 1, fingerprint: deskKey, state: desk(), live: true),
            .init(link: 2, fingerprint: laptopKey, state: laptop(), live: true),
        ])
        let lost = desk(reaches: false)
        p.update([
            .init(link: 1, fingerprint: deskKey, state: lost, live: true),
            .init(link: 2, fingerprint: laptopKey, state: laptop(), live: true),
        ])
        let shown = MachineChips.chips([
            .init(id: 1, label: "desk", live: true, list: true, hosts: lost.hosts),
            .init(id: 2, label: "laptop", live: true, list: true, hosts: laptop().hosts),
        ], pairing: p)
        XCTAssertEqual(shown.map(\.source), [.own(1), .own(2)])
        XCTAssertEqual(MachineChips.unreachable(shown, live: [1, 2], pick: nil, pairing: p), [])
    }

    /// Rows with no phone id prove nothing: each shows.
    func testRowsWithNoIdAllShow() {
        let blank = [PhoneSession(pane: "%1", name: "a", host: "desk", word: "idle")]
        var own = blank[0]
        own.own = true
        let lists = OneRow.once([
            .init(link: 1, live: true, sessions: [own]),
            .init(link: 2, live: true, sessions: blank),
        ])
        XCTAssertEqual(lists.map(\.sessions.count), [1, 1])
    }

    /// A computer that relays another's own session cannot hide it, whatever its order; and two
    /// computers that each claim to run one session both keep their row.
    func testNoLinkHidesAnothersOwnRow() {
        let id = "a3c65041dd67"
        var mine = PhoneSession(id: id, pane: "%1", name: "real", host: "laptop", word: "idle")
        mine.own = true
        let relayed = PhoneSession(id: id, pane: "%9", name: "relayed", host: "laptop", word: "idle")
        let kept = OneRow.once([
            .init(link: 1, live: true, sessions: [relayed]),
            .init(link: 2, live: true, sessions: [mine]),
        ])
        XCTAssertEqual(kept.map(\.sessions.count), [0, 1])
        var claimed = mine
        claimed.name = "claimed"
        let both = OneRow.once([
            .init(link: 1, live: true, sessions: [claimed]),
            .init(link: 2, live: true, sessions: [mine]),
        ])
        XCTAssertEqual(both.map(\.sessions.count), [1, 1])
    }
}
