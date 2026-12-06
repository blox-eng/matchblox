/// The way back into Pocket: the console the builder left keeps its screen.
extension Opening {
    /// The cover shows on the first connect, for a `page` (an ended console or a key that needs
    /// a new scan: their way on is in the cover), and while the app is away from the screen, so
    /// the app switcher's snapshot holds no console. A console that was live keeps its last
    /// screen while it connects again, and under a failure Try again fixes: the banner says it.
    public static func coverShows(live: Bool, page: Bool, wasLive: Bool, away: Bool) -> Bool {
        if away { return true }
        if live { return false }
        return page || !wasLive
    }
}
