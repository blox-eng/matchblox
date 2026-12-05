import Foundation

/// What a belt key shows: its label, the size of the label, the agent's mark on a command,
/// and the words VoiceOver says for it.
public struct KeyFace: Equatable, Sendable {
    public enum Size: Sendable, Equatable {
        /// One glyph: `◂`, `⇞`, a digit.
        case glyph
        /// The two-cell arrows and Return, the keys a thumb looks for most.
        case big
        /// A key name or a command: `Esc`, `⇧Tab`, `compact`.
        case word
    }

    public let label: String
    public let size: Size
    /// The asset name of the agent's mark, on a command key only.
    public let mark: String?
    public let isCommand: Bool
    public let spoken: String

    private static let spokenNames = [
        "◂": "Back to matchblox", "↑": "Up", "↓": "Down", "←": "Left", "→": "Right",
        "⏎": "Return", "Tab": "Tab", "⇧Tab": "Shift Tab", "Esc": "Escape", "⌫": "Delete",
        "⇞": "Page up", "⇟": "Page down", "/": "Slash", "^C": "Interrupt", "Ctrl": "Control", "Wheel": "Match head",
    ]

    public init(_ key: BeltKey, in catalog: KeyCatalog) {
        if let board = BoardBelt.label(of: key.id) {
            label = board
            size = board.count > 1 ? .word : .glyph
            mark = nil
            isCommand = false
            spoken = BoardBelt.spoken(of: key.id) ?? board
            return
        }
        if let review = ReviewBelt.label(of: key.id) {
            label = review
            size = review.count > 1 ? .word : .glyph
            mark = nil
            isCommand = false
            spoken = ReviewBelt.spoken(of: key.id) ?? review
            return
        }
        if let command = catalog.command(key.id) {
            label = command.label
            size = .word
            mark = AgentMark.asset(command.agent)
            isCommand = true
            spoken = "/\(command.label), \(AgentMark.name(command.agent) ?? command.agent)"
            return
        }
        label = key.id
        size = key.cells == 2 ? .big : key.id.count > 1 ? .word : .glyph
        mark = nil
        isCommand = false
        if let name = Self.spokenNames[key.id] {
            spoken = name
        } else if key.id.hasPrefix("^") {
            spoken = "Control \(key.id.dropFirst())"
        } else {
            spoken = key.id
        }
    }
}

extension KeyCatalog {
    /// The mark of an agent's commands (`AgentMark.asset`), or nil for an agent with none.
    public func mark(of agent: String?) -> String? {
        guard let agent, commands.contains(where: { $0.agent == agent }) else { return nil }
        return AgentMark.asset(agent)
    }
}

extension BeltLayout {
    /// The UserDefaults key of the layout in use.
    public static let storeKey = "belt.layout"

    /// Steer until the builder picks another; a stored value the app does not know is Steer, and
    /// so is Review, which is no pick.
    public static func load(from store: UserDefaults) -> BeltLayout {
        let stored = store.string(forKey: storeKey).flatMap(BeltLayout.init(rawValue:)) ?? .steer
        return stored == .review ? .steer : stored
    }

    public func save(to store: UserDefaults) {
        store.set(rawValue, forKey: Self.storeKey)
    }

    /// A session is the agent's own terminal: Board and tmux are the console's layouts, and
    /// their keys mean nothing there.
    public static let inSession: [BeltLayout] = [.steer, .commands, .mine]

    /// The layout a session shows: this one, or Steer for a console's layout.
    public var forSession: BeltLayout { Self.inSession.contains(self) ? self : .steer }

    /// A pick on a real host is the person's setting. A pick in the demo lasts for that console,
    /// so a real host's belt opens as it did before the demo.
    public func savePick(inDemo: Bool, to store: UserDefaults) {
        if !inDemo { save(to: store) }
    }
}
