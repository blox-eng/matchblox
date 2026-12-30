import Foundation

/// One demo computer's side of the pane stream, in process: each listed session has a pane in
/// `testdata/phone/demo-panes.json`, and keys come back as output, as a local echo would. The
/// panes of the other computers there are the machines it relays to: an open that names one
/// opens its panes, as the desk relays them. The
/// pane takes the phone's rows, as a host sizes it, with its last line on the bottom row.
public struct DemoPanes: Sendable {
    public struct Pane: Codable, Equatable, Sendable {
        public struct Cursor: Codable, Equatable, Sendable {
            public var x: Int
            public var y: Int
        }

        public var cols: Int
        public var rows: Int
        /// The column the prompt leaves the cursor at; its row is the bottom row.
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
        /// The machine the open named; "" for this computer's own.
        let machine: String
        var seq: UInt64
        var cols: Int
        var rows: Int
        /// The keys echoed on the prompt's line: a new size draws them again.
        var typed = Data()
    }

    public let host: String
    /// The panes by phone id.
    public var panes: [String: Pane]
    /// The panes of each machine it relays to, by its name, then by phone id.
    public var relayed: [String: [String: Pane]]
    private var open: [String: Open] = [:]
    private var opens = 0

    public init(fixture: Data, host: String) throws {
        let computers = try JSONDecoder().decode([Computer].self, from: fixture)
        self.host = host
        panes = computers.first(where: { $0.host == host })?.panes ?? [:]
        relayed = Dictionary(computers.filter { $0.host != host }.map { ($0.host, $0.panes) }, uniquingKeysWith: { a, _ in a })
    }

    /// The machine an open stream's session runs on: "" for this computer's own.
    public func machine(of stream: String) -> String? {
        open[stream]?.machine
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
            open[body.stream]?.typed.append(body.data)
            return [echo]
        case "size":
            guard let body = try? decoder.decode(Body<PaneSize>.self, from: line).body,
                  var o = open[body.stream], let pane = pane(of: o) else { return [] }
            o.seq += 1
            o.cols = body.cols
            o.rows = body.rows
            open[body.stream] = o
            return [Self.line("output", id: nil, PaneOutput(stream: body.stream, seq: o.seq, reset: Self.snapshot(pane, o)))]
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

    /// `tick <n>` on every open stream of a pane that ticks, above the prompt: as an agent does,
    /// the pane clears the line the builder types, prints, and draws that line again.
    public mutating func tick(_ n: Int) -> [Data] {
        var lines: [Data] = []
        for (stream, o) in open.sorted(by: { $0.key < $1.key }) {
            guard let pane = pane(of: o), pane.tick == true else { continue }
            let prompt = pane.text.split(separator: "\n", omittingEmptySubsequences: false).last ?? ""
            let above = (pane.cursor.x + o.typed.count - 1) / max(1, o.cols)
            let toItsStart = above > 0 ? "\u{1B}[\(above)A\r" : "\r"
            let redrawn = Data("\(toItsStart)\u{1B}[Jtick \(n)\r\n\(prompt)".utf8) + o.typed
            if let line = output(stream, redrawn) { lines.append(line) }
        }
        return lines
    }

    /// Ends an open stream, as a pane that exits does.
    public mutating func end(_ stream: String) -> Data? {
        guard open.removeValue(forKey: stream) != nil else { return nil }
        return Self.line("ended", id: nil, PaneEnded(stream: stream, why: PaneCode.gone))
    }

    /// As the desk: a session of another machine than the open names was never listed so.
    private mutating func opened(_ request: PaneOpen) -> PaneOpened {
        let machine = request.host == host ? "" : request.host ?? ""
        let shown = machine.isEmpty ? panes : relayed[machine] ?? [:]
        guard let pane = shown[request.id] else {
            let elsewhere = ([panes] + relayed.values).contains { $0[request.id] != nil }
            return elsewhere
                ? PaneOpened(stream: "", code: PaneCode.notListed)
                : PaneOpened(stream: "", err: "the session ended", code: PaneCode.gone)
        }
        opens += 1
        let stream = "demo-\(opens)"
        let o = Open(id: request.id, machine: machine, seq: 0, cols: request.cols, rows: request.rows)
        open[stream] = o
        return PaneOpened(stream: stream, snapshot: Self.snapshot(pane, o))
    }

    private func pane(of o: Open) -> Pane? {
        o.machine.isEmpty ? panes[o.id] : relayed[o.machine]?[o.id]
    }

    /// The pane at the phone's rows: history, then the screen, its last line on the bottom row. A
    /// short pane gets blank lines above it.
    private static func snapshot(_ pane: Pane, _ o: Open) -> PaneSnapshot {
        let history = (0..<(pane.history ?? 0)).map { "line \($0 + 1)\n" }.joined()
        let text = history + pane.text + String(decoding: o.typed, as: UTF8.self)
        let lines = text.split(separator: "\n", omittingEmptySubsequences: false).count
        return PaneSnapshot(
            seq: o.seq, cols: pane.cols, rows: o.rows, cursorX: pane.cursor.x + o.typed.count, cursorY: o.rows - 1,
            alt: false, cursorOn: true, keypadCursor: false, keypad: false,
            scrollUpper: 0, scrollLower: o.rows - 1, text: String(repeating: "\n", count: max(0, o.rows - lines)) + text
        )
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
