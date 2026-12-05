import Foundation

/// Speaks `matchblox serve --stdio` as a phone over one stream of bytes: one JSON envelope
/// per line. It reads the service's hello first and says its own hello only when the
/// service has the phone mark and this version, so an older service never sends it a
/// console's whole state.
public actor PhoneStream {
    /// `proto.Version`.
    public static let version = 1
    /// `proto.MaxLine`: a broken peer cannot grow the buffer past it.
    static let maxLine = 16 << 20

    /// Which side's matchblox is too old for the phone mode.
    public enum Outdated: Equatable, Sendable {
        case host
        case pocket
    }

    public enum ActOutcome: Equatable, Sendable {
        case sent
        case failed(String)
        /// The question the act answered is gone: nothing was typed.
        case gone(String)
    }

    public enum Event: Equatable, Sendable {
        /// The service has the phone mark, and the phone said its hello. `panes`: it streams
        /// an agent's pane; false: an older matchblox, which opens no session in Pocket.
        case live(host: String, panes: Bool)
        case state(PhoneState)
        case result(actID: String, ActOutcome)
        case error(String)
        /// The host speaks no phone mode, or another version of it. The stream ends.
        case outdated(Outdated)
        /// The answer to the open sent with `requestID`.
        case opened(requestID: String, PaneOpened)
        case output(PaneOutput)
        case ended(PaneEnded)
        case pong
        /// The stream ended, last seen at `since`, and the feed tries again. `says`: the tries ran
        /// past `QuietRetry.window`, so the screen says it cannot reach the host. The events of
        /// one stream end after it.
        case reaching(since: Date, says: Bool)
    }

    private let input: AsyncStream<Data>
    private let write: @Sendable (Data) async -> Void
    private let now: @Sendable () -> Date
    private var buffer = Data()
    private var greeted = false
    /// Acts are sent only while live: after the hello and before the stream ends.
    public private(set) var live = false

    public init(
        input: AsyncStream<Data>,
        write: @escaping @Sendable (Data) async -> Void,
        now: @escaping @Sendable () -> Date = { Date() }
    ) {
        self.input = input
        self.write = write
        self.now = now
    }

    /// Reads the stream. Call it once: the input has one reader.
    public nonisolated func events() -> AsyncStream<Event> {
        let (events, out) = AsyncStream<Event>.makeStream()
        let task = Task { await self.pump(out) }
        out.onTermination = { _ in task.cancel() }
        return events
    }

    /// Sends one act; false, and nothing sent, when the stream is not live.
    public func send(_ act: PhoneAct, id: String) async -> Bool {
        await say("act", act, id: id)
    }

    /// Opens a listed session by its phone id; its `opened` names the returned request id.
    /// Nil, and nothing sent, when the stream is not live.
    public func open(id: String, cols: Int, rows: Int, resume: PaneResume? = nil) async -> String? {
        let request = UUID().uuidString
        return await say("open", PaneOpen(id: id, cols: cols, rows: rows, resume: resume), id: request) ? request : nil
    }

    public func input(stream: String, data: Data) async -> Bool {
        await say("input", PaneInput(stream: stream, data: data))
    }

    public func size(stream: String, cols: Int, rows: Int) async -> Bool {
        await say("size", PaneSize(stream: stream, cols: cols, rows: rows))
    }

    public func close(stream: String) async -> Bool {
        await say("close", PaneClose(stream: stream))
    }

    public func ping() async -> Bool {
        await say("ping", Empty())
    }

    /// Writes one line; false, and nothing sent, when the stream is not live.
    private func say<B: Encodable>(_ kind: String, _ body: B, id: String? = nil) async -> Bool {
        guard live, let data = Self.line(OutEnvelope(kind: kind, id: id, body: body)) else { return false }
        await write(data)
        return true
    }

    private func pump(_ out: AsyncStream<Event>.Continuation) async {
        for await chunk in input {
            buffer.append(chunk)
            while let line = nextLine() {
                guard await handle(line, out) else {
                    live = false
                    out.finish()
                    return
                }
            }
            if buffer.count > Self.maxLine {
                live = false
                out.yield(.error("the host sent a message longer than 16 MiB"))
                out.finish()
                return
            }
        }
        live = false
        out.yield(.reaching(since: now(), says: false))
        out.finish()
    }

    private func nextLine() -> Data? {
        while let newline = buffer.firstIndex(of: 0x0A) {
            let line = Data(buffer[buffer.startIndex..<newline])
            buffer.removeSubrange(buffer.startIndex...newline)
            if !line.isEmpty { return line }
        }
        return nil
    }

    /// False ends the stream.
    private func handle(_ line: Data, _ out: AsyncStream<Event>.Continuation) async -> Bool {
        let decoder = JSONDecoder()
        guard let head = try? decoder.decode(EnvelopeHead.self, from: line) else { return true }
        guard greeted else {
            guard head.kind == "hello" else { return true }
            greeted = true
            let hello = (try? decoder.decode(EnvelopeBody<ServiceHello>.self, from: line))?.body ?? ServiceHello()
            guard hello.phone == true else {
                out.yield(.outdated(.host))
                return false
            }
            let version = hello.version ?? 0
            guard version == Self.version else {
                out.yield(.outdated(version < Self.version ? .host : .pocket))
                return false
            }
            guard let data = Self.line(OutEnvelope(kind: "hello", id: nil, body: PhoneHello(version: Self.version, client: "phone"))) else {
                return false
            }
            await write(data)
            live = true
            out.yield(.live(host: hello.host ?? "", panes: hello.panes ?? false))
            return true
        }
        switch head.kind {
        case "snapshot":
            if let state = try? decoder.decode(EnvelopeBody<PhoneState>.self, from: line).body {
                out.yield(.state(state))
            } else {
                out.yield(.error("a state from the host did not read"))
            }
        case "result":
            let result = (try? decoder.decode(EnvelopeBody<ResultBody>.self, from: line))?.body ?? ResultBody()
            out.yield(.result(actID: result.actID ?? head.id ?? "", Self.outcome(result)))
        case "error":
            let text = (try? decoder.decode(EnvelopeBody<ErrorBody>.self, from: line))?.body.text ?? ""
            out.yield(.error(text))
        case "opened":
            if let opened = try? decoder.decode(EnvelopeBody<PaneOpened>.self, from: line).body {
                out.yield(.opened(requestID: head.id ?? "", opened))
            } else {
                out.yield(.error("an open from the host did not read"))
            }
        case "output":
            if let output = try? decoder.decode(EnvelopeBody<PaneOutput>.self, from: line).body {
                out.yield(.output(output))
            } else {
                out.yield(.error("an output from the host did not read"))
            }
        case "ended":
            if let ended = try? decoder.decode(EnvelopeBody<PaneEnded>.self, from: line).body {
                out.yield(.ended(ended))
            } else {
                out.yield(.error("an end from the host did not read"))
            }
        case "pong":
            out.yield(.pong)
        default:
            break
        }
        return true
    }

    /// The service refuses a pick whose question is gone as "the session in <pane> ..." or as
    /// another question. A pick its guard skipped typed nothing, and says so only in `skipped`.
    private static func outcome(_ result: ResultBody) -> ActOutcome {
        if let err = result.err, !err.isEmpty {
            if err.hasPrefix("the session in ") || err.contains("another question") {
                return .gone(err)
            }
            return .failed(err)
        }
        let skipped = result.skipped ?? []
        guard !skipped.isEmpty else { return .sent }
        let why = skipped.joined(separator: "; ")
        let ran = result.ran ?? []
        if ran.isEmpty, skipped.contains(where: { $0.contains("no longer waits on that question") || $0.contains("does not show question") }) {
            return .gone(why)
        }
        return .failed(why)
    }

    private static func line<B: Encodable>(_ envelope: OutEnvelope<B>) -> Data? {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        guard var data = try? encoder.encode(envelope) else { return nil }
        data.append(0x0A)
        return data
    }
}

private struct EnvelopeHead: Decodable {
    let kind: String
    let id: String?
}

private struct EnvelopeBody<B: Decodable>: Decodable {
    let body: B
}

private struct OutEnvelope<B: Encodable>: Encodable {
    let kind: String
    let id: String?
    let body: B
}

private struct ServiceHello: Decodable {
    var version: Int?
    var host: String?
    var phone: Bool?
    var panes: Bool?

    init() {}
}

private struct PhoneHello: Encodable {
    let version: Int
    let client: String
}

private struct ResultBody: Decodable {
    var actID: String?
    var err: String?
    var skipped: [String]?
    var ran: [[String]]?

    init() {}

    enum CodingKeys: String, CodingKey {
        case actID = "act_id"
        case err, skipped, ran
    }
}

private struct Empty: Encodable {}

private struct ErrorBody: Decodable {
    let text: String
}
