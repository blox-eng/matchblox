/// The Review layout's keys: back, the match head, the agent's chat, and Finish. Each sends a
/// code of matchblox's own, which the review screen reads and a pane never gets (`PaneKey`).
/// A press of the head sends Return, as on every layout: in a review it comments.
public enum ReviewBelt {
    public enum Key: Equatable, Sendable {
        case back, chat, finish, comment
    }

    private struct Face {
        let key: Key
        let label: String
        let spoken: String
    }

    private static let faces: [String: Face] = [
        "review.back": Face(key: .back, label: "◂", spoken: "Back"),
        "review.chat": Face(key: .chat, label: "chat", spoken: "Open the chat"),
        "review.finish": Face(key: .finish, label: "finish", spoken: "Finish the review"),
    ]

    static let keys = [
        BeltKey(id: "review.back", cells: 1), BeltKey(id: KeyBar.wheel, cells: 2),
        BeltKey(id: "review.chat", cells: 2), BeltKey(id: "review.finish", cells: 2),
    ]

    /// The key a belt's bytes are on the review screen, or nil for bytes that mean nothing there.
    public static func key(_ bytes: [UInt8]) -> Key? {
        if bytes == HomeKey.bytes { return .back }
        if bytes == KeyBar.bytes(for: "⏎") { return .comment }
        return faces.first { code($0.key) == bytes }?.value.key
    }

    static func bytes(for id: String) -> [UInt8]? {
        faces[id] == nil ? nil : code(id)
    }

    static func label(of id: String) -> String? { faces[id]?.label }

    static func spoken(of id: String) -> String? { faces[id]?.spoken }

    private static func code(_ id: String) -> [UInt8] {
        Array("\u{1b}_matchblox;\(id)\u{1b}\\".utf8)
    }
}
