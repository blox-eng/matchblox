import Foundation

// The pane stream's wire (`proto/pane.go`): Pocket opens one listed session by its phone id and
// gets its screen, then its output. Byte fields are `Data`, base64 on the wire as Go's `[]byte`.

/// Why an open failed, in `PaneOpened.code`.
public enum PaneCode {
    public static let gone = "gone"
    public static let noTmux = "notmux"
    public static let tmux = "tmux"
    public static let refused = "refused"
    public static let full = "full"
    /// The desk never listed this session or machine.
    public static let notListed = "notlisted"
}

public struct PaneOpen: Codable, Equatable, Sendable {
    public var id: String
    /// The machine the session runs on, through the desk; nil for the desk itself.
    public var host: String?
    public var cols: Int
    public var rows: Int
    public var resume: PaneResume?

    public init(id: String, host: String? = nil, cols: Int, rows: Int, resume: PaneResume? = nil) {
        self.id = id
        self.host = host
        self.cols = cols
        self.rows = rows
        self.resume = resume
    }
}

public struct PaneResume: Codable, Equatable, Sendable {
    public var stream: String
    public var seq: UInt64

    public init(stream: String, seq: UInt64) {
        self.stream = stream
        self.seq = seq
    }
}

public struct PaneOpened: Codable, Equatable, Sendable {
    public var stream: String
    public var err: String
    public var code: String
    public var resumed: Bool
    public var snapshot: PaneSnapshot?

    public init(stream: String, err: String = "", code: String = "", resumed: Bool = false, snapshot: PaneSnapshot? = nil) {
        self.stream = stream
        self.err = err
        self.code = code
        self.resumed = resumed
        self.snapshot = snapshot
    }
}

public struct PaneSnapshot: Codable, Equatable, Sendable {
    /// The most history a snapshot carries off the computer (`proto.SnapshotLines`): the session
    /// screen keeps no more above its screen, whatever a snapshot holds.
    public static let historyLines = 2000

    public var seq: UInt64
    public var cols: Int
    public var rows: Int
    public var cursorX: Int
    public var cursorY: Int
    public var alt: Bool
    public var cursorOn: Bool
    public var keypadCursor: Bool
    public var keypad: Bool
    public var scrollUpper: Int
    public var scrollLower: Int
    /// The mouse modes the agent turned on (DECSET 1000, 1002, 1003, 1006). An older computer
    /// sends none: they read as off.
    public var mouseStandard = false
    public var mouseButton = false
    public var mouseAny = false
    public var mouseSGR = false
    public var text: String

    public init(
        seq: UInt64, cols: Int, rows: Int, cursorX: Int, cursorY: Int, alt: Bool, cursorOn: Bool,
        keypadCursor: Bool, keypad: Bool, scrollUpper: Int, scrollLower: Int, text: String
    ) {
        self.seq = seq
        self.cols = cols
        self.rows = rows
        self.cursorX = cursorX
        self.cursorY = cursorY
        self.alt = alt
        self.cursorOn = cursorOn
        self.keypadCursor = keypadCursor
        self.keypad = keypad
        self.scrollUpper = scrollUpper
        self.scrollLower = scrollLower
        self.text = text
    }

    enum CodingKeys: String, CodingKey {
        case seq, cols, rows, alt, keypad, text
        case cursorX = "cursor_x"
        case cursorY = "cursor_y"
        case cursorOn = "cursor_on"
        case keypadCursor = "keypad_cursor"
        case scrollUpper = "scroll_upper"
        case scrollLower = "scroll_lower"
        case mouseStandard = "mouse_standard"
        case mouseButton = "mouse_button"
        case mouseAny = "mouse_any"
        case mouseSGR = "mouse_sgr"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        seq = try c.decode(UInt64.self, forKey: .seq)
        cols = try c.decode(Int.self, forKey: .cols)
        rows = try c.decode(Int.self, forKey: .rows)
        cursorX = try c.decode(Int.self, forKey: .cursorX)
        cursorY = try c.decode(Int.self, forKey: .cursorY)
        alt = try c.decode(Bool.self, forKey: .alt)
        cursorOn = try c.decode(Bool.self, forKey: .cursorOn)
        keypadCursor = try c.decode(Bool.self, forKey: .keypadCursor)
        keypad = try c.decode(Bool.self, forKey: .keypad)
        scrollUpper = try c.decode(Int.self, forKey: .scrollUpper)
        scrollLower = try c.decode(Int.self, forKey: .scrollLower)
        mouseStandard = try c.decodeIfPresent(Bool.self, forKey: .mouseStandard) ?? false
        mouseButton = try c.decodeIfPresent(Bool.self, forKey: .mouseButton) ?? false
        mouseAny = try c.decodeIfPresent(Bool.self, forKey: .mouseAny) ?? false
        mouseSGR = try c.decodeIfPresent(Bool.self, forKey: .mouseSGR) ?? false
        text = try c.decode(String.self, forKey: .text)
    }
}

public struct PaneOutput: Codable, Equatable, Sendable {
    public var stream: String
    public var seq: UInt64
    public var data: Data
    public var reset: PaneSnapshot?

    public init(stream: String, seq: UInt64, data: Data = Data(), reset: PaneSnapshot? = nil) {
        self.stream = stream
        self.seq = seq
        self.data = data
        self.reset = reset
    }

    enum CodingKeys: String, CodingKey { case stream, seq, data, reset }

    // Go sends no bytes as `"data": null`.
    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        stream = try c.decode(String.self, forKey: .stream)
        seq = try c.decode(UInt64.self, forKey: .seq)
        data = try c.decodeIfPresent(Data.self, forKey: .data) ?? Data()
        reset = try c.decodeIfPresent(PaneSnapshot.self, forKey: .reset)
    }
}

public struct PaneInput: Codable, Equatable, Sendable {
    public var stream: String
    public var data: Data

    public init(stream: String, data: Data) {
        self.stream = stream
        self.data = data
    }
}

public struct PaneSize: Codable, Equatable, Sendable {
    public var stream: String
    public var cols: Int
    public var rows: Int

    public init(stream: String, cols: Int, rows: Int) {
        self.stream = stream
        self.cols = cols
        self.rows = rows
    }
}

public struct PaneClose: Codable, Equatable, Sendable {
    public var stream: String

    public init(stream: String) {
        self.stream = stream
    }
}

public struct PaneEnded: Codable, Equatable, Sendable {
    public var stream: String
    public var why: String

    public init(stream: String, why: String) {
        self.stream = stream
        self.why = why
    }
}
