import Foundation

/// What the Mac's voice key holds: it listens for one session, shows the words, and gives
/// them up only to the person's Enter. A new selection drops them, so they never reach another
/// session.
public struct VoiceDraft: Equatable, Sendable {
    public enum State: Equatable, Sendable {
        case idle
        case listening(target: String)
        case preview(text: String, target: String)
        case refused(String)
    }

    public private(set) var state: State = .idle
    private var heardText = ""

    public init() {}

    public mutating func press(target: String?, allowed: Bool) {
        heardText = ""
        guard let target else {
            state = .refused("Select a session first")
            return
        }
        guard allowed else {
            state = .refused("Turn on Microphone and Speech Recognition for matchblox in System Settings › Privacy & Security")
            return
        }
        state = .listening(target: target)
    }

    /// The transcript so far; each call replaces the last.
    public mutating func heard(_ text: String) {
        guard case .listening = state else { return }
        heardText = text
    }

    public mutating func release() {
        guard case .listening(let target) = state else { return }
        let text = Self.clean(heardText)
        heardText = ""
        state = text.isEmpty ? .idle : .preview(text: text, target: target)
    }

    public mutating func targetChanged(to target: String?) {
        heardText = ""
        state = .idle
    }

    /// The words for the target, once; the draft is idle after.
    public mutating func send() -> (text: String, target: String)? {
        guard case .preview(let text, let target) = state else { return nil }
        state = .idle
        return (text, target)
    }

    public mutating func drop() {
        heardText = ""
        state = .idle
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
