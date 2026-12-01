import XCTest
@testable import MatchbloxKit
import struct MatchbloxKit.Host

final class OpeningTests: XCTestCase {
    private func host(_ label: String) -> Host {
        Host(label: label, address: "\(label).local", port: 22, user: "dev", fingerprint: "SHA256:\(label)")
    }

    private func place() -> LastPlace {
        let name = "OpeningTests.\(UUID().uuidString)"
        return LastPlace(defaults: UserDefaults(suiteName: name)!)
    }

    func testFirstRoute() {
        XCTAssertEqual(Opening.first(hosts: [], last: place()), .hosts)
    }

    /// Needs you is the first screen for one paired host or several: their sessions on one screen.
    func testPairedHostsOpenOnNeedsYou() {
        XCTAssertEqual(Opening.first(hosts: [host("ws-1")], last: place()), .needsYou)
        XCTAssertEqual(Opening.first(hosts: [host("ws-1"), host("ws-2")], last: place()), .needsYou)
    }

    /// The owner relaunched Pocket and had to find the host and the session again: the console
    /// they left from opens again, on its session.
    func testRelaunchOpensTheConsoleLeftFrom() {
        let last = place()
        last.remember(.console(host("ws-2"), open: .number(17)))
        XCTAssertEqual(Opening.first(hosts: [host("ws-1"), host("ws-2")], last: last), .console(host("ws-2"), open: .number(17)))
        last.remember(.console(host("ws-1"), open: nil))
        XCTAssertEqual(Opening.first(hosts: [host("ws-1"), host("ws-2")], last: last), .console(host("ws-1"), open: nil))
    }

    /// A session with no number, opened by its id, opens again on that session, not the list.
    func testRelaunchKeepsASessionOpenedByID() {
        let last = place()
        last.remember(.console(host("ws-1"), open: .id("a1b2c3d4e5f6")))
        XCTAssertEqual(Opening.first(hosts: [host("ws-1")], last: last), .console(host("ws-1"), open: .id("a1b2c3d4e5f6")))
    }

    /// Try again on a host out of reach opens the session the owner tapped, not the list; another
    /// host's kept session never leaks to it.
    func testTryAgainOnReachKeepsTheSession() {
        let last = place()
        last.remember(.console(host("ws-1"), open: .id("a1b2c3d4e5f6")))
        last.remember(.reach(host("ws-1"), .unreachable))
        XCTAssertEqual(last.session(on: host("ws-1")), .id("a1b2c3d4e5f6"))
        XCTAssertNil(last.session(on: host("ws-2")))
    }

    /// A build before ids kept the session's number: the update still opens that session.
    func testRelaunchReadsANumberKeptByAnOlderBuild() {
        let defaults = UserDefaults(suiteName: "OpeningTests.\(UUID().uuidString)")!
        defaults.set("SHA256:ws-1", forKey: "pocket.last.host")
        defaults.set(4, forKey: "pocket.last.session")
        XCTAssertEqual(Opening.first(hosts: [host("ws-1")], last: LastPlace(defaults: defaults)), .console(host("ws-1"), open: .number(4)))
    }

    /// Back on Needs you or the hosts screen, the owner left the console: the next launch opens Needs you.
    func testLeavingTheConsoleForgetsIt() {
        for away in [Route.needsYou, .hosts] {
            let last = place()
            last.remember(.console(host("ws-1"), open: .number(3)))
            last.remember(away)
            XCTAssertEqual(Opening.first(hosts: [host("ws-1")], last: last), .needsYou)
        }
    }

    /// A host out of reach keeps the place: the next launch tries the same console again.
    func testAnUnreachableHostKeepsThePlace() {
        let last = place()
        last.remember(.console(host("ws-1"), open: .number(3)))
        last.remember(.reach(host("ws-1"), .unreachable))
        XCTAssertEqual(Opening.first(hosts: [host("ws-1")], last: last), .console(host("ws-1"), open: .number(3)))
    }

    /// A removed host and the demo never open at launch.
    func testARemovedHostOrTheDemoOpensNeedsYou() {
        let last = place()
        last.remember(.console(host("gone"), open: .number(2)))
        XCTAssertEqual(Opening.first(hosts: [host("ws-1")], last: last), .needsYou)
        let demo = place()
        demo.remember(.console(.demo, open: nil))
        XCTAssertEqual(Opening.first(hosts: [host("ws-1")], last: demo), .needsYou)
    }

    /// A host with no phone mode opens its console, as before, with the line that says what to update.
    func testFallbackRouteIsTheConsole() {
        XCTAssertEqual(Opening.fallback(host: host("desk")), .console(host("desk"), open: nil))
        XCTAssertEqual(Opening.fallbackLine(host: "desk", update: .host), "Update matchblox on desk for the native list")
        XCTAssertEqual(Opening.fallbackLine(host: "desk", update: .pocket), "Update Pocket for the native list of desk")
    }

    /// A tap on a card opens that session by its id when the host reads ids: the numbers stop
    /// at 9, and a card's number is not the island's. An older host gets the number, and a
    /// session with neither opens the console on its list.
    func testATappedSessionOpensByIDWhenTheHostReadsIDs() {
        let numbered = PhoneSession(id: "0826bd707857", number: 3, pane: "%1", name: "api", host: "desk", word: "idle")
        let past9 = PhoneSession(id: "1f2e3d4c5b6a", pane: "%12", name: "web", host: "desk", word: "idle")
        XCTAssertEqual(Opening.target(of: numbered, opensByID: true), .id("0826bd707857"))
        XCTAssertEqual(Opening.target(of: past9, opensByID: true), .id("1f2e3d4c5b6a"))
        XCTAssertEqual(Opening.target(of: numbered, opensByID: false), .number(3))
        XCTAssertNil(Opening.target(of: past9, opensByID: false))
        let noID = PhoneSession(pane: "%2", name: "old", host: "desk", word: "idle")
        XCTAssertNil(Opening.target(of: noID, opensByID: true))
    }

    /// The gate reads 12 lowercase hex digits as an id; anything else opens the plain console.
    func testTheConsoleCommandOpensASessionByID() {
        XCTAssertEqual(Opening.consoleCommand(host: host("desk"), open: .id("0826bd707857")), "matchblox console --open 0826bd707857")
        for bad in ["0826BD707857", "0826bd70785", "0826bd707857 ; x", ""] {
            XCTAssertEqual(Opening.consoleCommand(host: host("desk"), open: .id(bad)), "matchblox console", bad)
        }
    }

    func testConsoleOffersHostsForASingleHostToo() {
        // A single host used to have no way to be removed: the console offered
        // the Hosts screen (where a swipe removes one) only with two or more.
        // The console now offers it while any host is paired.
        XCTAssertTrue(Opening.consoleOffersHosts(hostCount: 1))
        XCTAssertTrue(Opening.consoleOffersHosts(hostCount: 2))
        XCTAssertFalse(Opening.consoleOffersHosts(hostCount: 0))
    }

    func testReconnectMessages() {
        XCTAssertEqual(Opening.message(for: .unreachable, host: "ws-1"), "Can't reach ws-1.")
        XCTAssertEqual(
            Opening.message(for: .hostKeyChanged, host: "ws-1"),
            "ws-1 has a new host key. Run matchblox pair on ws-1 again."
        )
        XCTAssertEqual(
            Opening.message(for: .refused, host: "ws-1"),
            "The key of this device no longer opens ws-1. Run matchblox pair on ws-1, then scan the new code."
        )
        XCTAssertEqual(
            Opening.message(for: .closed("x"), host: "ws-1"),
            "The connection to ws-1 closed. Tap Try again, or scan again."
        )
    }

    func testReconnectMessagesAreDistinct() {
        let failures: [ConnectFailure] = [.unreachable, .hostKeyChanged, .refused, .closed("x")]
        let messages = failures.map { Opening.message(for: $0, host: "ws-1") }
            + [Opening.removedNotice([host("ws-1")]), Opening.endedMessage(host: "ws-1"), Opening.stopsAtOnceMessage(host: "ws-1"),
               Opening.noAnswerMessage(host: "ws-1", retryIn: 10), Opening.noAnswerMessage(host: "ws-1", retryIn: nil)]
        XCTAssertEqual(Set(messages).count, messages.count)
        for message in messages {
            XCTAssertFalse(message.replacingOccurrences(of: "iPhone", with: "").lowercased().contains("phone"), message)
        }
    }

    func testRemovedNoticeNamesTheFix() {
        XCTAssertEqual(
            Opening.removedNotice([host("ws-1")]),
            "ws-1 is removed. Remove its key on the host with matchblox devices rm."
        )
    }

    func testRemovingTheDemoSaysNoKey() {
        XCTAssertEqual(Opening.removedNotice([.demo]), "demo is removed.")
    }

    func testAMixedRemovalNamesOnlyTheRealHostsInTheKeySentence() {
        XCTAssertEqual(
            Opening.removedNotice([.demo, host("ws-1")]),
            "demo and ws-1 are removed. Remove ws-1's key on the host with matchblox devices rm."
        )
        XCTAssertEqual(
            Opening.removedNotice([.demo, host("ws-1"), host("ws-2")]),
            "demo, ws-1 and ws-2 are removed. Remove the keys of ws-1 and ws-2 on those hosts with matchblox devices rm."
        )
    }

    func testClosedMessageHidesTheDebugText() {
        let debug = "NWError: POSIX 54 secret-detail"
        let message = Opening.message(for: .closed(debug), host: "ws-1")
        XCTAssertFalse(message.contains(debug))
        XCTAssertTrue(message.hasSuffix("."))
        XCTAssertNotEqual(message, Pairing.message(for: .closed(debug), host: "ws-1", address: "ws-1.local"))
    }

    func testReconnectRefusedIsNotCodeUsed() {
        XCTAssertNotEqual(
            Opening.message(for: .refused, host: "ws-1"),
            Pairing.message(for: .refused, host: "ws-1", address: "ws-1.local")
        )
    }

    /// A feed stops only on what the person must fix, and the line says the fix.
    func testFeedStopLines() {
        XCTAssertEqual(Opening.feedStopLine(.hostKeyChanged, host: "desk"),
                       "desk has a new host key. Run matchblox pair on desk again.")
        XCTAssertEqual(Opening.feedStopLine(.refused, host: "desk"),
                       "The key of this device no longer opens desk. Run matchblox pair on desk, then scan the new code.")
        XCTAssertEqual(Opening.feedStopLine(.unreachable, host: "build-box"),
                       "Can't reach build-box. Open it to check its address, then tap Try again.")
    }
}
