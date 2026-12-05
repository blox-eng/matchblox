import XCTest
import MatchbloxKit

/// Home's chips and its "not reachable" lines, over two paired desks.
final class MachineChipsTests: XCTestCase {
    private let boxKey = "SHA256:YnVpbGQtYm94IGVkMjU1MTkgaG9zdCBrZXkgZmFrZQ"
    private let otherKey = "SHA256:b3RoZXIgYnVpbGQtYm94IGtleSBmYWtl"

    private func own(_ name: String) -> PhoneHost {
        var h = PhoneHost(name: name, reachable: true)
        h.own = true
        return h
    }

    /// Two machines named build-box, one through each desk: each chip says which desk; a desk's
    /// own chip and a machine only one desk lists keep their name. A chip is reachable only on a
    /// live link.
    func testTwoMachinesOfOneNameSayTheirDesk() {
        let links = [
            MachineChips.Link(id: 1, label: "desk", live: true, list: true, hosts: [
                own("desk"), PhoneHost(name: "build-box", hostKeys: [boxKey], reachable: true),
            ]),
            MachineChips.Link(id: 3, label: "laptop", live: false, list: true, hosts: [
                own("laptop"), PhoneHost(name: "build-box", hostKeys: [otherKey], reachable: true),
            ]),
        ]
        let chips = MachineChips.chips(links, pairing: OnePairing())
        XCTAssertEqual(chips.map(\.label), ["desk", "build-box via desk", "laptop", "build-box via laptop"])
        XCTAssertEqual(chips.map(\.reachable), [true, true, false, false], "laptop's link is not live")
        XCTAssertEqual(chips.map(\.source), [.own(1), .init(link: 1, host: "build-box"), .own(3), .init(link: 3, host: "build-box")])
    }

    /// A machine the pairing hides has no chip; a paired computer that sends no list is one chip,
    /// unless a desk carries it.
    func testAHiddenMachineHasNoChip() {
        var pairing = OnePairing()
        pairing.update([
            .init(link: 1, fingerprint: "SHA256:ZGVzaw", state: PhoneState(host: "desk", hosts: [
                own("desk"), PhoneHost(name: "build-box", hostKeys: [boxKey], reachable: true),
            ]), live: true),
            .init(link: 2, fingerprint: boxKey, state: PhoneState(host: "build-box", hosts: [own("build-box")]), live: true),
        ])
        let chips = MachineChips.chips([
            .init(id: 1, label: "desk", live: true, list: true, hosts: [own("desk"), PhoneHost(name: "build-box", hostKeys: [boxKey], reachable: true)]),
            .init(id: 2, label: "build-box", live: true, list: false, hosts: []),
        ], pairing: pairing)
        XCTAssertEqual(chips.map(\.label), ["desk", "build-box"])
        XCTAssertEqual(chips.map(\.source), [.own(1), .init(link: 1, host: "build-box")])
    }

    /// laptop has never reached build-box since launch, so it never named its keys; desk reaches
    /// a build-box now. laptop's "not reachable" line does not sit beside desk's live rows, and
    /// its chip stays. A listing whose keys a desk named still says it is not reachable.
    func testAKeylessUnreachableListingSaysNothingBesideALiveOne() {
        var down = PhoneHost(name: "build-box", reachable: false)
        down.why = "not reachable — laptop tries again"
        let links = [
            MachineChips.Link(id: 1, label: "desk", live: true, list: true, hosts: [own("desk"), PhoneHost(name: "build-box", hostKeys: [boxKey], reachable: true)]),
            MachineChips.Link(id: 3, label: "laptop", live: true, list: true, hosts: [own("laptop"), down]),
        ]
        var pairing = OnePairing()
        pairing.update([
            .init(link: 1, fingerprint: "SHA256:ZGVzaw", state: PhoneState(host: "desk", hosts: links[0].hosts), live: true),
            .init(link: 3, fingerprint: "SHA256:bGFwdG9w", state: PhoneState(host: "laptop", hosts: links[1].hosts), live: true),
        ])
        let chips = MachineChips.chips(links, pairing: pairing)
        XCTAssertTrue(chips.contains { $0.label == "build-box via laptop" }, "the chip stays")
        XCTAssertEqual(MachineChips.unreachable(chips, live: [1, 3], pick: nil, pairing: pairing), [])

        // Alone, or with no live build-box beside it, the line shows.
        let alone = chips.filter { $0.source != .init(link: 1, host: "build-box") }
        XCTAssertEqual(MachineChips.unreachable(alone, live: [1, 3], pick: nil, pairing: pairing).map(\.name), ["build-box"])
        // A desk that is not live says nothing; a pick shows its own machine's line only.
        XCTAssertEqual(MachineChips.unreachable(alone, live: [1], pick: nil, pairing: pairing), [])
        XCTAssertEqual(MachineChips.unreachable(alone, live: [1, 3], pick: .own(3), pairing: pairing), [])
    }

    /// desk named build-box's keys while it reached it; now it does not, and laptop reaches a
    /// build-box with other keys: desk's line stays, since its build-box is another machine.
    func testAListingWithKnownKeysStillSaysItIsNotReachable() {
        var pairing = OnePairing()
        let reached = PhoneState(host: "desk", hosts: [own("desk"), PhoneHost(name: "build-box", hostKeys: [boxKey], reachable: true)])
        pairing.update([.init(link: 1, fingerprint: "SHA256:ZGVzaw", state: reached, live: true)])
        let lost = PhoneState(host: "desk", hosts: [own("desk"), PhoneHost(name: "build-box", reachable: false)])
        let laptop = PhoneState(host: "laptop", hosts: [own("laptop"), PhoneHost(name: "build-box", hostKeys: [otherKey], reachable: true)])
        pairing.update([
            .init(link: 1, fingerprint: "SHA256:ZGVzaw", state: lost, live: true),
            .init(link: 3, fingerprint: "SHA256:bGFwdG9w", state: laptop, live: true),
        ])
        XCTAssertTrue(pairing.knowsKeys(of: .init(link: 1, host: "build-box")))
        let chips = MachineChips.chips([
            .init(id: 1, label: "desk", live: true, list: true, hosts: lost.hosts),
            .init(id: 3, label: "laptop", live: true, list: true, hosts: laptop.hosts),
        ], pairing: pairing)
        XCTAssertEqual(MachineChips.unreachable(chips, live: [1, 3], pick: nil, pairing: pairing).map(\.label), ["build-box via desk"])
    }
}
