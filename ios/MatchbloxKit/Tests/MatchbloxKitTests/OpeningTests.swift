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

    /// The defaults keep where Pocket was, never what the agent is called.
    func testLastPlaceKeepsOnlyHostAndID() throws {
        let name = "OpeningTests.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: name))
        defer { defaults.removePersistentDomain(forName: name) }
        let desk = host("desk")
        LastPlace(defaults: defaults).remember(.session(desk, id: "a1b2c3d4e5f6", name: "api"))
        let kept = defaults.dictionaryRepresentation().filter { $0.key.hasPrefix("pocket.") }.mapValues { "\($0)" }
        XCTAssertEqual(kept, ["pocket.last.host": desk.fingerprint, "pocket.last.id": "a1b2c3d4e5f6"])
        XCTAssertEqual(Opening.first(hosts: [desk], last: LastPlace(defaults: defaults), raw: false), .session(desk, id: "a1b2c3d4e5f6", name: ""))
    }

    /// An older link names a session by number: no number opens a session any more (the owner,
    /// 2026-12-02), so it opens Needs you on that host's sessions.
    func testANumberOnlyLinkOpensNeedsYou() throws {
        let desk = Host(label: "desk", address: "desk.local", port: 22, user: "dev",
                        fingerprint: "SHA256:8Q94EgAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")
        let link = try XCTUnwrap(OpenLink(url: URL(string: "matchblox://open?host=f10f7812&session=3")!))
        XCTAssertNil(link.id)
        var router = Router(first: .hosts)
        router.open(link, hosts: [desk], raw: false)
        XCTAssertEqual(router.base, .needsYou)
        XCTAssertNil(router.session)
        let byID = try XCTUnwrap(OpenLink(host: "f10f7812", id: "a1b2c3d4e5f6"))
        router.open(byID, hosts: [desk], raw: false)
        XCTAssertEqual(router.session?.target, SessionTarget(host: desk, id: "a1b2c3d4e5f6", name: ""))
    }

    func testFirstRoute() {
        XCTAssertEqual(Opening.first(hosts: [], last: place(), raw: false), .hosts)
    }

    /// Needs you is the first screen for one paired host or several: their sessions on one screen.
    func testPairedHostsOpenOnNeedsYou() {
        XCTAssertEqual(Opening.first(hosts: [host("ws-1")], last: place(), raw: false), .needsYou)
        XCTAssertEqual(Opening.first(hosts: [host("ws-1"), host("ws-2")], last: place(), raw: false), .needsYou)
    }

    /// The owner relaunched Pocket and had to find the host again: with `Raw console` on, the
    /// console they left from opens again, on its list, as does the computer of a kept session.
    /// Off, no launch shows the console.
    func testRelaunchOpensTheConsoleLeftFromOnlyInRawMode() {
        let hosts = [host("ws-1"), host("ws-2")]
        let last = place()
        last.remember(.console(host("ws-2")))
        XCTAssertEqual(Opening.first(hosts: hosts, last: last, raw: true), .console(host("ws-2")))
        XCTAssertEqual(Opening.first(hosts: hosts, last: last, raw: false), .needsYou)
        last.remember(.session(host("ws-1"), id: "a1b2c3d4e5f6", name: "api"))
        XCTAssertEqual(Opening.first(hosts: hosts, last: last, raw: true), .console(host("ws-1")))
    }

    /// Back on Needs you or the hosts screen, the owner left the console: the next launch opens Needs you.
    func testLeavingTheConsoleForgetsIt() {
        for away in [Route.needsYou, .hosts] {
            let last = place()
            last.remember(.console(host("ws-1")))
            last.remember(away)
            XCTAssertEqual(Opening.first(hosts: [host("ws-1")], last: last, raw: true), .needsYou)
        }
    }

    /// The Stoker screen is never kept: a microphone screen must not open by itself at launch,
    /// and the place before it stays (design/0022).
    func testTheStokerIsNeverTheOpeningPlace() {
        let fresh = place()
        fresh.remember(.stoker)
        XCTAssertEqual(Opening.first(hosts: [host("ws-1")], last: fresh, raw: false), .needsYou)
        let kept = place()
        kept.remember(.console(host("ws-1")))
        kept.remember(.stoker)
        XCTAssertEqual(Opening.first(hosts: [host("ws-1")], last: kept, raw: true), .console(host("ws-1")))
    }

    /// A host out of reach keeps the place: the next launch tries the same console again.
    func testAnUnreachableHostKeepsThePlace() {
        let last = place()
        last.remember(.console(host("ws-1")))
        last.remember(.reach(host("ws-1"), .unreachable))
        XCTAssertEqual(Opening.first(hosts: [host("ws-1")], last: last, raw: true), .console(host("ws-1")))
    }

    /// A removed host and the demo never open at launch.
    func testARemovedHostOrTheDemoOpensNeedsYou() {
        let last = place()
        last.remember(.console(host("gone")))
        XCTAssertEqual(Opening.first(hosts: [host("ws-1")], last: last, raw: true), .needsYou)
        let demo = place()
        demo.remember(.console(.demo))
        XCTAssertEqual(Opening.first(hosts: [host("ws-1")], last: demo, raw: true), .needsYou)
    }

    /// A host with no phone mode opens its console, as before, with the line that says what to update.
    func testFallbackRouteIsTheConsole() {
        XCTAssertEqual(Opening.fallback(host: host("desk")), .console(host("desk")))
        XCTAssertEqual(Opening.fallbackLine(host: "desk", update: .host), "Update matchblox on desk for the native list")
        XCTAssertEqual(Opening.fallbackLine(host: "desk", update: .pocket), "Update Pocket for the native list of desk")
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
               Opening.silentMessage(host: "ws-1")]
        XCTAssertEqual(Set(messages).count, messages.count)
        for message in messages {
            XCTAssertFalse(message.replacingOccurrences(of: "iPhone", with: "").lowercased().contains("phone"), message)
        }
    }

    /// A console that opens and draws nothing left a blank screen with no way out but the host.
    func testSilentMessageNamesTheFix() {
        XCTAssertEqual(
            Opening.silentMessage(host: "ws-1"),
            "matchblox console on ws-1 opened but shows nothing. Tap Try again."
        )
        XCTAssertEqual(Opening.firstDrawWait, .seconds(15))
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

    /// A computer that cannot stream a session names the side to update.
    func testUpdateLines() {
        XCTAssertEqual(Opening.updateLine(host: "desk", need: .matchblox), "Update matchblox on desk to open sessions in Pocket")
        XCTAssertEqual(Opening.updateLine(host: "desk", need: .tmux), "Update tmux on desk to 3.2 or later to open sessions in Pocket")
        XCTAssertEqual(Opening.updateLine(host: "desk", need: .pocket), "Update Pocket to open sessions on desk")
    }
}
