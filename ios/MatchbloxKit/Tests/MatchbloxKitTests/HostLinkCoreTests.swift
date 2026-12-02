import XCTest
import MatchbloxKit

/// A computer the test plays: each dial is a new connection, each line the link writes is kept.
private actor FakeLink: LinkTransport {
    private(set) var dials = 0
    private(set) var written: [Data] = []
    private var failures: [ConnectFailure]
    private var host: AsyncStream<Data>.Continuation?
    /// The line a refused open stops with, as the app's transport says for a key Face ID did not unlock.
    private let locked: String?

    init(failures: [ConnectFailure] = [], locked: String? = nil) {
        self.failures = failures
        self.locked = locked
    }

    func stopLine(for failure: ConnectFailure) -> String? {
        failure == .refused ? locked : nil
    }

    func open() async throws(ConnectFailure) -> AsyncStream<Data> {
        dials += 1
        if !failures.isEmpty { throw failures.removeFirst() }
        let (stream, host) = AsyncStream<Data>.makeStream()
        self.host = host
        return stream
    }

    func write(_ data: Data) {
        written.append(data)
    }

    func close() {
        host?.finish()
        host = nil
    }

    func say(_ line: String) {
        host?.yield(Data((line + "\n").utf8))
    }

}

/// The lines of one kind the link wrote, as JSON objects.
private func sent(_ kind: String, on link: FakeLink) async -> [[String: Any]] {
    await link.written.compactMap { try? JSONSerialization.jsonObject(with: $0) as? [String: Any] }
        .filter { $0["kind"] as? String == kind }
}

private final class Seen: @unchecked Sendable {
    private let lock = NSLock()
    private var items: [String] = []

    func add(_ item: String) {
        lock.lock()
        items.append(item)
        lock.unlock()
    }

    var all: [String] {
        lock.lock()
        defer { lock.unlock() }
        return items
    }
}

final class HostLinkCoreTests: XCTestCase {
    private let id = "a1b2c3d4e5f6"

    private func hello(panes: Bool = true) -> String {
        #"{"kind":"hello","body":{"version":\#(PhoneStream.version),"host":"desk","phone":true,"panes":\#(panes)}}"#
    }

    private func snapshot(seq: UInt64, text: String = "ready") -> PaneSnapshot {
        PaneSnapshot(seq: seq, cols: 80, rows: 24, cursorX: 0, cursorY: 0, alt: false, cursorOn: true,
                     keypadCursor: false, keypad: false, scrollUpper: 0, scrollLower: 23, text: text)
    }

    private func envelope<B: Encodable>(_ kind: String, id: String? = nil, _ body: B) throws -> String {
        let json = try XCTUnwrap(String(data: JSONEncoder().encode(body), encoding: .utf8))
        let head = id.map { #","id":"\#($0)""# } ?? ""
        return #"{"kind":"\#(kind)"\#(head),"body":\#(json)}"#
    }

    private func until(_ what: String, _ check: () async -> Bool) async {
        for _ in 0..<500 {
            if await check() { return }
            try? await Task.sleep(for: .milliseconds(10))
        }
        XCTFail("timed out waiting for \(what)")
    }

    /// Waits for the link's open of `id` and answers it with a fresh screen on `stream`.
    private func answerOpen(_ link: FakeLink, count: Int, stream: String, seq: UInt64) async throws {
        await until("open \(count)") { await sent("open", on: link).count >= count }
        let opens = await sent("open", on: link)
        let request = try XCTUnwrap(opens[count - 1]["id"] as? String)
        await link.say(try envelope("opened", id: request, PaneOpened(stream: stream, snapshot: snapshot(seq: seq))))
    }

    func testAChangedHostKeyNeverRedials() async throws {
        let link = FakeLink(failures: [.hostKeyChanged, .hostKeyChanged])
        let core = HostLinkCore(transport: link, label: "desk")
        var feed = core.feed().makeAsyncIterator()

        let first = await feed.next()
        XCTAssertEqual(first, .error(Opening.feedStopLine(.hostKeyChanged, host: "desk")))

        _ = await core.openPane(id: id, cols: 80, rows: 24)
        await core.input(PaneInput(stream: "s-a", data: Data("y\r".utf8)))
        try await Task.sleep(for: .milliseconds(1500))
        let dials = await link.dials
        XCTAssertEqual(dials, 1)
        let written = await link.written
        XCTAssertEqual(written, [])
    }

    func testAnOpeningSessionHearsWhenTheLinkStops() async throws {
        let link = FakeLink(failures: [.hostKeyChanged])
        let core = HostLinkCore(transport: link, label: "desk")
        let fix = Opening.feedStopLine(.hostKeyChanged, host: "desk")
        var pane = await core.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()

        let stop = await pane.next()
        XCTAssertEqual(stop, .stopped(line: fix))
        let after = await pane.next()
        XCTAssertNil(after, "the stream ends after the stop")

        var screen = PaneScreen(name: "api", host: "desk")
        _ = screen.apply(.stopped(line: fix))
        XCTAssertEqual(screen.phase, .refused(fix))

        var late = await core.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()
        let lateStop = await late.next()
        XCTAssertEqual(lateStop, .stopped(line: fix))
        let dials = await link.dials
        XCTAssertEqual(dials, 1)
    }

    func testFaceIDStopsTheFeedAndSessionsWithOneLine() async throws {
        let faceID = "Face ID did not unlock, so your agents stay hidden."
        let link = FakeLink(failures: [.refused], locked: faceID)
        let core = HostLinkCore(transport: link, label: "desk")
        var feed = core.feed().makeAsyncIterator()
        await until("the feed's dial") { await link.dials == 1 }
        var pane = await core.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()

        let fed = await feed.next()
        XCTAssertEqual(fed, .error(faceID))
        let stop = await pane.next()
        XCTAssertEqual(stop, .stopped(line: faceID))
        XCTAssertNotEqual(faceID, Opening.feedStopLine(.refused, host: "desk"))
    }

    func testOpenBeforeLiveWaitsForTheHello() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        let waiting = await core.openPane(id: id, cols: 80, rows: 24)
        await until("a dial") { await link.dials == 1 }
        let early = await link.written
        XCTAssertEqual(early, [])

        await link.say(hello(panes: true))
        await until("the open") { await sent("open", on: link).count == 1 }
        try await Task.sleep(for: .milliseconds(100))
        let opens = await sent("open", on: link)
        XCTAssertEqual(opens.count, 1)
        XCTAssertEqual((opens.first?["body"] as? [String: Any])?["id"] as? String, id)
        withExtendedLifetime(waiting) {}

        let old = FakeLink()
        let oldCore = HostLinkCore(transport: old, label: "desk")
        var pane = await oldCore.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()
        await until("a dial") { await old.dials == 1 }
        await old.say(hello(panes: false))
        let refused = await pane.next()
        XCTAssertEqual(refused, .refused(code: "matchblox"))
        let none = await sent("open", on: old)
        XCTAssertTrue(none.isEmpty)
    }

    @MainActor
    func testDecodeIsOffTheMainThread() async throws {
        let link = FakeLink()
        let onMain = Seen()
        let core = HostLinkCore(transport: link, label: "desk", snapshotRead: { onMain.add("\(Thread.isMainThread)") })
        var pane = await core.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()
        await until("a dial") { await link.dials == 1 }
        await link.say(hello())
        try await answerOpen(link, count: 1, stream: "s-a", seq: 1)
        _ = await pane.next()
        XCTAssertEqual(onMain.all, ["false"])
    }

    func testFeedAndPaneShareOneDial() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        var feed = core.feed().makeAsyncIterator()
        let pane = await core.openPane(id: id, cols: 80, rows: 24)
        await until("a dial") { await link.dials == 1 }
        await link.say(hello())
        let live = await feed.next()
        XCTAssertEqual(live, .live(host: "desk", panes: true))
        await until("the open") { await sent("open", on: link).count == 1 }
        let dials = await link.dials
        XCTAssertEqual(dials, 1)
        withExtendedLifetime(pane) {}
    }

    /// A failed dial waits a second before the next; Try again dials at once.
    func testTryAgainDialsAtOnce() async throws {
        let link = FakeLink(failures: [.unreachable])
        let core = HostLinkCore(transport: link, label: "desk")
        var feed = core.feed().makeAsyncIterator()
        let waiting = await feed.next()
        guard case .reaching? = waiting else { return XCTFail("the feed heard \(String(describing: waiting)), not the wait") }

        await core.tryAgain()
        try await Task.sleep(for: .milliseconds(300))
        let dials = await link.dials
        XCTAssertEqual(dials, 2)
    }

    func testADropReachesBothAndResumes() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk", tickEvery: .milliseconds(50))
        var feed = core.feed().makeAsyncIterator()
        var pane = await core.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()
        await until("a dial") { await link.dials == 1 }
        await link.say(hello())
        _ = await feed.next()
        try await answerOpen(link, count: 1, stream: "s-a", seq: 5)
        _ = await pane.next()
        await link.say(try envelope("output", PaneOutput(stream: "s-a", seq: 6, data: Data("ok".utf8))))
        _ = await pane.next()

        await link.close()
        let drop = await feed.next()
        guard case .reaching? = drop else { return XCTFail("the feed heard \(String(describing: drop)), not the drop") }
        let dimmed = await pane.next()
        XCTAssertEqual(dimmed, .dimmed)

        await until("the second dial") { await link.dials == 2 }
        await link.say(hello())
        await until("the second open") { await sent("open", on: link).count == 2 }
        let opens = await sent("open", on: link)
        let body = try XCTUnwrap(opens[1]["body"] as? [String: Any])
        let resume = try XCTUnwrap(body["resume"] as? [String: Any])
        XCTAssertEqual(resume["stream"] as? String, "s-a")
        XCTAssertEqual(resume["seq"] as? Int, 6)
        withExtendedLifetime(pane) {}
    }

    func testOutputGoesToItsStreamOnly() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        var a = await core.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()
        var b = await core.openPane(id: "0826bd707857", cols: 80, rows: 24).makeAsyncIterator()
        await until("a dial") { await link.dials == 1 }
        await link.say(hello())
        await until("two opens") { await sent("open", on: link).count == 2 }
        let opens = await sent("open", on: link)
        for open in opens {
            let request = try XCTUnwrap(open["id"] as? String)
            let pane = try XCTUnwrap((open["body"] as? [String: Any])?["id"] as? String)
            let stream = pane == id ? "s-a" : "s-b"
            await link.say(try envelope("opened", id: request, PaneOpened(stream: stream, snapshot: snapshot(seq: 1))))
        }
        _ = await a.next()
        _ = await b.next()

        let forA = PaneOutput(stream: "s-a", seq: 2, data: Data("for a".utf8))
        let forB = PaneOutput(stream: "s-b", seq: 2, data: Data("for b".utf8))
        await link.say(try envelope("output", forA))
        await link.say(try envelope("output", forB))
        let gotA = await a.next()
        let gotB = await b.next()
        XCTAssertEqual(gotA, .output(forA))
        XCTAssertEqual(gotB, .output(forB))
    }

    /// The keyboard can change the terminal's rows before the session is live: the latest size
    /// goes once it is, and none before.
    func testTheLatestSizeAskedBeforeLiveGoesOnceLive() async throws {
        let link = FakeLink()
        let core = HostLinkCore(transport: link, label: "desk")
        var pane = await core.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()
        await until("a dial") { await link.dials == 1 }
        await link.say(hello())
        await until("the open") { await sent("open", on: link).count == 1 }
        await core.size(id: id, cols: 60, rows: 12)
        await core.size(id: id, cols: 70, rows: 14)
        let early = await sent("size", on: link)
        XCTAssertTrue(early.isEmpty, "a size went before the session was live: \(early)")

        try await answerOpen(link, count: 1, stream: "s-a", seq: 1)
        _ = await pane.next()
        await until("the size") { await sent("size", on: link).count == 1 }
        try await Task.sleep(for: .milliseconds(100))
        let sizes = await sent("size", on: link)
        XCTAssertEqual(sizes.count, 1)
        let body = try XCTUnwrap(sizes.first?["body"] as? [String: Any])
        XCTAssertEqual(body["stream"] as? String, "s-a")
        XCTAssertEqual(body["cols"] as? Int, 70)
        XCTAssertEqual(body["rows"] as? Int, 14)
    }

    func testOpenLogsTheTime() async throws {
        let link = FakeLink()
        let lines = Seen()
        let core = HostLinkCore(transport: link, label: "desk", log: { lines.add($0) })
        var pane = await core.openPane(id: id, cols: 80, rows: 24).makeAsyncIterator()
        await until("a dial") { await link.dials == 1 }
        await link.say(hello())
        await until("the open") { await sent("open", on: link).count == 1 }
        let opens = await sent("open", on: link)
        let request = try XCTUnwrap(opens[0]["id"] as? String)
        await link.say(try envelope("opened", id: request, PaneOpened(stream: "s-a", snapshot: snapshot(seq: 1, text: "secret token"))))
        _ = await pane.next()

        XCTAssertEqual(lines.all.count, 1)
        let line = try XCTUnwrap(lines.all.first)
        XCTAssertNotNil(line.range(of: #"^pane open a1b2c3d4e5f6 first frame \d+ ms, \d+ bytes$"#, options: .regularExpression), line)
        XCTAssertFalse(line.contains("secret"))
    }
}
