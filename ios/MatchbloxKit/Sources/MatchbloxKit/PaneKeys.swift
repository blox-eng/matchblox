/// What a belt key does on a session's own pane. The belt was made for the console, where tmux
/// reads matchblox's own codes (`ESC _matchblox… ESC \`). A pane is the agent's input: such a
/// code would reach it as typed text.
public enum PaneKey: Equatable, Sendable {
    /// `◂ matchblox`: leave the session, as the top bar's back does.
    case back
    /// The agent gets the bytes.
    case send([UInt8])
    /// A console's act: it means nothing in a pane, and nothing is sent.
    case drop

    public init(_ bytes: [UInt8]) {
        if bytes == HomeKey.bytes {
            self = .back
        } else if bytes.starts(with: Self.ownCode) {
            self = .drop
        } else {
            self = .send(bytes)
        }
    }

    private static let ownCode = Array("\u{1b}_matchblox".utf8)
}
