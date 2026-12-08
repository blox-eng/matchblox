/// Where Pocket's list sits beside the open session (the owner, 2026-12-07): on a wide screen
/// the list is a sidebar, as in the Mac app; on a narrow one the session fills the screen and
/// the list slides in over it from the left.
public enum DeckLayout: Equatable, Sendable {
    /// Narrow, no session open: the list fills the screen, as Pocket's home always has.
    case list
    /// Narrow, a session open: it fills the screen; with `drawer`, the list lies over it.
    case session(drawer: Bool)
    /// Wide: the list on the left, and the open session, or an empty pane, beside it.
    case side(open: Bool)
    /// Wide, the list folded away: the open session fills the screen.
    case folded

    public static func of(wide: Bool, open: Bool, drawer: Bool, folded: Bool) -> DeckLayout {
        if wide { return open && folded ? .folded : .side(open: open) }
        return open ? .session(drawer: drawer) : .list
    }

    /// The list can be seen and touched.
    public var showsList: Bool {
        switch self {
        case .list, .side, .session(drawer: true): true
        case .session(drawer: false), .folded: false
        }
    }
}
