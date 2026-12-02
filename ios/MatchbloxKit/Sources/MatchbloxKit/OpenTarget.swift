/// The session a tapped link opens. Each connect opens it again until the console says the
/// person left it: back to the list (the console's marks) or into another pane. A live connect
/// on which the open never landed in a pane ends it too, so a session that ended is not opened
/// on each return.
public struct OpenTarget: Sendable {
    public private(set) var session: SessionTarget?
    /// The pane the open landed in on this connect.
    private var landed: String?
    private var live = false

    public init(_ session: SessionTarget?) {
        self.session = session
    }

    public mutating func jump(to session: SessionTarget) {
        self.session = session
        landed = nil
        live = false
    }

    public mutating func connecting() {
        landed = nil
        live = false
    }

    public mutating func becameLive() {
        live = true
    }

    /// True when the signal ended the target.
    public mutating func heard(_ signal: ConsoleSignal) -> Bool {
        guard session != nil else { return false }
        if let pane = signal.pane {
            guard let landed else {
                self.landed = pane
                return false
            }
            return pane != landed && clear()
        }
        return signal.marks && landed != nil && clear()
    }

    /// The connect closed. True when it ended the target: it was live and never landed.
    public mutating func ended() -> Bool {
        defer { live = false }
        return live && landed == nil && session != nil && clear()
    }

    private mutating func clear() -> Bool {
        session = nil
        landed = nil
        return true
    }
}
