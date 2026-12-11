import XCTest
@testable import MatchbloxKit
import struct MatchbloxKit.Host

final class RouterTests: XCTestCase {
    /// `host8` of this fingerprint is `f10f7812`, the host a link names.
    private let desk = Host(label: "desk", address: "desk.local", port: 22, user: "dev",
                            fingerprint: "SHA256:8Q94EgAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")
    private let buildBox = Host(label: "build-box", address: "build-box.local", port: 22, user: "dev",
                                fingerprint: "SHA256:build-box")
    private var api: SessionTarget { SessionTarget(host: desk, id: "a1b2c3d4e5f6", name: "api") }
    private var web: SessionTarget { SessionTarget(host: desk, id: "0a0b0c0d0e0f", name: "web") }

    private func link(id: String? = nil, session: Int? = nil) throws -> OpenLink {
        try XCTUnwrap(OpenLink(host: "f10f7812", id: id, session: session))
    }

    func testOpeningAnotherSessionReplacesTheFirst() {
        var router = Router(first: .needsYou)
        router.open(api, from: .needsYou, raw: false)
        router.open(web, from: .needsYou, raw: false)
        XCTAssertEqual(router.session, SessionPlace(target: web, from: .needsYou))
    }

    func testCardOpensFromNeedsYou() {
        var router = Router(first: .needsYou)
        router.open(api, from: .needsYou, raw: false)
        XCTAssertEqual(router.session, SessionPlace(target: api, from: .needsYou))
        router.back()
        XCTAssertNil(router.session)
        XCTAssertEqual(router.base, .needsYou)
    }

    /// BOX from a session lays the box over it, and `‹` finds the session as it was: the same
    /// open, so its stream is not opened again. The Live Activity steps back to the box first.
    /// The Stoker screen opens over a session as the Live Activity does, and back finds the
    /// session as it was.
    func testTheStokerOpensOverASessionAndBackFindsIt() {
        var router = Router(first: .needsYou)
        router.open(api, from: .needsYou, raw: false)
        router.box()
        router.go(.stoker)
        XCTAssertEqual(router.layer, .stoker)
        XCTAssertEqual(router.session?.target, api)
        router.back()
        XCTAssertEqual(router.layer, .home)
        router.back()
        XCTAssertNil(router.layer)
        XCTAssertEqual(router.session?.target, api)
    }

    func testTheStokerFromHomeIsItsOwnScreen() {
        var router = Router(first: .hosts)
        router.go(.stoker)
        XCTAssertEqual(router.base, .stoker)
        XCTAssertNil(router.layer)
    }

    func testBoxFromASessionGoesBackToIt() {
        var router = Router(first: .needsYou)
        router.open(api, from: .needsYou, raw: false)
        let opens = router.opens
        router.box()
        XCTAssertEqual(router.layer, .home)
        XCTAssertEqual(router.session?.target, api)
        router.go(.island)
        XCTAssertEqual(router.layer, .island)
        XCTAssertEqual(router.session?.target, api)
        router.back()
        XCTAssertEqual(router.layer, .home)
        router.back()
        XCTAssertNil(router.layer)
        XCTAssertEqual(router.session?.target, api)
        XCTAssertEqual(router.opens, opens)
        router.back()
        XCTAssertNil(router.session)
        XCTAssertEqual(router.base, .needsYou)

        router.open(api, from: .needsYou, raw: false)
        router.box()
        router.go(.needsYou)
        XCTAssertNil(router.session)
        XCTAssertNil(router.layer)
        XCTAssertEqual(router.base, .needsYou)
    }

    func testBoxWithNoSessionOpensHome() {
        var router = Router(first: .needsYou)
        router.box()
        XCTAssertEqual(router.base, .hosts)
        XCTAssertNil(router.session)
        XCTAssertNil(router.layer)
    }

    /// The session a link names, which the app opens once nothing covers Needs you.
    func testALinkNamesItsSession() throws {
        XCTAssertEqual(Router.target(of: try link(id: api.id), hosts: [buildBox, desk]),
                       SessionTarget(host: desk, id: api.id, name: ""))
        XCTAssertNil(Router.target(of: try link(), hosts: [desk]))
        XCTAssertNil(Router.target(of: try link(session: 2), hosts: [desk]))
        XCTAssertNil(Router.target(of: try link(id: api.id), hosts: [buildBox]))
    }

    func testASecondTapOnTheSameBuzzOpensAgain() throws {
        var router = Router(first: .hosts)
        let buzz = try link(id: api.id)
        router.open(buzz, hosts: [desk], raw: false)
        XCTAssertEqual(router.opens, 1)
        XCTAssertEqual(router.session?.target.id, api.id)
        XCTAssertEqual(router.base, .needsYou)
        router.open(buzz, hosts: [desk], raw: false)
        XCTAssertEqual(router.opens, 2)
        XCTAssertEqual(router.session?.target.id, api.id)
        XCTAssertEqual(router.session?.from, .needsYou)
    }

    func testRawConsoleOpensTheConsoleOnItsList() throws {
        let suite = "RouterTests.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let raw = RawConsole(defaults: defaults)
        XCTAssertFalse(raw.on)

        let links = try [link(id: api.id), link(session: 3), link()]
        func everyOpen() -> [Router] {
            var routers = [Router(first: .session(desk, id: api.id, name: ""), raw: raw.on)]
            var card = Router(first: .needsYou)
            card.open(api, from: .needsYou, raw: raw.on)
            routers.append(card)
            for link in links {
                var router = Router(first: .needsYou)
                router.open(link, hosts: [desk], raw: raw.on)
                routers.append(router)
            }
            return routers
        }

        for router in everyOpen() {
            if case .console = router.base { XCTFail("native mode showed the console: \(router.base)") }
        }
        raw.on = true
        XCTAssertTrue(RawConsole(defaults: defaults).on)
        for router in everyOpen() {
            XCTAssertEqual(router.base, .console(desk))
            XCTAssertNil(router.session)
        }
    }

    func testAFirstRouteThatIsASessionOpensOverNeedsYou() {
        var router = Router(first: .session(desk, id: api.id, name: ""))
        XCTAssertEqual(router.base, .needsYou)
        XCTAssertEqual(router.session, SessionPlace(target: SessionTarget(host: desk, id: api.id, name: ""), from: .needsYou))
        router.back()
        XCTAssertEqual(router.base, .needsYou)
        XCTAssertNil(router.session)
    }

    func testBuzzWhileHomeIsOverTheRawConsole() throws {
        var router = Router(first: .console(desk), raw: true)
        router.box()
        XCTAssertEqual(router.layer, .home)
        router.go(.island)
        XCTAssertEqual(router.layer, .island)
        XCTAssertEqual(router.base, .console(desk))
        router.back()
        XCTAssertEqual(router.layer, .home)

        router.open(try link(id: api.id), hosts: [desk, buildBox], raw: true)
        XCTAssertEqual(router.base, .console(desk))
        XCTAssertNil(router.layer)
        XCTAssertNil(router.session)
    }

    /// A link and the kept place carry no name; the feed of that computer gives it.
    func testALinkTakesItsNameFromTheFeed() throws {
        var router = Router(first: .needsYou)
        router.open(try link(id: api.id), hosts: [desk], raw: false)
        XCTAssertEqual(router.session?.target.name, "")
        let feed = [
            PhoneSession(id: web.id, pane: "%2", name: "web", host: "desk", word: "idle"),
            PhoneSession(id: api.id, pane: "%1", name: "api", host: "desk", word: "idle"),
        ]
        router.named(feed, on: buildBox)
        XCTAssertEqual(router.session?.target.name, "")
        router.named(feed, on: desk)
        XCTAssertEqual(router.session?.target.name, "api")
    }
}
