import CryptoKit
import XCTest
@testable import MatchbloxKit

final class BuzzTests: XCTestCase {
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
        let userInfo: [AnyHashable: Any] = ["buzz": ["host": "f10f7812", "n": 3, "sealed": v.sealed.base64EncodedString()]]
        return try XCTUnwrap(BuzzPayload.open(userInfo) { try openBuzz($0, key: key) })
    }

    func testAnswerVectorOpens() throws {
        let got = try opened("answer-vector")
        XCTAssertEqual(got.body, "work-1 · desk asks: \"Bash\"")
        XCTAssertEqual(got.link.absoluteString, "matchblox://open?host=f10f7812&session=3")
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
}
