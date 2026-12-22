import Foundation

/// A Claude Code permission mode, by the name the wire gives it (`PhoneSession.mode`, the
/// `mode:` act's text), with its look in the chat.
public enum ChatMode: String, CaseIterable, Sendable {
    case `default`
    case acceptEdits
    case plan
    case auto
    case bypassPermissions

    /// The colour of the input in the mode.
    public enum Tint: Sendable {
        case plain, plan, amber
    }

    /// What a switch to a mode that runs without asking asks first.
    public static let widenQuestion = "Runs without asking. Switch?"

    /// The chip's words: Claude Code's own name for the mode.
    public var label: String {
        switch self {
        case .default: "Manual"
        case .acceptEdits: "Accept edits"
        case .plan: "Plan"
        case .auto: "Auto"
        case .bypassPermissions: "Bypass"
        }
    }

    /// The agent runs without asking in this mode: a switch to it is confirmed first, and the
    /// service refuses it without the confirm.
    public var widens: Bool {
        self == .acceptEdits || self == .auto || self == .bypassPermissions
    }

    public var tint: Tint {
        switch self {
        case .plan: .plan
        case .auto, .bypassPermissions: .amber
        case .default, .acceptEdits: .plain
        }
    }

    /// The input's placeholder, when the mode has its own.
    public var placeholder: String? {
        self == .plan ? "Plan with Claude…" : nil
    }

    /// The line by the input, when the mode needs one.
    public var note: String? {
        tint == .amber ? "Runs without asking" : nil
    }

    /// The chip's words for the mode while it waits for the agent's turn to end.
    public var queuedLabel: String { label + " · after this turn" }

    /// The line over the input while the mode waits for the agent's turn to end.
    public var queuedNote: String { label + " applies after this turn." }

    /// The word on an edit's row.
    public var editLabel: String {
        self == .acceptEdits ? "Applied" : "Changed"
    }
}
