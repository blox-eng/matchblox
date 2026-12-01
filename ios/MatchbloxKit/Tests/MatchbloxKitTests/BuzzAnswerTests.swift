import UserNotifications
import XCTest
@testable import MatchbloxKit

final class BuzzAnswerTests: XCTestCase {
    private let answer = BuzzAnswer(
        pane: "%3", pid: 4242, start: 987654, sign: "5f0c2d9a7e31b864",
        approve: .init(n: 1, text: "Yes"),
        reject: .init(n: 0, text: ""),
        ticket: "c0ffee00c0ffee00c0ffee00c0ffee00")

    /// A notification answer types into the host's agent: iOS must ask for the unlock first, and
    /// the answer must never bring the app up on a phone that someone else holds.
    func testEveryAnswerActionNeedsTheUnlock() {
        XCTAssertEqual(BuzzAnswer.actions.map(\.choice), [.approve, .decline])
        for a in BuzzAnswer.actions {
            XCTAssertTrue(a.options.contains(.authenticationRequired), a.id)
            XCTAssertFalse(a.options.contains(.foreground), a.id)
            let built = a.notificationAction
            XCTAssertEqual(built.identifier, a.id)
            XCTAssertTrue(built.options.contains(.authenticationRequired), a.id)
            XCTAssertFalse(built.options.contains(.foreground), a.id)
        }
        XCTAssertEqual(BuzzAnswer.actions.map(\.title), ["Approve", "Decline"])
    }

    func testAnActionIdGivesItsChoiceAndNothingElseDoes() {
        for a in BuzzAnswer.actions { XCTAssertEqual(BuzzAnswer.choice(action: a.id), a.choice) }
        XCTAssertNil(BuzzAnswer.choice(action: UNNotificationDefaultActionIdentifier))
        XCTAssertNil(BuzzAnswer.choice(action: UNNotificationDismissActionIdentifier))
        XCTAssertNil(BuzzAnswer.choice(action: "approve"))
    }

    func testTheRequestLine() throws {
        let line = answer.requestLine(pick: .approve)
        XCTAssertEqual(line.last, UInt8(ascii: "\n"))
        XCTAssertEqual(line.filter { $0 == UInt8(ascii: "\n") }.count, 1)
        XCTAssertLessThanOrEqual(line.count, 4096)
        let obj = try XCTUnwrap(JSONSerialization.jsonObject(with: line) as? [String: Any])
        XCTAssertEqual(Set(obj.keys), ["ticket", "pane", "pid", "start", "n", "text", "sign"])
        XCTAssertEqual(obj["ticket"] as? String, "c0ffee00c0ffee00c0ffee00c0ffee00")
        XCTAssertEqual(obj["pane"] as? String, "%3")
        XCTAssertEqual(obj["pid"] as? Int, 4242)
        XCTAssertEqual(obj["start"] as? Int, 987654)
        XCTAssertEqual(obj["n"] as? Int, 1)
        XCTAssertEqual(obj["text"] as? String, "Yes")
        XCTAssertEqual(obj["sign"] as? String, "5f0c2d9a7e31b864")
    }

    func testADeclineThatIsEscSendsDigitZeroAndNoText() throws {
        let obj = try XCTUnwrap(JSONSerialization.jsonObject(with: answer.requestLine(pick: .decline)) as? [String: Any])
        XCTAssertEqual(obj["n"] as? Int, 0)
        XCTAssertEqual(obj["text"] as? String, "")
        XCTAssertEqual(obj["sign"] as? String, "5f0c2d9a7e31b864", "Esc goes through the same signature check")
    }

    func testTheAnswerTravelsInUserInfo() {
        let userInfo: [AnyHashable: Any] = [BuzzAnswer.userInfoKey: answer.userInfoValue]
        XCTAssertEqual(BuzzAnswer(userInfo: userInfo), answer)
        XCTAssertNil(BuzzAnswer(userInfo: [:]))
        XCTAssertNil(BuzzAnswer(userInfo: [BuzzAnswer.userInfoKey: "{\"pane\":\"%3\"}"]))
    }

    func testTheReplyIsTheFirstCompleteJSONLine() {
        XCTAssertEqual(BuzzAnswer.reply(in: Data("Welcome to ws-1\n{\"ok\":true}\n".utf8)), BuzzAnswer.Reply(ok: true, error: nil))
        let changed = BuzzAnswer.reply(in: Data("{\"ok\":false,\"error\":\"The question changed. Open the match to see it.\"}\n".utf8))
        XCTAssertEqual(changed, BuzzAnswer.Reply(ok: false, error: "The question changed. Open the match to see it."))
        XCTAssertNil(BuzzAnswer.reply(in: Data("{\"ok\":tr".utf8)), "half a line is no reply yet")
        XCTAssertNil(BuzzAnswer.reply(in: Data("Welcome\n".utf8)))
    }

    func testThePhoneSaysWhatHappened() {
        XCTAssertEqual(BuzzAnswer.result(.approve, name: "work-1 · desk"), "Approved: work-1 · desk")
        XCTAssertEqual(BuzzAnswer.result(.decline, name: "work-1 · desk"), "Declined: work-1 · desk")
    }

    func testTheNameIsWhoAsks() {
        XCTAssertEqual(BuzzAnswer.name(line: "work-1 · desk asks: \"Bash\""), "work-1 · desk")
        XCTAssertEqual(BuzzAnswer.name(line: "work-1 · hearth · desk asks: \"a: \\\"b\\\"\""), "work-1 · hearth · desk")
        XCTAssertEqual(BuzzAnswer.name(line: "work-1 · desk waits"), "work-1 · desk")
    }

    func testTheRegistrationSaysItAnswers() throws {
        let old: RegisterRequest = try PushFixture.load("register-request")
        XCTAssertFalse(old.answers, "a request with no answers field is an app that cannot answer")
        var now = old
        now.answers = true
        let obj = try XCTUnwrap(JSONSerialization.jsonObject(with: now.line) as? [String: Any])
        XCTAssertEqual(obj["answers"] as? Bool, true)
        XCTAssertEqual(try JSONDecoder().decode(RegisterRequest.self, from: now.line), now)
    }
}
