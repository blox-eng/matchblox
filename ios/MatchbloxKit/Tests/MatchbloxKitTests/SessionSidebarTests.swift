import XCTest
@testable import MatchbloxKit

final class SessionSidebarTests: XCTestCase {
    private let utc = TimeZone(identifier: "UTC")!
    private let now = Date(timeIntervalSince1970: 1_800_000_000)

    private func change(files: Int = 3, comments: Int = 0, branch: String = "fix/retry") -> ChatChange {
        ChatChange(branch: branch, base: "main", head: "a1b2c3d4", files: files, added: 12, removed: 4, comments: comments)
    }

    private func destinations(
        change: ChatChange? = nil, changeError: String = "", pulls: [ChatPullRequest]? = nil, full: Bool = true, ship: ChatShip? = nil
    ) -> ChatDestinations {
        let running = ChatDestination(
            agent: "claude", account: "work", login: "alice@work.example · Max",
            meters: [PhoneMeter(account: "work", window: "5h", percent: 25), PhoneMeter(account: "work", window: "wk", percent: 84)]
        )
        return ChatDestinations(
            pane: "%1", choices: [], pullRequests: pulls, now: full ? running : nil, state: full ? "rests" : "",
            change: change, changeError: changeError, ship: ship
        )
    }

    private func ship(_ edit: (inout ChatShip) -> Void = { _ in }) -> ChatShip {
        var s = ChatShip()
        (s.isIn, s.place, s.why, s.can, s.first) = (true, 1, "it can merge now", true, true)
        (s.repo, s.number, s.title, s.base, s.head) = ("acme/web", 214, "Export", "main", "4f1c2ab99")
        s.checks = "30 checks passed"
        edit(&s)
        return s
    }

    private func model(_ d: ChatDestinations?, reviewer: SessionSidebarModel.Reviewer = .here) -> SessionSidebarModel {
        SessionSidebarModel(name: "hearth-api", agent: "claude", destinations: d, reviewer: reviewer, now: now, zone: utc)
    }

    private func texts(_ section: SessionSidebarModel.Section) -> [String] { section.lines.map(\.text) }

    func testTheNextActIsTheReview() {
        let m = model(destinations(change: change()))
        XCTAssertEqual(m.next, .review(files: 3))
        XCTAssertEqual(m.next?.title, "Review 3 files")
        XCTAssertEqual(model(destinations(change: change(files: 1))).next?.title, "Review 1 file")
    }

    /// The sidebar's review reads the session's HEAD: the read names no head, and Finish
    /// approves no branch.
    func testTheReviewOfASessionNamesNoHead() {
        let card = ReviewCard.session(id: "a1", pane: "%1", name: "hearth-api", branch: "fix/retry")
        XCTAssertEqual(card.head, "")
        XCTAssertNotEqual(card.state, "ready")
        XCTAssertEqual(ReviewActs.read(pane: card.pane, branch: card.branch, head: card.head).recID, "review:%1")
    }

    /// The acts of a review opened from a chat name its session; a card's own do not.
    func testTheActsNameTheSession() throws {
        func session(_ act: PhoneAct) throws -> String? {
            try (JSONSerialization.jsonObject(with: Data(act.text.utf8)) as? [String: Any])?["session"] as? String
        }
        XCTAssertEqual(try session(ReviewActs.send(pane: "%1", head: "a", dir: "d", for: ReviewFor(), session: "a1")), "a1")
        XCTAssertNil(try session(ReviewActs.send(pane: "%1", head: "a", dir: "d", for: ReviewFor())))
        XCTAssertEqual(ReviewCard.session(id: "a1", pane: "%1", name: "hearth-api", branch: "fix/retry").session, "a1")
    }

    /// A change the list has a card for opens that card: Finish approves a ready branch, and
    /// does not say it pushes.
    func testTheReviewOfAListedChangeIsItsCard() {
        let ready = ReviewCard(id: "a1", pane: "%1", name: "hearth-api", branch: "fix/retry", head: "a1b2c3d4", state: "ready")
        var old = ready
        old.head = "00000000"
        var other = ready
        other.id = "b2"
        let open = { (cards: [ReviewCard]) in
            ReviewCard.session(id: "a1", pane: "%1", name: "hearth-api", change: self.change(), cards: cards)
        }
        XCTAssertEqual(open([old, other, ready]).state, "ready")
        XCTAssertEqual(open([ready]).session, "a1")
        XCTAssertEqual(open([old, other]), ReviewCard.session(id: "a1", pane: "%1", name: "hearth-api", branch: "fix/retry"))
    }

    /// Until the host answers, each section says so; an answer that did not come says why.
    func testTheAnswerThatIsNotHere() {
        let reading = model(nil)
        XCTAssertEqual(texts(reading.change), ["Reading the change…"])
        XCTAssertEqual(texts(reading.ship), ["Reading the pull requests…"])
        let failed = SessionSidebarModel(name: "hearth-api", agent: "claude", destinations: nil, failed: "The host did not answer.", reviewer: .here)
        XCTAssertEqual(texts(failed.change), ["! Could not read the session", "The host did not answer."])
        XCTAssertEqual(texts(failed.ship), ["Not read"])
        XCTAssertNil(failed.next)
    }

    /// Pull requests of two repositories say which each is of, and each title stands out.
    func testPullRequestsOfTwoRepositories() {
        let api = ChatPullRequest(repo: "acme/api", number: 7, title: "Retry", url: "", status: "CI passed")
        let web = ChatPullRequest(repo: "acme/web", number: 9, title: "Show it", url: "", status: "CI failed", failed: "lint failed")
        let ship = model(destinations(change: change(), pulls: [api, web])).ship
        XCTAssertEqual(texts(ship), ["#9 Show it", "✗ acme/web · lint failed", "#7 Retry", "acme/api · CI passed"])
        XCTAssertEqual(ship.lines.map(\.isTitle), [true, false, true, false])
    }

    func testCommentsWithNoFileLeftStillSend() {
        XCTAssertEqual(model(destinations(change: change(files: 0, comments: 1))).next, .send(comments: 1, to: "hearth-api"))
    }

    /// The send opens the review on Finish, at the head the sidebar read; the review on its files.
    func testTheSendOpensOnFinish() {
        XCTAssertEqual(
            SessionSidebarModel.NextAct.send(comments: 2, to: "hearth-api").place(head: "a1b2c3d4"),
            ReviewPlace(head: "a1b2c3d4", screen: .finish, stop: 0, line: 0)
        )
        XCTAssertNil(SessionSidebarModel.NextAct.review(files: 3).place(head: "a1b2c3d4"))
    }

    func testTheNextActIsTheSend() {
        XCTAssertEqual(model(destinations(change: change(comments: 2))).next?.title, "Send 2 comments to hearth-api")
        XCTAssertEqual(model(destinations(change: change(comments: 1))).next?.title, "Send 1 comment to hearth-api")
    }

    /// A detached HEAD: the host keeps no comment with no branch, so there is no act.
    func testNoBranchNoAct() {
        let m = model(destinations(change: change(branch: "")))
        XCTAssertNil(m.next)
        XCTAssertEqual(texts(m.change).first, "No branch · against main")
        XCTAssertEqual(texts(m.change).last, "Check out a branch to review")
    }

    func testNoChangeNoAct() {
        let m = model(destinations(change: change(files: 0)))
        XCTAssertNil(m.next)
        XCTAssertEqual(texts(m.change), ["No change on fix/retry"])
        XCTAssertEqual(texts(model(destinations(change: change(files: 0, branch: ""))).change), ["No branch"])
    }

    func testTheChangeSection() {
        let m = model(destinations(change: change(comments: 2)))
        XCTAssertEqual(m.change.title, "Change")
        XCTAssertEqual(texts(m.change), ["fix/retry · against main", "3 files · +12 −4", "2 comments kept"])
    }

    /// The Mac has no review yet (part 6), and the iPhone reviews only the desk's own sessions:
    /// no act, and the section says where to review.
    func testNoReviewerNoAct() {
        for line in ["Review on the iPhone · or the console", "Review on the console of build-box"] {
            let m = model(destinations(change: change(comments: 2)), reviewer: .elsewhere(line))
            XCTAssertNil(m.next)
            XCTAssertEqual(texts(m.change).last, line)
        }
    }

    /// A change the host could not read is said, with no act: never a change of 0 files.
    func testAChangeThatDidNotRead() {
        let m = model(destinations(changeError: "Git cannot read the change of hearth-api."))
        XCTAssertNil(m.next)
        XCTAssertEqual(texts(m.change), ["! Could not read the change", "Git cannot read the change of hearth-api."])
        XCTAssertEqual(m.change.lines.first?.tone, .warns)
    }

    func testAnOldHost() {
        for d in [destinations(), destinations(full: false)] {
            let m = model(d)
            XCTAssertNil(m.next)
            XCTAssertEqual(texts(m.change), ["Update matchblox on this host to see the change"])
        }
    }

    func testTheAgentSection() {
        let m = model(destinations(change: change()))
        XCTAssertEqual(m.agent.title, "Agent")
        XCTAssertEqual(texts(m.agent), ["Claude Code · work", "alice@work.example · Max", "5h 25% · week 84%"])
        XCTAssertEqual(texts(model(nil).agent), ["Claude Code"])
    }

    /// The pull request that failed goes first: it needs the builder before any other.
    func testTheShipSection() {
        let pass = ChatPullRequest(repo: "acme/hearth", number: 412, title: "Retry timeouts only", url: "https://github.com/acme/hearth/pull/412", status: "CI passed", failed: nil)
        let fail = ChatPullRequest(repo: "acme/hearth", number: 413, title: "Cut the cache", url: "", status: "CI failed", failed: "test (ubuntu) failed")
        let m = model(destinations(change: change(), pulls: [pass, fail]))
        XCTAssertEqual(m.ship.title, "Ship")
        XCTAssertEqual(texts(m.ship), ["#413 Cut the cache", "✗ test (ubuntu) failed", "#412 Retry timeouts only", "CI passed"])
        XCTAssertEqual(m.ship.lines[2].link, URL(string: "https://github.com/acme/hearth/pull/412"))
        XCTAssertEqual(m.ship.lines[1].tone, .fails)
        XCTAssertEqual(texts(model(destinations(change: change())).ship), ["No pull request"])
    }

    /// One gold button: what the builder wrote, then what is broken, then the merge, then a new
    /// review. The others stay as plain buttons, so a merge hides no review.
    func testTheGoldButtonsOrder() {
        let red = ship { $0.failed = "test" }
        let all = model(destinations(change: change(comments: 2), ship: red))
        XCTAssertEqual(all.next?.title, "Send 2 comments to hearth-api")
        XCTAssertEqual(all.others.map(\.title), ["Send the failure to hearth-api", "Merge #214"])
        let failed = model(destinations(change: change(), ship: red))
        XCTAssertEqual(failed.next, .sendFailure(to: "hearth-api"))
        XCTAssertEqual(failed.others, [.merge(number: 214), .review(files: 3)])
        let ready = model(destinations(change: change(), ship: ship()))
        XCTAssertEqual(ready.next, .merge(number: 214))
        XCTAssertEqual(ready.others, [.review(files: 3)])
        XCTAssertTrue(ready.next?.ships == true)
        XCTAssertNil(ready.next?.place(head: "a"), "a merge opens no review")
    }

    func testTheShipSectionSaysThePlaceAndWhy() {
        let first = model(destinations(ship: ship()))
        XCTAssertEqual(texts(first.ship), ["1 in SHIP · it can merge now"])
        XCTAssertEqual(first.queues, false, "it can be taken out")
        let second = model(destinations(change: change(), ship: ship { ($0.place, $0.first, $0.after) = (2, false, "kindle-web") }))
        XCTAssertEqual(texts(second.ship), ["2 in SHIP · it can merge now", "Merges after kindle-web"])
        XCTAssertEqual(second.next, .review(files: 3), "the second has no merge")
        XCTAssertEqual(second.others, [])
        let behind = model(destinations(ship: ship { ($0.behind, $0.why, $0.can, $0.first) = (true, "it is only behind", false, false) }))
        XCTAssertEqual(texts(behind.ship), ["1 in SHIP · it is only behind", "Update its branch, then merge"])
        XCTAssertNil(behind.next)
        let works = model(destinations(ship: ship { ($0.place, $0.can, $0.first, $0.back) = (0, false, false, "Back in SHIP when it rests") }))
        XCTAssertEqual(texts(works.ship), ["Back in SHIP when it rests"])
        let out = model(destinations(ship: ship { ($0.isIn, $0.canAdd, $0.can, $0.place) = (false, true, false, 0) }))
        XCTAssertEqual(out.queues, true)
        XCTAssertNil(model(destinations(ship: ChatShip())).queues, "no pull request: nothing to add")
        let old = model(destinations(ship: ship { ($0.can, $0.old) = (false, Date(timeIntervalSince1970: 1_800_000_000)) }))
        XCTAssertEqual(texts(old.ship).last, "GitHub was last read at 08:00 · no merge until it is read again")
        XCTAssertNil(old.next)
    }

    /// A pull request that failed stands before the others.
    func testAFailedPullRequestIsFirst() {
        let green = ChatPullRequest(repo: "acme/web", number: 214, title: "Export", url: "", status: "green")
        let red = ChatPullRequest(repo: "acme/web", number: 219, title: "Limits", url: "", status: "CI failed", failed: "test")
        XCTAssertEqual(texts(model(destinations(pulls: [green, red])).ship).first, "#219 Limits")
    }

    /// A session of another machine is acted on there: the section says where, with no button.
    func testAnotherMachineSaysWhere() {
        func far(_ s: ChatShip) -> SessionSidebarModel {
            SessionSidebarModel(
                name: "hearth-api", agent: "claude", destinations: destinations(change: change(), ship: s),
                reviewer: .elsewhere("Review on the console of build-box"), far: "build-box", now: now, zone: utc
            )
        }
        XCTAssertEqual(texts(far(ship()).ship).last, "Merge it on build-box")
        XCTAssertEqual(texts(far(ship { $0.failed = "test" }).ship).last, "See it on build-box")
        XCTAssertEqual(texts(far(ship { ($0.isIn, $0.canAdd, $0.can) = (false, true, false) }).ship).last, "Add it on build-box")
        XCTAssertNil(far(ship()).next)
        XCTAssertNil(far(ship()).queues)
    }

    /// A host with no queue shows the section as it was.
    func testAnOlderHostHasNoQueue() {
        let pull = ChatPullRequest(repo: "acme/web", number: 214, title: "Export", url: "", status: "green")
        let m = model(destinations(change: change(), pulls: [pull]))
        XCTAssertEqual(texts(m.ship), ["#214 Export", "green"])
        XCTAssertEqual(m.next, .review(files: 3))
        XCTAssertNil(m.queues)
        XCTAssertEqual(m.others, [])
    }

    func testTheShipOfAnAnswerIsRead() throws {
        let body = #"{"pane":"%1","ship":{"in":true,"place":2,"why":"it is only behind","number":219,"repo":"acme/web","title":"Limits","base":"main","head":"4f1c2ab","word":"behind","behind":true,"back":"Back in SHIP when it rests","after":"kindle-web","old":"2026-12-29T14:33:00Z"}}"#
        let s = try XCTUnwrap(JSONDecoder().decode(ChatDestinations.self, from: Data(body.utf8)).ship)
        XCTAssertTrue(s.isIn)
        XCTAssertEqual([s.place, s.number], [2, 219])
        XCTAssertEqual([s.why, s.base, s.head, s.after], ["it is only behind", "main", "4f1c2ab", "kindle-web"])
        XCTAssertNotNil(s.old)
        XCTAssertTrue(s.behind)
        XCTAssertEqual(s.back, "Back in SHIP when it rests")
        XCTAssertFalse(s.can)
    }
}
