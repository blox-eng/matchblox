import Foundation

/// What a computer's link says about one open session.
public enum PaneEvent: Equatable, Sendable {
    case opened(PaneOpened)
    case output(PaneOutput)
    case ended(why: String)
    /// The link dropped: the screen keeps its last frame, dimmed.
    case dimmed
    /// Pocket hung up on purpose (the background grace): the screen keeps its last frame as it
    /// is, with no line, until the link is back.
    case held
    case live
    /// The desk lost the link to the session's machine and reconnects there by itself: the
    /// screen keeps its last frame, dimmed, and Try again on this phone's link would not help.
    case machineDropped
    /// The desk reaches the session's machine again.
    case machineBack
    /// No open was sent: `code` is a `PaneCode`, or `matchblox` for a host that streams no panes.
    case refused(code: String)
    /// The link stopped and does not come back by itself: `line` says the fix.
    case stopped(line: String)
}

/// One open session: the bytes its terminal draws, in the stream's order, and the keys it
/// sends, to its own stream only. Nothing here writes to disk.
public struct PaneScreen: Equatable, Sendable {
    public enum Phase: Equatable, Sendable {
        case opening
        case live
        case dimmed
        case held
        case ended(String)
        case refused(String)
    }

    /// The feed's name for the session: "" until the feed names it, and every line reads well
    /// without it.
    public var name: String
    /// The machine the session runs on.
    public let host: String
    /// The paired computer this phone's link reaches it through: `host` itself, or the desk
    /// that relays it.
    public let via: String
    public private(set) var phase = Phase.opening
    public private(set) var stream: String?
    public private(set) var seq: UInt64 = 0
    /// The output `lastFeed` keeps after a fresh screen, about a minute of a busy agent's
    /// redraws: past it the next fresh screen replaces the lot, so a long session's kept bytes
    /// stay bounded and a screen drawn again from them is still whole.
    public static let keptOutput = 1 << 20

    /// The bytes that draw the screen shown: the last fresh screen and the output after it, up to
    /// `keptOutput`; past it only the fresh screen, until the next one comes.
    public private(set) var lastFeed: [UInt8] = []
    /// Where the fresh screen ends in `lastFeed`.
    private var frameEnd = 0
    /// The line over a dimmed screen.
    public private(set) var reach: String?
    /// The output skipped a number or passed `keptOutput`: nothing more draws until a fresh screen comes.
    public private(set) var needsSnapshot = false
    /// Dimmed because the desk lost the session's machine, not this phone's link.
    public private(set) var reconnecting = false

    public init(name: String, host: String, via: String? = nil) {
        self.name = name
        self.host = host
        self.via = via ?? host
    }

    /// The line under the top bar while the pane opens.
    public var openingLine: String { Self.openingLine(name: name, host: host) }

    public static func openingLine(name: String, host: String) -> String {
        "Opening \(called(name)) on \(host)…"
    }

    /// A session whose host has no link on this phone: pairing is the fix, so no Try again.
    public static func notPairedLine(host: String) -> String {
        "\(host) is not paired on this phone. Pair it from home."
    }

    /// The session's name, or `a session` while it has none; `first` starts a sentence.
    private static func called(_ name: String, first: Bool = false) -> String {
        name.isEmpty ? (first ? "A session" : "a session") : name
    }

    /// The bytes to draw, if any.
    public mutating func apply(_ e: PaneEvent) -> [UInt8]? {
        switch e {
        case .opened(let opened):
            if let snap = opened.snapshot {
                stream = opened.stream
                return fresh(snap, seq: snap.seq)
            }
            if !opened.resumed {
                stop(opened.code, err: opened.err)
            } else if opened.stream == stream {
                phase = .live
                reach = nil
            } else {
                needsSnapshot = true
            }
        case .output(let out):
            guard out.stream == stream, out.seq > seq else { return nil }
            if let snap = out.reset { return fresh(snap, seq: out.seq) }
            guard !needsSnapshot, out.seq == seq + 1 else {
                needsSnapshot = true
                return nil
            }
            seq = out.seq
            let bytes = [UInt8](out.data)
            if lastFeed.count - frameEnd + bytes.count > Self.keptOutput {
                lastFeed.removeSubrange(frameEnd...)
                needsSnapshot = true
            } else {
                lastFeed += bytes
            }
            return bytes
        case .ended(let why):
            // A relayed stream the desk ends for its machine says why in its own words.
            if why.isEmpty || why == PaneCode.gone {
                stop(PaneCode.gone)
            } else {
                stream = nil
                reach = nil
                reconnecting = false
                phase = .refused(why)
            }
        case .dimmed:
            // This phone's own link dropping says more than the desk's link to the machine.
            guard phase == .live || phase == .opening || phase == .held || reconnecting else { return nil }
            phase = .dimmed
            reach = "Can't reach \(via) · trying again"
            reconnecting = false
        case .held:
            guard phase == .live else { return nil }
            phase = .held
        case .live:
            guard phase == .dimmed else { return nil }
            phase = stream == nil ? .opening : .live
            reach = nil
            reconnecting = false
        case .machineDropped:
            guard phase == .live || phase == .opening else { return nil }
            phase = .dimmed
            reach = "\(host) dropped — reconnecting"
            reconnecting = true
        case .machineBack:
            guard reconnecting else { return nil }
            reconnecting = false
            if phase == .dimmed {
                phase = stream == nil ? .opening : .live
                reach = nil
            }
        case .refused(let code):
            stop(code)
        case .stopped(let line):
            stream = nil
            reach = nil
            reconnecting = false
            phase = .refused(line)
        }
        return nil
    }

    /// Nil unless this screen is live on a stream: a key never waits for another one.
    public func input(_ bytes: [UInt8]) -> PaneInput? {
        guard phase == .live, let stream else { return nil }
        return PaneInput(stream: stream, data: Data(bytes))
    }

    public mutating func close() {
        stream = nil
    }

    private mutating func fresh(_ snap: PaneSnapshot, seq: UInt64) -> [UInt8] {
        self.seq = seq
        needsSnapshot = false
        phase = .live
        reach = nil
        reconnecting = false
        lastFeed = Self.frame(snap)
        frameEnd = lastFeed.count
        return lastFeed
    }

    /// `err` is the host's own words, said when the code names no known case.
    private mutating func stop(_ code: String, err: String = "") {
        stream = nil
        reach = nil
        reconnecting = false
        switch code {
        case PaneCode.gone: phase = .ended("\(Self.called(name, first: true)) ended on \(host)")
        case PaneCode.refused: phase = .refused("Can't open \(Self.called(name)) on \(host). Run matchblox pair on \(via) again.")
        case PaneCode.noTmux: phase = .refused("\(Self.called(name, first: true)) runs outside tmux on \(host). Run it inside tmux to open it here.")
        case PaneCode.tmux: phase = .refused(Opening.updateLine(host: host, need: .tmux))
        case "matchblox": phase = .refused(Opening.updateLine(host: via, need: .matchblox))
        case "pocket": phase = .refused(Opening.updateLine(host: via, need: .pocket))
        case PaneCode.notListed: phase = .refused("That session is not on this list")
        case PaneCode.full: phase = .refused("Pocket holds 8 sessions on \(via). An unused one closes within 30 s; then tap Try again.")
        default: phase = .refused("Can't open \(Self.called(name)) on \(host)\(err.isEmpty ? "" : ": \(err)"). Tap Try again.")
        }
    }

    /// One frame that re-creates the host's pane: a reset, its history and screen, the cursor,
    /// then the modes tmux reports. In the alternate screen the history goes to the main
    /// screen's scrollback first.
    static func frame(_ s: PaneSnapshot) -> [UInt8] {
        let newline = UInt8(ascii: "\n")
        let crlf = Array("\r\n".utf8)
        var lines = Array(s.text.utf8).split(separator: newline, omittingEmptySubsequences: false)
        if s.text.utf8.last == newline { lines.removeLast() }
        let screen = s.alt ? min(s.rows, lines.count) : lines.count

        var out = Array("\u{1b}c".utf8)
        for line in lines.dropLast(screen) {
            out += line
            out += crlf
        }
        if s.alt { out += Array("\u{1b}[?1049h\u{1b}[H".utf8) }
        out += Array(lines.suffix(screen).joined(separator: crlf))

        let cursor = Array("\u{1b}[\(s.cursorY + 1);\(s.cursorX + 1)H".utf8)
        out += cursor
        if !s.cursorOn { out += Array("\u{1b}[?25l".utf8) }
        if s.keypadCursor { out += Array("\u{1b}[?1h".utf8) }
        if s.keypad { out += Array("\u{1b}=".utf8) }
        if s.scrollUpper != 0 || s.scrollLower != s.rows - 1 {
            out += Array("\u{1b}[\(s.scrollUpper + 1);\(s.scrollLower + 1)r".utf8) + cursor
        }
        for (on, mode) in [(s.mouseStandard, 1000), (s.mouseButton, 1002), (s.mouseAny, 1003), (s.mouseSGR, 1006)] where on {
            out += Array("\u{1b}[?\(mode)h".utf8)
        }
        return out
    }
}
