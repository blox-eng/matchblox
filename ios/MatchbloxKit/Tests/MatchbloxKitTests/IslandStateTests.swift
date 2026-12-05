import XCTest
@testable import MatchbloxKit

final class IslandStateTests: XCTestCase {
    func testTheStateReadsTheFixture() throws {
        let s: IslandState = try PushFixture.load("content-state")
        XCTAssertEqual(s.host, "f10f7812")
        XCTAssertEqual(s.burn, 2)
        XCTAssertEqual(s.wait, 1)
        XCTAssertEqual(s.waitAt, ISO8601DateFormatter().date(from: "2026-10-21T15:00:00Z"))
        XCTAssertEqual(s.top?.n, 3)
        XCTAssertEqual(s.top?.state, "waits")
        XCTAssertEqual(s.top?.pct, 45)
        XCTAssertEqual(s.top?.out, ISO8601DateFormatter().date(from: "2026-10-21T16:40:00Z"))
        XCTAssertEqual(s.accounts.count, 2)
        XCTAssertEqual(s.accounts[0].windows.map(\.name), ["5h", "wk"])
        XCTAssertNil(s.accounts[0].runsOut)
        XCTAssertTrue(s.accounts[0].lasts)
        XCTAssertNotNil(s.accounts[1].runsOut)
        XCTAssertTrue(s.stoker)
        let again = try IslandJSON.decoder.decode(IslandState.self, from: IslandJSON.encoder.encode(s))
        XCTAssertEqual(again, s)
    }

    /// ActivityKit decodes a content state with its own plain JSONDecoder; the host's
    /// RFC 3339 dates have to read with it, and encode back to what the host sends.
    func testAPlainDecoderReadsTheHostsDates() throws {
        let raw = try PushFixture.data("content-state")
        let s = try JSONDecoder().decode(IslandState.self, from: raw)
        XCTAssertEqual(s, try PushFixture.load("content-state", as: IslandState.self))
        XCTAssertEqual(s.waitAt, ISO8601DateFormatter().date(from: "2026-10-21T15:00:00Z"))
        XCTAssertEqual(s.top?.out, ISO8601DateFormatter().date(from: "2026-10-21T16:40:00Z"))
        XCTAssertEqual(s.accounts[0].windows[0].resets, ISO8601DateFormatter().date(from: "2026-10-21T17:00:00Z"))
        XCTAssertEqual(s.accounts[1].runsOut, ISO8601DateFormatter().date(from: "2026-10-21T16:15:00Z"))
        // A plain encoder writes what Go sends.
        let back = try JSONEncoder().encode(s)
        let want = try JSONSerialization.jsonObject(with: raw) as! NSDictionary
        let got = try JSONSerialization.jsonObject(with: back) as! NSDictionary
        XCTAssertEqual(got, want)
        // Whatever strategy a decoder has, the dates read the same.
        let iso = JSONDecoder(); iso.dateDecodingStrategy = .secondsSince1970
        XCTAssertEqual(try iso.decode(IslandState.self, from: raw), s)
        // A fraction, as Go writes one, survives the round trip.
        var f = s; f.waitAt = Date(timeIntervalSince1970: 1_792_594_800.25)
        XCTAssertEqual(try JSONDecoder().decode(IslandState.self, from: JSONEncoder().encode(f)), f)
        // A number reads too (seconds since 1970).
        let n = try JSONDecoder().decode(WindowUse.self, from: Data(#"{"name":"5h","pct":3,"resets":1792594800}"#.utf8))
        XCTAssertEqual(n.resets, Date(timeIntervalSince1970: 1_792_594_800))
    }

    /// OpenCode's plugin reports `waiting` and `retry` (owner, 2026-11-13: "Allow them"). The
    /// phone never reads an agent's status: the host counts a wait as `wait` and a retry as
    /// `burn`, and names the top's state in its own words. A word the phone does not know
    /// still decodes, and the island draws it quiet.
    func testAStateWordThePhoneDoesNotKnowStillDecodes() throws {
        for word in ["waiting", "retry"] {
            let raw = #"{"host":"f10f7812","burn":1,"wait":1,"top":{"n":3,"state":"\#(word)","pct":0},"accounts":[],"stoker":false}"#
            let s = try JSONDecoder().decode(IslandState.self, from: Data(raw.utf8))
            XCTAssertEqual(s.top?.state, word)
            XCTAssertEqual(s.burn, 1)
            XCTAssertEqual(s.wait, 1)
            XCTAssertEqual(IslandLook.state(s.top), .quiet, word)
        }
    }

    func testTheRegisterTypesReadTheFixtures() throws {
        let r: RegisterRequest = try PushFixture.load("register-request")
        // Grants are keyed as the host's Sender looks them up: "<kind>:<target>".
        XCTAssertEqual(r.grants[Relay.grantKey("device", r.deviceToken)], "Z3JhbnQtb25l")
        XCTAssertEqual(r.grants[Relay.grantKey("start", "6162636465666768")], "Z3JhbnQtdHdv")
        XCTAssertEqual(r.grants[Relay.grantKey("channel", "Y2hhbm5lbC0x")], "Z3JhbnQtdGhyZWU=")
        XCTAssertEqual(r.notifyKey.count, 32)
        XCTAssertTrue(r.buzz)
        XCTAssertEqual(r.island?.startToken, "6162636465666768")
        let again = try IslandJSON.decoder.decode(RegisterRequest.self, from: IslandJSON.encoder.encode(r))
        XCTAssertEqual(again, r)
        let p: RegisterReply = try PushFixture.load("register-reply")
        XCTAssertTrue(p.ok)
        XCTAssertEqual(p.sessions[3], "e5f6a7b8")
        XCTAssertEqual(p.accounts[2], "0a1b2c3d")
        let b: BuzzEvent = try PushFixture.load("buzz")
        XCTAssertEqual(b.n, 3)
        XCTAssertEqual(b.sealed.count, 32)
    }

    /// The island and the buzz name their session by its phone id in the plain, so a tap opens
    /// it even when the seal does not open.
    func testIslandAndBuzzVectorsCarryTheID() throws {
        let s: IslandState = try PushFixture.load("content-state")
        XCTAssertEqual(s.top?.id, "11a43da8125d")
        XCTAssertEqual(s.needs.first?.id, "11a43da8125d")
        let b: BuzzEvent = try PushFixture.load("buzz")
        XCTAssertEqual(b.id, "6acdd60b1d88")
    }

    /// An older desk names no machine and no ask: its top and rows are its own, and a tap opens
    /// the session by its id.
    func testAnOldIslandStateWithoutHostDecodes() throws {
        let s: IslandState = try PushFixture.load("content-state")
        XCTAssertEqual(s.top?.host, "")
        XCTAssertEqual(s.top?.asks, false)
        XCTAssertEqual(s.needs.first?.host, "")
        let again = String(decoding: try IslandJSON.encoder.encode(s), as: UTF8.self)
        XCTAssertFalse(again.contains("\"host\":\"\""), again)
        XCTAssertFalse(again.contains("asks"), again)
        XCTAssertEqual(IslandLook.link(s)?.absoluteString, "matchblox://open?host=f10f7812&id=11a43da8125d")
    }

    /// The desk's top and rows name their machine, and the top whether it asks.
    func testTheTopAndRowsNameTheirMachine() throws {
        let raw = Data(#"{"host":"f10f7812","burn":0,"wait":1,"accounts":[],"stoker":false,"need":1,"top":{"n":3,"state":"waits","pct":0,"id":"11a43da8125d","host":"build-box","asks":true},"needs":[{"n":3,"kind":"question","id":"11a43da8125d","host":"build-box"}]}"#.utf8)
        let s = try JSONDecoder().decode(IslandState.self, from: raw)
        XCTAssertEqual(s.top?.host, "build-box")
        XCTAssertEqual(s.top?.asks, true)
        XCTAssertEqual(s.needs.first?.host, "build-box")
        XCTAssertEqual(try JSONDecoder().decode(IslandState.self, from: IslandJSON.encoder.encode(s)), s)
    }

    func testHost8MatchesGo() throws {
        struct Row: Decodable { let fingerprint: String; let host8: String }
        let rows: [Row] = try PushFixture.load("host8")
        XCTAssertFalse(rows.isEmpty)
        for r in rows { XCTAssertEqual(host8(r.fingerprint), r.host8) }
        XCTAssertEqual(host8("nope"), "")
    }
}
