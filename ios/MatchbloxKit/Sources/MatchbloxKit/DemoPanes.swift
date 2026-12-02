import Foundation

/// One demo computer's side of the pane stream, in process: each listed session has a pane in
/// `testdata/phone/demo-panes.json`, and keys come back as output, as a local echo would.
public struct DemoPanes: Sendable {
    public struct Pane: Codable, Equatable, Sendable {
        public struct Cursor: Codable, Equatable, Sendable {
            public var x: Int
            public var y: Int
        }

        public var cols: Int
        public var rows: Int
        public var cursor: Cursor
        /// Lines `line 1` … `line <history>` above the screen.
        public var history: Int?
        /// The pane prints `tick <n>` while open.
        public var tick: Bool?
        /// The screen, one line per row.
        public var text: String
    }

    private struct Computer: Decodable {
        let host: String
        let panes: [String: Pane]
    }

    private struct Open: Sendable {
        let id: String
        var seq: UInt64
    }

    public let host: String
    /// The panes by phone id.
    public var panes: [String: Pane]
    private var open: [String: Open] = [:]
    private var opens = 0

    public init(fixture: Data, host: String) throws {
        let computers = try JSONDecoder().decode([Computer].self, from: fixture)
        self.host = host
        panes = computers.first(where: { $0.host == host })?.panes ?? [:]
    }

    /// The streams open now.
    public var streams: Set<String> { Set(open.keys) }

    /// The service's hello: the phone mark, and `panes` unless a test asks for an older host.
    public func hello(panes: Bool) -> Data {
        Self.line("hello", id: nil, Hello(version: PhoneStream.version, host: host, phone: true, panes: panes))
    }

    /// The lines that answer one line of the phone.
    public mutating func answer(_ line: Data) -> [Data] {
        let decoder = JSONDecoder()
        guard let head = try? decoder.decode(Head.self, from: line) else { return [] }
        switch head.kind {
        case "open":
            guard let body = try? decoder.decode(Body<PaneOpen>.self, from: line).body else { return [] }
            return [Self.line("opened", id: head.id, opened(body))]
        case "input":
            guard let body = try? decoder.decode(Body<PaneInput>.self, from: line).body,
                  let echo = output(body.stream, body.data) else { return [] }
            return [echo]
        case "close":
            if let body = try? decoder.decode(Body<PaneClose>.self, from: line).body {
                open[body.stream] = nil
            }
        case "ping":
            return [Self.line("pong", id: head.id, Empty())]
        default:
            break
        }
        return []
    }

    /// `tick <n>` on every open stream of a pane that ticks.
    public mutating func tick(_ n: Int) -> [Data] {
        var lines: [Data] = []
        for (stream, o) in open.sorted(by: { $0.key < $1.key }) where panes[o.id]?.tick == true {
            if let line = output(stream, Data("\r\ntick \(n)".utf8)) { lines.append(line) }
        }
        return lines
    }

    /// Ends an open stream, as a pane that exits does.
    public mutating func end(_ stream: String) -> Data? {
        guard open.removeValue(forKey: stream) != nil else { return nil }
        return Self.line("ended", id: nil, PaneEnded(stream: stream, why: PaneCode.gone))
    }

    private mutating func opened(_ request: PaneOpen) -> PaneOpened {
        guard let pane = panes[request.id] else {
            return PaneOpened(stream: "", err: "the session ended", code: PaneCode.gone)
        }
        opens += 1
        let stream = "demo-\(opens)"
        open[stream] = Open(id: request.id, seq: 0)
        let history = (0..<(pane.history ?? 0)).map { "line \($0 + 1)\n" }.joined()
        return PaneOpened(stream: stream, snapshot: PaneSnapshot(
            seq: 0, cols: pane.cols, rows: pane.rows, cursorX: pane.cursor.x, cursorY: pane.cursor.y,
            alt: false, cursorOn: true, keypadCursor: false, keypad: false,
            scrollUpper: 0, scrollLower: pane.rows - 1, text: history + pane.text
        ))
    }

    private mutating func output(_ stream: String, _ data: Data) -> Data? {
        guard var o = open[stream] else { return nil }
        o.seq += 1
        open[stream] = o
        return Self.line("output", id: nil, PaneOutput(stream: stream, seq: o.seq, data: data))
    }

    private static func line<B: Encodable>(_ kind: String, id: String?, _ body: B) -> Data {
        var data = (try? JSONEncoder().encode(Envelope(kind: kind, id: id, body: body))) ?? Data()
        data.append(0x0A)
        return data
    }
}

private struct Head: Decodable {
    let kind: String
    let id: String?
}

private struct Body<B: Decodable>: Decodable {
    let body: B
}

private struct Envelope<B: Encodable>: Encodable {
    let kind: String
    let id: String?
    let body: B
}

private struct Hello: Encodable {
    let version: Int
    let host: String
    let phone: Bool
    let panes: Bool
}

private struct Empty: Encodable {}
