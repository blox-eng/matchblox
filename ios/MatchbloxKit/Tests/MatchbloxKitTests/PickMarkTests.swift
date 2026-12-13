import XCTest
import MatchbloxKit

final class PickMarkTests: XCTestCase {
    private func asking(_ id: String, said: [String] = ["Which way?"], questions: [PhoneQuestion]? = nil) -> PhoneSession {
        let one = [PhoneQuestion(question: "Which way?", options: [
            PhoneOption(label: "Left"), PhoneOption(label: "Right"), PhoneOption(label: "Back"),
        ])]
        return PhoneSession(
            number: 3, pane: "%3", name: "ios-native-list", host: "desk", word: "idle",
            ask: PhoneAsk(id: id, questions: questions ?? one), said: said
        )
    }

    /// An act for a row on another machine names it, and the desk relays it there; an act for
    /// the desk's own row names no host at all, as an older desk expects.
    func testAnActForAnotherMachineNamesIt() throws {
        let relayed = PhoneAct(recID: "pick:%3", text: "{}", confirm: "y", host: "build-box")
        let body = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(relayed)) as? [String: Any])
        XCTAssertEqual(body["host"] as? String, "build-box")
        XCTAssertEqual(try JSONDecoder().decode(PhoneAct.self, from: JSONEncoder().encode(relayed)), relayed)

        let own = PhoneAct(recID: "pick:%3", text: "{}", confirm: "y")
        let ownBody = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(own)) as? [String: Any])
        XCTAssertNil(ownBody["host"])
        XCTAssertEqual(Set(ownBody.keys), ["rec_id", "text", "confirm"])
    }

    /// A hold, a snooze and a kill name the row's session by its phone id, and its machine once
    /// `send` sets it: the desk refuses a row act with no id. The text is what the desk takes
    /// from a phone: `on`/`off`, `15m`/`1h`/`asks`, and a kill's `anyway` with its confirm.
    func testARowActCarriesItsIDAndHost() throws {
        let s = PhoneSession(id: "36a41287087d", pane: "%4", name: "api-fix", host: "build-box", word: "busy")
        var hold = PhoneAct.park(s, on: true)
        hold.host = s.answerHost
        let body = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(hold)) as? [String: Any])
        XCTAssertEqual(body["rec_id"] as? String, "park:%4")
        XCTAssertEqual(body["text"] as? String, "on")
        XCTAssertEqual(body["id"] as? String, "36a41287087d")
        XCTAssertEqual(body["host"] as? String, "build-box")
        XCTAssertEqual(try JSONDecoder().decode(PhoneAct.self, from: JSONEncoder().encode(hold)), hold)

        XCTAssertEqual(PhoneAct.park(s, on: false).text, "off")
        XCTAssertEqual(Snooze.allCases.map { PhoneAct.snooze(s, $0).text }, ["15m", "1h", "asks"])
        XCTAssertEqual(PhoneAct.snooze(s, .hour).recID, "snooze:%4")
        XCTAssertEqual(Snooze.allCases.map(\.label), ["15 min", "1 h", "Until it asks again"])

        let kill = PhoneAct.kill(s)
        XCTAssertEqual(kill.recID, "kill:%4")
        XCTAssertEqual(kill.confirm, "y")
        XCTAssertEqual(kill.text, "anyway")
        XCTAssertEqual(kill.id, "36a41287087d")
    }

    func testOneTapSendsNothing() {
        let s = asking("toolu_1")
        var mark = PickMark(session: s)
        XCTAssertEqual(mark.tap(option: 1, session: s), .marked)
        XCTAssertEqual(mark.marked, 1)
    }

    func testATapOnAnotherOptionMovesTheMark() {
        let s = asking("toolu_1")
        var mark = PickMark(session: s)
        XCTAssertEqual(mark.tap(option: 1, session: s), .marked)
        XCTAssertEqual(mark.tap(option: 2, session: s), .marked)
        XCTAssertEqual(mark.marked, 2)
        XCTAssertEqual(mark.tap(option: 1, session: s), .marked)
        XCTAssertEqual(mark.marked, 1)
    }

    func testTheSecondTapOnTheSameOptionSends() throws {
        let s = asking("toolu_1")
        var mark = PickMark(session: s)
        XCTAssertEqual(mark.tap(option: 1, session: s), .marked)
        guard case .send(let act) = mark.tap(option: 1, session: s) else {
            return XCTFail("the second tap on the same option sends")
        }
        XCTAssertEqual(act.recID, "pick:%3")
        XCTAssertEqual(act.confirm, "y")
        let answer = try JSONDecoder().decode(PhoneAnswer.self, from: Data(act.text.utf8))
        XCTAssertEqual(answer, PhoneAnswer(id: "toolu_1", choices: [PhoneChoice(picks: [1])]))

        let body = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(act)) as? [String: Any])
        XCTAssertEqual(body["rec_id"] as? String, "pick:%3")
        XCTAssertEqual(body["confirm"] as? String, "y")
        let text = try XCTUnwrap(body["text"] as? String)
        let parsed = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(text.utf8)) as? [String: Any])
        XCTAssertEqual(parsed["id"] as? String, "toolu_1")
        let choices = try XCTUnwrap(parsed["choices"] as? [[String: Any]])
        XCTAssertEqual(choices.count, 1)
        XCTAssertEqual(choices[0]["picks"] as? [Int], [1])

        XCTAssertNil(mark.marked)
    }

    /// The desk answers a pick only after its keys are typed, seconds later: until then the sheet
    /// shows the option on its way, and a third tap sends nothing more.
    func testASentOptionShowsAsSendingUntilItsResult() {
        let s = asking("toolu_1")
        var mark = PickMark(session: s)
        _ = mark.tap(option: 2, session: s)
        guard case .send = mark.tap(option: 2, session: s) else { return XCTFail("the second tap sends") }
        XCTAssertEqual(mark.sending, 2)
        XCTAssertNil(mark.marked)
        XCTAssertEqual(mark.tap(option: 2, session: s), .ignored)
        XCTAssertEqual(mark.tap(option: 1, session: s), .ignored)
        XCTAssertEqual(mark.sending, 2)
    }

    /// A refused send marks the option again, so a tap again sends again.
    func testARefusedSendMarksTheOptionAgain() {
        let s = asking("toolu_1")
        var mark = PickMark(session: s)
        _ = mark.tap(option: 2, session: s)
        _ = mark.tap(option: 2, session: s)
        mark.refused(option: 2, session: s)
        XCTAssertNil(mark.sending)
        XCTAssertEqual(mark.marked, 2)
        guard case .send = mark.tap(option: 2, session: s) else { return XCTFail("a tap again sends again") }
    }

    func testAMarkDiesWhenTheAskChanges() {
        var mark = PickMark(session: asking("toolu_1"))
        XCTAssertEqual(mark.tap(option: 1, session: asking("toolu_1")), .marked)
        let moved = asking("toolu_2", said: ["Tests pass.", "Ship it now?"])
        XCTAssertEqual(
            mark.tap(option: 1, session: moved),
            .gone("This question is gone. ios-native-list now says: Ship it now?")
        )
        XCTAssertNil(mark.marked)
        XCTAssertEqual(mark.tap(option: 1, session: moved), .gone("This question is gone. ios-native-list now says: Ship it now?"))
    }

    func testAMarkDiesWhenTheSessionNoLongerAsks() {
        var mark = PickMark(session: asking("toolu_1"))
        XCTAssertEqual(mark.tap(option: 2, session: asking("toolu_1")), .marked)
        var working = asking("toolu_1", said: ["Reading the list."])
        working.ask = nil
        working.busy = true
        working.word = "busy"
        XCTAssertEqual(mark.tap(option: 2, session: working), .gone("This question is gone. ios-native-list now says: Reading the list."))
    }

    func testAnOptionTheQuestionLacksSendsNothing() {
        let s = asking("toolu_1")
        var mark = PickMark(session: s)
        XCTAssertEqual(mark.tap(option: 4, session: s), .ignored)
        XCTAssertEqual(mark.tap(option: 0, session: s), .ignored)
        XCTAssertNil(mark.marked)
    }

    func testSeveralQuestionsOpenTheSession() {
        let q = PhoneQuestion(question: "Which?", options: [PhoneOption(label: "A"), PhoneOption(label: "B")])
        let multi = PhoneQuestion(question: "Which ones?", options: [PhoneOption(label: "A"), PhoneOption(label: "B")], multiSelect: true)
        XCTAssertTrue(PickMark.answerable(PhoneAsk(id: "toolu_1", questions: [q])))
        XCTAssertFalse(PickMark.answerable(PhoneAsk(id: "toolu_1", questions: [q, q])))
        XCTAssertFalse(PickMark.answerable(PhoneAsk(id: "toolu_1", questions: [multi])))
        XCTAssertFalse(PickMark.answerable(PhoneAsk(id: "toolu_1", questions: [])))

        let s = asking("toolu_1", questions: [q, q])
        var mark = PickMark(session: s)
        XCTAssertEqual(mark.tap(option: 1, session: s), .ignored)
        XCTAssertEqual(mark.tap(option: 1, session: s), .ignored)
    }

    /// The host typed nothing because the pane hid the question (copy mode, scrolled): the
    /// session still asks it, so the sheet keeps the mark and never says the question is gone.
    func testAPaneThatHidesTheQuestionKeepsTheMark() {
        let s = asking("toolu_1")
        var mark = PickMark(session: s)
        _ = mark.tap(option: 2, session: s)
        _ = mark.tap(option: 2, session: s)
        XCTAssertEqual(mark.notTyped(option: 2, session: s),
                       "The pane does not show the question now; nothing was typed. Tap again to send.")
        XCTAssertEqual(mark.marked, 2)
        XCTAssertNil(mark.sending)
    }

    func testAQuestionThatMovedOnIsGoneAfterTheSend() {
        let s = asking("toolu_1")
        var mark = PickMark(session: s)
        _ = mark.tap(option: 2, session: s)
        _ = mark.tap(option: 2, session: s)
        let next = asking("toolu_2", said: ["Now the tests?"])
        XCTAssertEqual(mark.notTyped(option: 2, session: next),
                       "This question is gone. ios-native-list now says: Now the tests?")
        XCTAssertNil(mark.marked)
        XCTAssertNil(mark.sending)
    }
}
