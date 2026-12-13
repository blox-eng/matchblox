import XCTest
@testable import MatchbloxKit

final class StokerAnswerTests: XCTestCase {
    private let now = Date(timeIntervalSince1970: 1_800_000_000)
    private let utc = TimeZone(identifier: "UTC")!
    private let gb = Locale(identifier: "en_GB")

    private func waiting(_ name: String, host: String = "desk", pane: String) -> PhoneSession {
        PhoneSession(pane: pane, name: name, host: host, word: "idle", group: "NEEDS YOU", asks: true)
    }

    private func say(_ question: String, _ states: [PhoneState]) -> String {
        StokerAnswer.answer(to: question, states: states, now: now, locale: gb, timeZone: utc)
    }

    func testWhoWaitsNamesTheWaiting() {
        let state = PhoneState(host: "desk", sessions: [
            waiting("api-tests", pane: "%1"),
            waiting("release", pane: "%2"),
            PhoneSession(pane: "%3", name: "docs", host: "desk", word: "busy", busy: true, group: "WORKING"),
        ])
        XCTAssertEqual(say("who waits for me", [state]), "Two sessions wait for you: api-tests and release.")
    }

    func testOneWaits() {
        let state = PhoneState(host: "desk", sessions: [waiting("api-tests", pane: "%1")])
        XCTAssertEqual(say("who's waiting", [state]), "One session waits for you: api-tests.")
    }

    func testWhoWaitsCapsAtThree() {
        let state = PhoneState(host: "desk", sessions: (1...5).map { waiting("s\($0)", pane: "%\($0)") })
        XCTAssertEqual(say("who waits", [state]), "Five sessions wait for you: s1, s2, s3 and 2 more.")
    }

    func testNobodyWaits() {
        let state = PhoneState(host: "desk", sessions: [
            PhoneSession(pane: "%1", name: "docs", host: "desk", word: "busy", busy: true, group: "WORKING"),
        ])
        XCTAssertEqual(say("anyone need me", [state]), "Nobody waits for you.")
    }

    func testAnOlderDeskStillCountsAnAsk() {
        let state = PhoneState(host: "desk", sessions: [PhoneSession(pane: "%1", name: "old", host: "desk", word: "idle", asks: true)])
        XCTAssertEqual(say("who waits", [state]), "One session waits for you: old.")
    }

    func testTheSameSessionFromTwoLinksCountsOnce() {
        let a = PhoneState(host: "desk", sessions: [waiting("api-tests", host: "build-box", pane: "%1")])
        let b = PhoneState(host: "laptop", sessions: [waiting("api-tests", host: "build-box", pane: "%1")])
        XCTAssertEqual(say("who waits", [a, b]), "One session waits for you: api-tests.")
    }

    func testLimitsNameTheBusiestWindow() {
        let resets = now.addingTimeInterval(3 * 3600)
        let state = PhoneState(host: "desk",
                               meters: [PhoneMeter(account: "work", window: "wk", percent: 30),
                                        PhoneMeter(account: "work", window: "5h", percent: 72, resets: resets)])
        let f = DateFormatter()
        f.locale = gb
        f.timeZone = utc
        f.dateStyle = .none
        f.timeStyle = .short
        XCTAssertEqual(say("my limits", [state]),
                       "Your busiest window is the 5-hour one at 72 %. It resets at \(f.string(from: resets)).")
    }

    func testLimitsReadEveryMachine() {
        let state = PhoneState(host: "desk",
                               meters: [PhoneMeter(account: "work", window: "5h", percent: 10)],
                               hosts: [PhoneHost(name: "build-box", reachable: true,
                                                 meters: [PhoneMeter(account: "home", window: "wk", percent: 88)])])
        XCTAssertEqual(say("how much is left", [state]), "Your busiest window is the weekly one at 88 %.")
    }

    func testNoMeterIsNotAZero() {
        let state = PhoneState(host: "desk", sessions: [waiting("a", pane: "%1")])
        XCTAssertEqual(say("usage", [state]), "Your machines report no limits right now.")
    }

    func testSessionsCount() {
        var sessions: [PhoneSession] = []
        for i in 1...4 { sessions.append(PhoneSession(pane: "%\(i)", name: "w\(i)", host: "desk", word: "busy", busy: true, group: "WORKING")) }
        sessions.append(waiting("a", host: "build-box", pane: "%5"))
        sessions.append(waiting("b", host: "build-box", pane: "%6"))
        for i in 7...9 { sessions.append(PhoneSession(pane: "%\(i)", name: "q\(i)", host: "laptop", word: "idle", group: "QUIET")) }
        let state = PhoneState(host: "desk", sessions: sessions)
        XCTAssertEqual(say("how are my sessions", [state]), "9 sessions on 3 machines. 4 work, 2 wait for you, 3 rest.")
    }

    func testOneSessionOneMachine() {
        let state = PhoneState(host: "desk", sessions: [PhoneSession(pane: "%1", name: "w", host: "desk", word: "busy", busy: true, group: "WORKING")])
        XCTAssertEqual(say("how did the night go", [state]), "1 session on 1 machine. 1 works, 0 wait for you, 0 rest.")
    }

    func testNoMachineNeverInventsAZero() {
        for question in ["who waits", "my limits", "how are my sessions", "what's the weather"] {
            XCTAssertEqual(say(question, []), "I can't reach your machines right now.", question)
        }
    }

    func testUnknownQuestion() {
        let state = PhoneState(host: "desk")
        XCTAssertEqual(say("what's the weather", [state]),
                       "I can tell you who waits, your limits and your sessions. Orders come next.")
    }

    func testHostileSessionName() {
        let name = "evil\nname\u{7}" + String(repeating: "x", count: 300)
        let state = PhoneState(host: "desk", sessions: [waiting(name, pane: "%1")])
        let answer = say("who waits", [state])
        XCTAssertFalse(answer.unicodeScalars.contains { CharacterSet.controlCharacters.contains($0) }, answer)
        XCTAssertEqual(answer, "One session waits for you: evil name" + String(repeating: "x", count: 31) + "….")
    }

    func testQuestionWordsMatchLoosely() {
        let state = PhoneState(host: "desk", sessions: [waiting("a", pane: "%1")],
                               meters: [PhoneMeter(account: "w", window: "5h", percent: 5)])
        for q in ["Who's waiting?", "does anyone need me", "any waits"] {
            XCTAssertTrue(say(q, [state]).contains("wait for you") || say(q, [state]).contains("waits for you"), q)
        }
        for q in ["Limits", "how much is left?", "usage"] {
            XCTAssertTrue(say(q, [state]).hasPrefix("Your busiest window"), q)
        }
    }

    func testSomeoneWaitsCountsLikeTheAnswer() {
        let a = PhoneState(host: "desk", sessions: [waiting("api-tests", host: "build-box", pane: "%1")])
        let b = PhoneState(host: "laptop", sessions: [waiting("api-tests", host: "build-box", pane: "%1"),
                                                      PhoneSession(pane: "%2", name: "docs", host: "laptop", word: "busy", busy: true, group: "WORKING")])
        XCTAssertTrue(StokerAnswer.someoneWaits(in: [a, b]))
        XCTAssertFalse(StokerAnswer.someoneWaits(in: [PhoneState(host: "desk")]))
        XCTAssertFalse(StokerAnswer.someoneWaits(in: []))
    }
}
