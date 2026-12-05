import XCTest
@testable import MatchbloxKit

final class OpenLinkTests: XCTestCase {
    /// A link is anyone's text: only 12 lowercase hex digits name a session, and only alone.
    func testOpenLinkReadsOnlyAPhoneID() throws {
        let link = try XCTUnwrap(OpenLink(url: URL(string: "matchblox://open?host=f10f7812&id=a1b2c3d4e5f6")!))
        XCTAssertEqual(link.host, "f10f7812")
        XCTAssertEqual(link.id, "a1b2c3d4e5f6")
        XCTAssertNil(link.session)
        XCTAssertEqual(link.url.absoluteString, "matchblox://open?host=f10f7812&id=a1b2c3d4e5f6")
        XCTAssertEqual(OpenLink(url: link.url), link)
        for s in [
            "matchblox://open?host=f10f7812&id=A1B2C3D4E5F6",
            "matchblox://open?host=f10f7812&id=%3",
            "matchblox://open?host=f10f7812&id=../../etc/pa",
            "matchblox://open?host=f10f7812&id=a1b2c3d4e5f",
            "matchblox://open?host=f10f7812&id=a1b2c3d4e5f60",
            "matchblox://open?host=f10f7812&id=",
            "matchblox://open?host=f10f7812&id",
            "matchblox://open?host=f10f7812&id=a1b2c3d4e5f6&id=a1b2c3d4e5f6",
            "matchblox://open?host=f10f7812&id=a1b2c3d4e5f6&session=3",
            "matchblox://open?host=f10f7812&id=a1b2c3d4e5f6&x=y",
            "matchblox://open?host=f10f7812&x=y",
        ] {
            XCTAssertNil(OpenLink(url: try XCTUnwrap(URL(string: s), s)), s)
        }
        XCTAssertNil(OpenLink(host: "f10f7812", id: "A1B2C3D4E5F6"))
        XCTAssertNil(OpenLink(host: "f10f7812", id: "a1b2c3d4e5f6", session: 3))
    }

    func testTheOpenLinkRoundTrips() throws {
        let link = try XCTUnwrap(OpenLink(host: "f10f7812", session: 12))
        XCTAssertEqual(link.url.absoluteString, "matchblox://open?host=f10f7812&session=12")
        let back = try XCTUnwrap(OpenLink(url: link.url))
        XCTAssertEqual(back, link)
    }

    /// A link with a host alone still reads: it opens Needs you, or the console in raw mode.
    func testAHostLinkRoundTrips() throws {
        let link = try XCTUnwrap(OpenLink(host: "f10f7812"))
        XCTAssertEqual(link.url.absoluteString, "matchblox://open?host=f10f7812")
        XCTAssertEqual(OpenLink(url: link.url), link)
        XCTAssertNil(link.session)
    }

    func testAnOpenLinkWithABadNumberIsRefused() {
        for s in [
            "matchblox://open?host=f10f7812&session=0",
            "matchblox://open?host=f10f7812&session=-1",
            "matchblox://open?host=f10f7812&session=x",
            "matchblox://open?host=f10f7812&session=",
            "matchblox://open?host=f10f7812&host=f10f7812",
            "matchblox://open?session=1",
            "matchblox://open?host=F10F7812&session=1",
            "matchblox://open?host=f10f781&session=1",
            "matchblox://open?host=f10f78123&session=1",
            "matchblox://open?host=g10f7812&session=1",
            "matchblox://close?host=f10f7812&session=1",
            "matchblox://open?host=f10f7812&session=012",
            "matchblox://open?host=f10f7812&session=99999999999999999999",
            "matchblox://open?host=f10f7812&session=1&x=y",
            "matchblox://open?host=f10f7812&session=1&session=2",
            "matchblox://open?host=f10f7812&host=f10f7812&session=1",
            "matchblox://open/extra?host=f10f7812&session=1",
            "https://open?host=f10f7812&session=1",
        ] {
            XCTAssertNil(OpenLink(url: URL(string: s)!), s)
        }
        XCTAssertNil(OpenLink(host: "f10f7812", session: 0))
        XCTAssertNil(OpenLink(host: "zz", session: 1))
    }

    /// A link may name the machine a desk relays the session to, and that it asks; a machine
    /// name ssh could read as an option, or one with no session, is refused.
    func testALinkNamesItsMachine() throws {
        let link = try XCTUnwrap(OpenLink(url: URL(string: "matchblox://open?host=f10f7812&id=a1b2c3d4e5f6&machine=build-box&ask=1")!))
        XCTAssertEqual(link.machine, "build-box")
        XCTAssertTrue(link.ask)
        XCTAssertEqual(OpenLink(url: link.url), link)
        let odd = try XCTUnwrap(OpenLink(host: "f10f7812", id: "a1b2c3d4e5f6", machine: "[fe80::1%eth0]"))
        XCTAssertEqual(OpenLink(url: odd.url), odd)
        for s in [
            "matchblox://open?host=f10f7812&machine=build-box",
            "matchblox://open?host=f10f7812&session=3&machine=build-box",
            "matchblox://open?host=f10f7812&ask=1",
            "matchblox://open?host=f10f7812&id=a1b2c3d4e5f6&ask=0",
            "matchblox://open?host=f10f7812&id=a1b2c3d4e5f6&ask",
            "matchblox://open?host=f10f7812&id=a1b2c3d4e5f6&machine=",
            "matchblox://open?host=f10f7812&id=a1b2c3d4e5f6&machine=-oProxyCommand",
            "matchblox://open?host=f10f7812&id=a1b2c3d4e5f6&machine=build%20box",
            "matchblox://open?host=f10f7812&id=a1b2c3d4e5f6&machine=a&machine=b",
        ] {
            XCTAssertNil(OpenLink(url: try XCTUnwrap(URL(string: s), s)), s)
        }
        XCTAssertNil(OpenLink.pushed(host: "f10f7812", id: "a1b2c3d4e5f6", machine: "-x")?.machine)
        XCTAssertEqual(OpenLink.pushed(host: "f10f7812", id: "a1b2c3d4e5f6", machine: "-x")?.id, "a1b2c3d4e5f6")
    }
}
