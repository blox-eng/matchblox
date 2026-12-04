import XCTest
import MatchbloxKit

/// A machine paired directly and also listed by a paired desk shows once, through the desk; the
/// match is by the host key the phone pinned, never by a name.
final class OnePairingTests: XCTestCase {
    private let boxKey = "SHA256:YnVpbGQtYm94IGVkMjU1MTkgaG9zdCBrZXkgZmFrZQ"
    private let deskKey = "SHA256:ZGVzayBlZDI1NTE5IGhvc3Qga2V5IGZha2UgZm9yIGRlbW8"
    private let otherKey = "SHA256:b3RoZXIgYnVpbGQtYm94IGtleSBmYWtl"

    /// desk, claimed under its pairing: its own entry, then build-box with `keys`.
    private func desk(box keys: [String], reachable: Bool = true, name: String = "build-box", host8: String = "") -> PhoneState {
        var links = PhoneLinks()
        _ = links.add(id: 1, label: "desk")
        let state = PhoneState(host: "desk", sessions: [
            PhoneSession(pane: "%1", name: "api-fix", host: "desk", word: "idle"),
            PhoneSession(pane: "%2", name: "question", host: name, word: "idle"),
        ], hosts: [
            PhoneHost(name: "desk", hostKeys: [deskKey], reachable: true),
            PhoneHost(name: name, hostKeys: keys, host8: host8, reachable: reachable),
        ])
        return links.claim(state, for: 1)
    }

    /// build-box paired directly: its own rows and entry, under its pairing.
    private func box(id: Int = 2, label: String = "build-box") -> PhoneState {
        var links = PhoneLinks()
        _ = links.add(id: id, label: label)
        let state = PhoneState(host: "build-box", sessions: [
            PhoneSession(pane: "%2", name: "question", host: "build-box", word: "idle"),
        ], hosts: [PhoneHost(name: "build-box", hostKeys: [boxKey], reachable: true)])
        return links.claim(state, for: id)
    }

    private func plan(_ feeds: [OnePairing.Feed]) -> OnePairing {
        var pairing = OnePairing()
        pairing.update(feeds)
        return pairing
    }

    // MARK: Hostile first

    /// A desk entry named like the direct pairing, with another machine's key, hides nothing:
    /// names collide.
    func testANameAloneHidesNoPairing() {
        let p = plan([
            .init(link: 1, fingerprint: deskKey, state: desk(box: [otherKey]), live: true),
            .init(link: 2, fingerprint: boxKey, state: box(), live: true),
        ])
        XCTAssertTrue(p.hidden.isEmpty, "\(p.hidden)")
        XCTAssertTrue(p.through.isEmpty)
    }

    /// No keys, or keys of a machine the desk does not reach now (a stale or untrusted list),
    /// hide nothing; nor does a Host8 alone, which is 32 bits.
    func testAKeyTheDeskDoesNotVouchForHidesNoPairing() {
        for state in [
            desk(box: []),
            desk(box: [boxKey], reachable: false),
            desk(box: [], host8: host8(boxKey)),
        ] {
            let p = plan([
                .init(link: 1, fingerprint: deskKey, state: state, live: true),
                .init(link: 2, fingerprint: boxKey, state: box(), live: true),
            ])
            XCTAssertFalse(p.hidden.contains(.own(2)), "\(state.hosts)")
            XCTAssertTrue(p.through.isEmpty)
        }
    }

    /// A desk that is not live now speaks for nothing: its last list may be old.
    func testADeskThatIsNotLiveHidesNoPairing() {
        let p = plan([
            .init(link: 1, fingerprint: deskKey, state: desk(box: [boxKey]), live: false),
            .init(link: 2, fingerprint: boxKey, state: box(), live: true),
        ])
        XCTAssertFalse(p.hidden.contains(.own(2)))
    }

    /// A lone computer paired directly never hides itself, though its own entry names its own key.
    func testAComputerDoesNotHideItself() {
        let alone = box()
        XCTAssertEqual(alone.hosts.first?.hostKeys, [boxKey])
        XCTAssertEqual(alone.hosts.first?.own, true)
        let p = plan([.init(link: 2, fingerprint: boxKey, state: alone, live: true)])
        XCTAssertTrue(p.hidden.isEmpty)
        XCTAssertTrue(p.through.isEmpty)
    }

    /// laptop, paired first, lists build-box by its RSA key alone; desk lists it by its ed25519
    /// and RSA keys; build-box is paired directly by its ed25519 key. The keys meet: one machine,
    /// shown once.
    func testAMachineShowsOnceWhenTwoDesksSharePartOfItsKeys() {
        let rsaKey = "SHA256:YnVpbGQtYm94IHJzYSBob3N0IGtleSBmYWtl"
        var links = PhoneLinks()
        _ = links.add(id: 3, label: "laptop")
        let laptop = links.claim(PhoneState(host: "laptop", hosts: [
            PhoneHost(name: "laptop", reachable: true),
            PhoneHost(name: "build-box", hostKeys: [rsaKey], reachable: true),
        ]), for: 3)
        let p = plan([
            .init(link: 3, fingerprint: otherKey, state: laptop, live: true),
            .init(link: 1, fingerprint: deskKey, state: desk(box: [boxKey, rsaKey]), live: true),
            .init(link: 2, fingerprint: boxKey, state: box(), live: true),
        ])
        let shown = [OnePairing.Source.own(2), .init(link: 1, host: "build-box"), .init(link: 3, host: "build-box")]
            .filter { !p.hidden.contains($0) }
        XCTAssertEqual(shown, [OnePairing.Source(link: 3, host: "build-box")])
        XCTAssertEqual(p.through, [OnePairing.Through(link: 2, via: 3, machine: "build-box")])
    }

    // MARK: One pairing

    /// build-box paired directly and reached by desk: its own rows go, desk's build-box shows,
    /// and the notice names both.
    func testADirectPairingTheDeskReachesShowsOnce() {
        let p = plan([
            .init(link: 1, fingerprint: deskKey, state: desk(box: [boxKey]), live: true),
            .init(link: 2, fingerprint: boxKey, state: box(), live: true),
        ])
        XCTAssertEqual(p.hidden, [.own(2)])
        XCTAssertEqual(p.through, [OnePairing.Through(link: 2, via: 1, machine: "build-box")])
        XCTAssertFalse(p.hidden.contains(OnePairing.Source(link: 1, host: "build-box")))
    }

    /// The pairing paired first changes nothing: the order of the links does not choose.
    func testTheOrderOfPairingDoesNotChoose() {
        let p = plan([
            .init(link: 2, fingerprint: boxKey, state: box(), live: true),
            .init(link: 1, fingerprint: deskKey, state: desk(box: [boxKey]), live: true),
        ])
        XCTAssertEqual(p.hidden, [.own(2)])
    }

    /// desk loses build-box: the direct pairing's live rows show, and desk's "not reachable"
    /// line for the same machine goes, since its keys were seen before.
    func testADeskThatLosesTheMachineGivesItBack() {
        var p = OnePairing()
        p.update([
            .init(link: 1, fingerprint: deskKey, state: desk(box: [boxKey]), live: true),
            .init(link: 2, fingerprint: boxKey, state: box(), live: true),
        ])
        p.update([
            .init(link: 1, fingerprint: deskKey, state: desk(box: [], reachable: false), live: true),
            .init(link: 2, fingerprint: boxKey, state: box(), live: true),
        ])
        XCTAssertEqual(p.hidden, [OnePairing.Source(link: 1, host: "build-box")])
        XCTAssertTrue(p.through.isEmpty)
    }

    /// Two desks that list each other hide neither pairing: each relays a machine the other may
    /// not, and each shows once by its own pairing.
    func testTwoDesksListingEachOtherKeepBothPairings() {
        var links = PhoneLinks()
        _ = links.add(id: 2, label: "laptop")
        let laptop = links.claim(PhoneState(host: "laptop", sessions: [
            PhoneSession(pane: "%1", name: "notes", host: "laptop", word: "idle"),
            PhoneSession(pane: "%1", name: "api-fix", host: "desk", word: "idle"),
        ], hosts: [
            PhoneHost(name: "laptop", hostKeys: [boxKey], reachable: true),
            PhoneHost(name: "desk", hostKeys: [deskKey], reachable: true),
        ]), for: 2)
        let p = plan([
            .init(link: 1, fingerprint: deskKey, state: desk(box: [boxKey], name: "laptop"), live: true),
            .init(link: 2, fingerprint: boxKey, state: laptop, live: true),
        ])
        XCTAssertFalse(p.hidden.contains(.own(1)))
        XCTAssertFalse(p.hidden.contains(.own(2)))
        XCTAssertEqual(p.hidden, [OnePairing.Source(link: 1, host: "laptop"), OnePairing.Source(link: 2, host: "desk")])
        XCTAssertTrue(p.through.isEmpty)
    }

    // MARK: Two desks, one machine

    /// Two paired desks reach build-box: it shows once, from the first desk.
    func testTwoDesksShowAMachineOnce() {
        var links = PhoneLinks()
        _ = links.add(id: 3, label: "laptop")
        let laptop = links.claim(PhoneState(host: "laptop", hosts: [
            PhoneHost(name: "laptop", reachable: true),
            PhoneHost(name: "build-box", hostKeys: [boxKey], reachable: true),
        ]), for: 3)
        let p = plan([
            .init(link: 1, fingerprint: deskKey, state: desk(box: [boxKey]), live: true),
            .init(link: 3, fingerprint: otherKey, state: laptop, live: true),
        ])
        XCTAssertEqual(p.hidden, [OnePairing.Source(link: 3, host: "build-box")])
    }

    /// The first desk loses build-box and the second still reaches it: build-box's rows come from
    /// the second, and the first's "not reachable" line does not sit beside them.
    func testTheReachComesFromTheDeskWhoseRowsShow() {
        var links = PhoneLinks()
        _ = links.add(id: 3, label: "laptop")
        let laptop = links.claim(PhoneState(host: "laptop", hosts: [
            PhoneHost(name: "laptop", reachable: true),
            PhoneHost(name: "build-box", hostKeys: [boxKey], reachable: true),
        ]), for: 3)
        var p = OnePairing()
        p.update([
            .init(link: 1, fingerprint: deskKey, state: desk(box: [boxKey]), live: true),
            .init(link: 3, fingerprint: otherKey, state: laptop, live: true),
        ])
        p.update([
            .init(link: 1, fingerprint: deskKey, state: desk(box: [], reachable: false), live: true),
            .init(link: 3, fingerprint: otherKey, state: laptop, live: true),
        ])
        XCTAssertEqual(p.hidden, [OnePairing.Source(link: 1, host: "build-box")])
    }

    /// Two desks each list a build-box with no key in common: two machines, both shown.
    func testTwoMachinesOfOneNameBothShow() {
        var links = PhoneLinks()
        _ = links.add(id: 3, label: "laptop")
        let laptop = links.claim(PhoneState(host: "laptop", hosts: [
            PhoneHost(name: "laptop", reachable: true),
            PhoneHost(name: "build-box", hostKeys: [otherKey], reachable: true),
        ]), for: 3)
        let p = plan([
            .init(link: 1, fingerprint: deskKey, state: desk(box: [boxKey]), live: true),
            .init(link: 3, fingerprint: "SHA256:bGFwdG9w", state: laptop, live: true),
        ])
        XCTAssertTrue(p.hidden.isEmpty)
    }

    // MARK: Sources

    /// The pairing named like a machine the desk lists: the desk's own rows and that machine's
    /// are two sources, and a chip of one never shows the other's rows.
    func testSourcesKeyByLinkAndHostNotName() {
        var links = PhoneLinks()
        _ = links.add(id: 1, label: "build-box")
        let claimed = links.claim(PhoneState(host: "desk", sessions: [
            PhoneSession(pane: "%1", name: "api-fix", host: "desk", word: "idle"),
            PhoneSession(pane: "%2", name: "question", host: "build-box", word: "idle"),
        ], hosts: [PhoneHost(name: "desk", reachable: true), PhoneHost(name: "build-box", reachable: true)]), for: 1)
        XCTAssertEqual(claimed.hosts.map(\.name), ["build-box", "build-box"])
        XCTAssertEqual(claimed.hosts.map { OnePairing.Source.of($0, link: 1) },
                       [.own(1), OnePairing.Source(link: 1, host: "build-box")])
        XCTAssertEqual(claimed.sessions.map { OnePairing.Source.of($0, link: 1) },
                       [.own(1), OnePairing.Source(link: 1, host: "build-box")])
        XCTAssertEqual(DeskList(state: claimed, chip: .own).groups.flatMap(\.rows).map(\.name), ["api-fix"])
        XCTAssertEqual(DeskList(state: claimed, chip: .machine("build-box")).groups.flatMap(\.rows).map(\.name), ["question"])
        XCTAssertEqual(DeskList(state: claimed, chip: .machine("build-box")).hosts.count, 1)
    }
}
