import Foundation

/// What the Mac's voice key holds: a tap listens for one session, the next tap stops, and the
/// words are typed into that session's prompt with no Enter: only the person's own Enter sends
/// them. A new selection drops them, so they never reach another session.
///
/// Each start is a hold with its own number. The microphone, the speech model and the
/// transcriber answer later, so each of their answers names its hold, and an answer for a hold
/// that was let go, replaced or dropped changes nothing. A hold let go before the microphone is
/// allowed never records.
public struct VoiceDraft: Equatable, Sendable {
    public typealias Hold = UInt64

    public enum State: Equatable, Sendable {
        case idle
        case listening(target: String)
        /// The key is up; the transcriber still gives its last words.
        case finishing(target: String)
        case preview(text: String, target: String)
        case refused(String)
    }

    public private(set) var state: State = .idle
    private var hold: Hold = 0
    /// The microphone was allowed for this hold: it records.
    private var recording = false
    private var heardText = ""

    public init() {}

    /// The key went down. Nil, and a refusal line, when no session is selected: nothing asks for
    /// the microphone then.
    public mutating func press(target: String?) -> Hold? {
        next()
        guard let target else {
            state = .refused("Select a session first")
            return nil
        }
        state = .listening(target: target)
        return hold
    }

    /// The microphone answered for `hold`. True: start recording now. False: do not record, for
    /// the hold is over or the person said no.
    public mutating func permit(_ allowed: Bool, for hold: Hold) -> Bool {
        guard hold == self.hold, case .listening = state else { return false }
        guard allowed else {
            state = .refused("Turn on Microphone and Speech Recognition for matchblox in System Settings › Privacy & Security")
            return false
        }
        recording = true
        return true
    }

    /// Whether `hold` may still record: the recorder checks it before it turns the microphone on.
    public func isLive(_ hold: Hold) -> Bool {
        guard hold == self.hold, recording else { return false }
        if case .listening = state { return true }
        return false
    }

    /// The transcript of `hold` so far; each call replaces the last.
    public mutating func heard(_ text: String, for hold: Hold) {
        guard hold == self.hold else { return }
        switch state {
        case .listening, .finishing: heardText = text
        default: break
        }
    }

    /// The key came up. The hold to finish, or nil when nothing records: then the draft is idle.
    public mutating func release() -> Hold? {
        guard case .listening(let target) = state else { return nil }
        guard recording else {
            next()
            state = .idle
            return nil
        }
        state = .finishing(target: target)
        return hold
    }

    /// The transcriber of `hold` is done: its words wait for Return.
    public mutating func finished(_ hold: Hold) {
        guard hold == self.hold, case .finishing(let target) = state else { return }
        let text = Self.clean(heardText)
        next()
        state = text.isEmpty ? .idle : .preview(text: text, target: target)
    }

    /// The recorder of `hold` could not start: the line says why, and nothing records.
    public mutating func failed(_ why: String, for hold: Hold) {
        guard hold == self.hold else { return }
        switch state {
        case .listening, .finishing:
            next()
            state = .refused("Voice could not start: " + why)
        default:
            break
        }
    }

    public mutating func targetChanged(to target: String?) {
        next()
        state = .idle
    }

    /// The words for the target, once; the draft is idle after.
    public mutating func send() -> (text: String, target: String)? {
        guard case .preview(let text, let target) = state else { return nil }
        state = .idle
        return (text, target)
    }

    public mutating func drop() {
        next()
        state = .idle
    }

    /// The words cannot go where they were spoken for: the line says why, and they are dropped.
    public mutating func refuse(_ why: String) {
        next()
        state = .refused(why)
    }

    /// The bytes that type `text` into a terminal's prompt, as a paste when the program there
    /// takes pastes. Never an Enter: the text is cleaned of every key first.
    public static func typed(_ text: String, bracketed: Bool) -> [UInt8] {
        let words = Array(clean(text).utf8)
        guard bracketed, !words.isEmpty else { return words }
        return Array("\u{1b}[200~".utf8) + words + Array("\u{1b}[201~".utf8)
    }

    /// A new hold number: every answer for the old one is ignored from now on.
    private mutating func next() {
        hold &+= 1
        recording = false
        heardText = ""
    }

    /// Text with no key in it: every control character becomes a space, runs of spaces become
    /// one, and the ends are trimmed. Speech can then never press Enter or Esc.
    public static func clean(_ text: String) -> String {
        let spaced = String(text.unicodeScalars.map { scalar -> Character in
            scalar.properties.generalCategory == .control || scalar.value == 0x7f ? " " : Character(scalar)
        })
        return spaced.split(whereSeparator: { $0 == " " }).joined(separator: " ")
    }
}
