import CryptoKit
import XCTest
@testable import MatchbloxKit
import struct MatchbloxKit.Host

final class BuzzTests: XCTestCase {
    func testPreviewCarriesOnlyDisplayFields() throws {
        let text = #"{"title":"Tests","agent":"codex","machine":"desk","chain":"Release","ask":"Run checks?","lines":["Ready"],"answer":{"ticket":"private"}}"#
        let preview = try XCTUnwrap(BuzzPreview.read(text))
        XCTAssertEqual(preview.subtitle, "Release · desk")
        XCTAssertEqual(preview.lines, ["Ready"])
        XCTAssertFalse(String(decoding: try JSONEncoder().encode(preview), as: UTF8.self).contains("ticket"))
        XCTAssertNil(BuzzPreview.read("Earlier alert"))
    }

    struct Vector: Decodable {
        let privateKey: Data
        let plain: String
        let sealed: Data
        enum CodingKeys: String, CodingKey { case privateKey = "private_key", plain, sealed }
    }

    func testTheGoVectorOpens() throws {
        let v: Vector = try PushFixture.load("seal-vector")
        let key = try Curve25519.KeyAgreement.PrivateKey(rawRepresentation: v.privateKey)
        XCTAssertEqual(try openBuzz(v.sealed, key: key), v.plain)
    }

    func testATamperedBuzzIsRefused() throws {
        let v: Vector = try PushFixture.load("seal-vector")
        let key = try Curve25519.KeyAgreement.PrivateKey(rawRepresentation: v.privateKey)
        var bad = v.sealed
        bad[bad.count - 1] ^= 1
        XCTAssertThrowsError(try openBuzz(bad, key: key))
        XCTAssertThrowsError(try openBuzz(Data(repeating: 0, count: 10), key: key))
    }

    private func opened(_ vector: String) throws -> (body: String, link: URL, answer: BuzzAnswer?) {
        let v: Vector = try PushFixture.load(vector)
        let key = try Curve25519.KeyAgreement.PrivateKey(rawRepresentation: v.privateKey)
        return try XCTUnwrap(BuzzPayload.open(buzz(v.sealed, id: "6acdd60b1d88")) { try openBuzz($0, key: key) })
    }

    private func buzz(_ sealed: Data, id: Any? = nil) -> [AnyHashable: Any] {
        var b: [String: Any] = ["host": "f10f7812", "n": 3, "sealed": sealed.base64EncodedString()]
        b["id"] = id
        return ["buzz": b]
    }

    func testAnswerVectorOpens() throws {
        let got = try opened("answer-vector")
        XCTAssertEqual(got.body, "work-1 · desk asks: \"Bash\"")
        XCTAssertEqual(got.link.absoluteString, "matchblox://open?host=f10f7812&id=6acdd60b1d88")
        XCTAssertEqual(got.answer, BuzzAnswer(
            pane: "%3", pid: 4242, start: 917, sign: "5f0c2d9a7e31b864",
            approve: .init(n: 1, text: "Yes"),
            reject: .init(n: 3, text: "No, and tell the agent what to do differently"),
            ticket: "c0ffee00c0ffee00c0ffee00c0ffee00"))
    }

    func testAPlainLineStillOpens() throws {
        let v: Vector = try PushFixture.load("seal-vector")
        let got = try opened("seal-vector")
        XCTAssertEqual(got.body, v.plain)
        XCTAssertNil(got.answer)
    }

    func testAQuestionGetsThePlainCategory() throws {
        XCTAssertEqual(BuzzPayload.categoryIdentifier(try opened("seal-vector").answer), BuzzPayload.category)
        XCTAssertEqual(BuzzPayload.categoryIdentifier(try opened("answer-vector").answer), BuzzPayload.answerCategory)
        XCTAssertNotEqual(BuzzPayload.answerCategory, BuzzPayload.category)
    }

    /// A sealed JSON whose answer does not read still shows its line, with no actions.
    func testAnAnswerThatDoesNotReadIsNoAnswer() {
        let badAnswer = BuzzPayload.sealed("{\"line\":\"work-1 · desk asks\",\"answer\":{\"pane\":3}}")
        XCTAssertEqual(badAnswer.line, "work-1 · desk asks")
        XCTAssertNil(badAnswer.answer)
        let noAnswer = BuzzPayload.sealed("{\"line\":\"x\"}")
        XCTAssertEqual(noAnswer.line, "x")
        XCTAssertNil(noAnswer.answer)
        let notJSON = BuzzPayload.sealed("{not json")
        XCTAssertEqual(notJSON.line, "{not json")
        XCTAssertNil(notJSON.answer)
    }

    /// The id comes from a push: anything but a phone id gives the host's link, and in native
    /// mode that opens Needs you, never a session or the console.
    func testABadIDOpensNeedsYou() throws {
        let v: Vector = try PushFixture.load("seal-vector")
        let key = try Curve25519.KeyAgreement.PrivateKey(rawRepresentation: v.privateKey)
        let desk = Host(label: "desk", address: "desk.local", port: 22, user: "dev",
                        fingerprint: "SHA256:8Q94EgAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")
        let bad: [Any] = ["%3", "../../etc/pa", "A1B2C3D4E5F6", "6acdd60b1d8", "6acdd60b1d880", "",
                          "6acdd60b1d88&session=3", "6acdd60b1d88\n", 3]
        for id in bad {
            let userInfo = buzz(v.sealed, id: id)
            XCTAssertEqual(BuzzPayload.link(userInfo)?.absoluteString, "matchblox://open?host=f10f7812", "\(id)")
            let got = try XCTUnwrap(BuzzPayload.open(userInfo) { try openBuzz($0, key: key) }, "\(id)")
            XCTAssertEqual(got.link.absoluteString, "matchblox://open?host=f10f7812", "\(id)")
            var island = IslandState(host: "f10f7812", burn: 0, wait: 1, top: .init(n: 3, state: "waits", pct: 0), accounts: [], stoker: false)
            island.top?.id = id as? String
            XCTAssertEqual(IslandLook.link(island)?.absoluteString, "matchblox://open?host=f10f7812", "\(id)")

            var router = Router(first: .hosts)
            router.open(try XCTUnwrap(OpenLink(url: got.link)), hosts: [desk], raw: false)
            XCTAssertEqual(router.base, .needsYou, "\(id)")
            XCTAssertNil(router.session, "\(id)")
        }
    }

    func testLinksOpenByID() throws {
        var s = IslandState(host: "f10f7812", burn: 0, wait: 1, top: .init(n: 3, state: "waits", pct: 0, id: "11a43da8125d"), accounts: [], stoker: false)
        XCTAssertEqual(IslandLook.link(s)?.absoluteString, "matchblox://open?host=f10f7812&id=11a43da8125d")
        s.top?.id = nil
        XCTAssertEqual(IslandLook.link(s)?.absoluteString, "matchblox://open?host=f10f7812")

        let v: Vector = try PushFixture.load("seal-vector")
        let key = try Curve25519.KeyAgreement.PrivateKey(rawRepresentation: v.privateKey)
        let byID = try XCTUnwrap(BuzzPayload.open(buzz(v.sealed, id: "6acdd60b1d88")) { try openBuzz($0, key: key) })
        XCTAssertEqual(byID.link.absoluteString, "matchblox://open?host=f10f7812&id=6acdd60b1d88")
        let noID = try XCTUnwrap(BuzzPayload.open(buzz(v.sealed)) { try openBuzz($0, key: key) })
        XCTAssertEqual(noID.link.absoluteString, "matchblox://open?host=f10f7812")
    }

    /// The extension could not open the seal, so `userInfo["open"]` is absent: the app's tap
    /// still opens the session from the plain id.
    func testAFailedSealStillOpensByID() throws {
        let v: Vector = try PushFixture.load("seal-vector")
        let userInfo = buzz(v.sealed, id: "6acdd60b1d88")
        XCTAssertNil(BuzzPayload.open(userInfo) { _ in throw BuzzError.malformed })
        XCTAssertEqual(BuzzPayload.link(userInfo)?.absoluteString, "matchblox://open?host=f10f7812&id=6acdd60b1d88")
        XCTAssertNil(BuzzPayload.link(["aps": [:]]))
    }
}
