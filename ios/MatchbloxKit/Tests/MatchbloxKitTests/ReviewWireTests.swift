import XCTest
@testable import MatchbloxKit

/// `testdata/phone/review.json` is written by Go (`TestReviewWireMatchesTheVector`): the review
/// bodies decode here as Go sends them, and the acts encode as Go reads them.
final class ReviewWireTests: XCTestCase {
    /// Each entry's JSON by its kind.
    static func vector() throws -> [String: Data] {
        let entries = try XCTUnwrap(JSONSerialization.jsonObject(with: testdata("phone/review.json")) as? [[String: Any]])
        var out: [String: Data] = [:]
        for entry in entries {
            let kind = try XCTUnwrap(entry["kind"] as? String)
            out[kind] = try JSONSerialization.data(withJSONObject: XCTUnwrap(entry["json"]))
        }
        return out
    }

    private func object(_ data: Data?) throws -> NSDictionary {
        try XCTUnwrap(JSONSerialization.jsonObject(with: XCTUnwrap(data)) as? NSDictionary)
    }

    func testSnapshotCardsDecodeBesideThePhoneState() throws {
        let data = try XCTUnwrap(Self.vector()["snapshot"])
        let snapshot = try ReviewSnapshot.decode(data)
        XCTAssertEqual(snapshot.host, "build-box")
        XCTAssertEqual(snapshot.reviews, [ReviewCard(id: "a1b2c3d4e5f6", number: 3, pane: "%3", name: "api-fix", branch: "api-fix",
                                                     head: "3f9a2c1d", base: "1a2b3c4d", state: "waits", commits: 3, files: 4,
                                                     added: 212, removed: 38, why: ["ci", "secrets"], drops: 2)])
        XCTAssertEqual(snapshot.reviews.first?.range, "1a2b3c4..3f9a2c1", "the card names the change it is: base..head")
        XCTAssertEqual(ReviewCard(id: "x", pane: "%1", name: "n", head: "3f9a2c1d").range, "", "an older desk sends no base")
        XCTAssertEqual(snapshot.proposals.first?.slug, "name-skipped-files")
        XCTAssertEqual(snapshot.proposals.first?.comments.count, 3)
        XCTAssertEqual(try PhoneState.decode(data).host, "build-box", "the phone state still reads the same snapshot")
        XCTAssertEqual(try ReviewSnapshot.decode(Data(#"{"host":"desk","sessions":[]}"#.utf8)), ReviewSnapshot(host: "desk"))
    }

    func testReviewBodyDecodes() throws {
        let body = try JSONDecoder().decode(ReviewBody.self, from: XCTUnwrap(Self.vector()["review"]))
        XCTAssertEqual(body.dir, "t:9f8e7d6c5b4a39281706f5e4")
        XCTAssertEqual(body.against, "main")
        XCTAssertEqual(body.review.head, "3f9a2c1d")
        XCTAssertEqual(body.review.commits.first?.subject, "limits: say which file failed")
        XCTAssertEqual(body.review.files.map(\.name), ["api/limits.go", "assets/logo.png", "limits/big.json"])

        let hunk = try XCTUnwrap(body.review.files.first?.hunks.first)
        XCTAssertEqual(hunk.function, "func check(path string) error {")
        XCTAssertEqual(hunk.lines.map(\.kind), ["ctx", "del", "add", "add"])
        XCTAssertEqual(hunk.lines[1].old, 41)
        XCTAssertEqual(hunk.lines[2].new, 41)
        XCTAssertEqual(hunk.lines[2].marks, [ReviewLine.Span(from: 8, to: 39)])
        XCTAssertTrue(hunk.lines[3].noEOL)

        XCTAssertTrue(body.review.files[1].binary)
        XCTAssertTrue(body.review.files[2].tooLarge)
        XCTAssertEqual(body.review.files[2].added, 48210)
        XCTAssertEqual(body.review.files[2].status, "added")
    }

    func testCommentsBodyDecodes() throws {
        let body = try JSONDecoder().decode(ReviewComments.self, from: XCTUnwrap(Self.vector()["comments"]))
        XCTAssertEqual(body.unsent.map(\.place), ["api/limits.go:42"])
        XCTAssertEqual(body.unsent.first?.head, "3f9a2c1d")
        XCTAssertEqual(body.sent.first?.kind, "send")
        XCTAssertEqual(body.pushFor, ReviewFor(branch: "api-fix", remote: "origin", url: "t:0a1b2c3d4e5f60718293a4b5", over: "9e8d7c6b",
                                               base: "1a2b3c4d"))
    }

    /// Each act names the card's branch and head, so the desk picks the card it is about; after
    /// the comments read, each sends back the push that read named, unchanged.
    func testActsEncodeAsGoReadsThem() throws {
        let v = try Self.vector()
        let head = "3f9a2c1d"
        let dir = "t:9f8e7d6c5b4a39281706f5e4"
        let comment = ReviewComment(file: "api/limits.go", line: 42, side: "new", code: "\treturn nil", text: "Say which file failed.", head: "ignored")
        let push = ReviewFor(branch: "api-fix", remote: "origin", url: "t:0a1b2c3d4e5f60718293a4b5", over: "9e8d7c6b", base: "1a2b3c4d")
        func text(_ act: PhoneAct) throws -> NSDictionary { try object(Data(act.text.utf8)) }

        XCTAssertEqual(try text(ReviewActs.read(pane: "%3", branch: "api-fix", head: head)), try object(v["act-read"]))
        XCTAssertEqual(try text(ReviewActs.comments(pane: "%3", head: head, dir: dir, for: ReviewFor(branch: "api-fix", base: "1a2b3c4d"))),
                       try object(v["act-comments"]))

        // Go writes a comment's head and at even when empty; Pocket leaves both to the host.
        let wantComment = try object(v["act-comment"]).mutableCopy() as! NSMutableDictionary
        let inner = (wantComment["comment"] as! NSDictionary).mutableCopy() as! NSMutableDictionary
        inner.removeObjects(forKeys: ["head", "at"])
        wantComment["comment"] = inner
        XCTAssertEqual(try text(ReviewActs.comment(comment, pane: "%3", head: head, dir: dir, for: push)), wantComment)

        XCTAssertEqual(try text(ReviewActs.discard(pane: "%3", head: head, dir: dir, typed: "yes", for: push)), try object(v["act-discard"]))
        XCTAssertEqual(try text(ReviewActs.ok(pane: "%3", head: head, dir: dir, for: push)), try object(v["act-ok"]))
        XCTAssertEqual(try text(ReviewActs.dismiss(pane: "%3", head: head, dir: dir, for: push)), try object(v["act-dismiss"]))

        XCTAssertEqual(ReviewActs.read(pane: "%3", branch: "api-fix", head: head).recID, "review:%3")
        XCTAssertEqual(ReviewActs.ok(pane: "%3", head: head, dir: dir, for: push).recID, "review-ok:%3")
        XCTAssertEqual(ReviewActs.send(pane: "%3", head: head, dir: dir, for: push).recID, "review-send:%3")
        XCTAssertEqual(ReviewActs.comments(pane: "%3", head: head, dir: dir, for: push).recID, "review-comments:%3")
        XCTAssertEqual(ReviewActs.dismiss(pane: "%3", head: head, dir: dir, for: push).recID, "review-dismiss:%3")
        XCTAssertEqual(ReviewActs.dismiss(pane: "%3", head: head, dir: dir, for: push).confirm, "y")
    }

    /// A comment on lines 12 to 15 sends `end` and names its place as a range; one line sends
    /// no `end`.
    func testARangeComment() throws {
        var c = ReviewComment(file: "a.go", line: 12, side: "new", code: "x", text: "y")
        XCTAssertEqual(c.place, "a.go:12")
        XCTAssertNil(try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(c)) as? [String: Any])["end"])
        c.end = 15
        XCTAssertEqual(c.place, "a.go:12-15")
        let back = try JSONDecoder().decode(ReviewComment.self, from: JSONEncoder().encode(c))
        XCTAssertEqual(back.end, 15)
        XCTAssertEqual(try JSONDecoder().decode(ReviewComment.self, from: Data(#"{"file":"a.go","line":12}"#.utf8)).end, 0)
    }

    func testChangedWordsCutTheLine() {
        let line = ReviewLine(kind: "add", new: 41, text: "\t\treturn fmt.Errorf(path)", marks: [.init(from: 9, to: 19)])
        XCTAssertEqual(line.pieces.map { $0.text }, ["\t\treturn ", "fmt.Errorf", "(path)"])
        XCTAssertEqual(line.pieces.map { $0.marked }, [false, true, false])

        let wild = ReviewLine(kind: "del", old: 3, text: "abc", marks: [.init(from: 2, to: 99), .init(from: 0, to: 1)])
        XCTAssertEqual(wild.pieces.map { $0.text }, ["a", "b", "c"])
        XCTAssertEqual(ReviewLine(kind: "ctx", text: "").pieces.count, 0)
    }

    func testStatBarCells() {
        XCTAssertTrue(ReviewFile(new: "a", added: 212, removed: 38).statCells() == (4, 1))
        XCTAssertTrue(ReviewFile(new: "a", added: 1, removed: 99).statCells() == (1, 4))
        XCTAssertTrue(ReviewFile(new: "a", added: 2, removed: 0).statCells() == (2, 0))
        XCTAssertTrue(ReviewFile(new: "a", binary: true).statCells() == (0, 0))
        XCTAssertEqual(ReviewFile(new: "limits/big.json", tooLarge: true, added: 48210).cannotDraw,
                       "48,210 lines · too large to draw · open in your editor")
    }

    func testASessionWaitsByItsPhoneID() {
        let waits = ReviewCard(id: "a1b2c3d4e5f6", pane: "%3", name: "api-fix", state: "waits")
        let pushed = ReviewCard(id: "0826bd707857", pane: "%4", name: "billing", state: "pushed-unreviewed")
        let unread = ReviewCard(id: "77aa88bb99cc", pane: "%5", name: "spike", state: "cannot-read")
        let snapshot = ReviewSnapshot(host: "build-box", reviews: [waits, pushed, unread])
        XCTAssertEqual(snapshot.waiting(session: "a1b2c3d4e5f6"), waits)
        XCTAssertEqual(snapshot.waiting(session: "0826bd707857"), pushed)
        XCTAssertNil(snapshot.waiting(session: "77aa88bb99cc"), "a checkout that cannot be read has no review to open")
        XCTAssertNil(snapshot.waiting(session: "%3"), "a pane is not a session id")
        XCTAssertNil(snapshot.waiting(session: ""))
    }

    func testAPushWithNoReviewStandsForItsSession() {
        let waits = ReviewCard(id: "a1b2c3d4e5f6", pane: "%3", name: "api-fix", branch: "api-fix", state: "waits")
        let pushed = ReviewCard(id: "a1b2c3d4e5f6", pane: "%3", name: "api-fix", branch: "feat-a", state: "pushed-unreviewed")
        let other = ReviewCard(id: "0826bd707857", pane: "%4", name: "billing", state: "waits")
        let snapshot = ReviewSnapshot(host: "desk", reviews: [waits, other, pushed, pushed])
        XCTAssertEqual(snapshot.waiting, [pushed, other])
        XCTAssertEqual(snapshot.waiting(session: "a1b2c3d4e5f6"), pushed)
    }

    // MARK: Branches ready for review (#618)

    private func card(_ name: String, _ branch: String, _ state: String, id: String? = nil) -> ReviewCard {
        ReviewCard(id: id ?? name, pane: "%1", name: name, branch: branch, state: state)
    }

    func testReadyKeepsReadyCardsInDeskOrder() {
        let snapshot = ReviewSnapshot(host: "desk", reviews: [
            card("docs", "docs-held", "waits"), card("docs", "a", "ready"), card("api", "b", "ready"),
            card("docs", "c", "ready"), card("docs", "a", "ready"),
        ])
        XCTAssertEqual(snapshot.ready.map(\.branch), ["a", "b", "c"], "one per branch, in the desk's order")
    }

    /// A ready branch blocks nothing: buzz, badge and NEEDS YOU read `waiting`, which leaves it out.
    func testWaitingLeavesReadyOut() {
        let snapshot = ReviewSnapshot(host: "desk", reviews: [
            card("docs", "docs-held", "waits"), card("docs", "a", "ready"), card("api", "b", "ready"),
        ])
        XCTAssertEqual(snapshot.waiting.map(\.branch), ["docs-held"])
        XCTAssertNil(snapshot.waiting(session: "api"))
    }

    func testCardLine() {
        var c = ReviewCard(id: "x", pane: "%1", name: "docs", state: "waits", files: 2, added: 14, removed: 3)
        XCTAssertEqual(c.line, "Waits for your review · 2 files · +14 −3")
        c.state = "pushed-unreviewed"
        XCTAssertEqual(c.line, "Pushed with no review · 2 files · +14 −3")
        c.state = "ready"
        c.commits = 3
        XCTAssertEqual(c.line, "Ready for review · 3 commits · 2 files · +14 −3")
        c.commits = 1
        c.files = 1
        XCTAssertEqual(c.line, "Ready for review · 1 commit · 1 file · +14 −3")
        c.files = 2
        c.drops = 2
        XCTAssertEqual(c.line, "Rewrites history · drops 2 commits · 2 files · +14 −3")
        c.drops = 1
        XCTAssertEqual(c.line, "Rewrites history · drops 1 commit · 2 files · +14 −3")
        c.state = "waits"
        c.drops = 2
        XCTAssertEqual(c.line, "Waits for your review · 2 files · +14 −3 · drops 2 commits", "a held push keeps today's words")
    }
}
