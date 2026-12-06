extension ReviewLine {
    /// The text cut at its changed words: each piece, and whether it is a changed word. Marks are
    /// UTF-8 byte offsets; one out of order or past the end is clamped, never trusted.
    public var pieces: [(text: String, marked: Bool)] {
        let bytes = Array(text.utf8)
        var out: [(text: String, marked: Bool)] = []
        var at = 0
        func add(_ to: Int, marked: Bool) {
            guard to > at else { return }
            out.append((String(decoding: bytes[at..<to], as: UTF8.self), marked))
            at = to
        }
        for mark in marks.sorted(by: { $0.from < $1.from }) {
            let from = min(max(mark.from, at), bytes.count)
            let to = min(max(mark.to, from), bytes.count)
            add(from, marked: false)
            add(to, marked: true)
        }
        add(bytes.count, marked: false)
        return out
    }
}

extension ReviewFile {
    /// The file's stat bar: of `width` cells, how many burn for added lines and how many are ash
    /// for removed ones. A side with any lines gets at least one cell.
    public func statCells(width: Int = 5) -> (added: Int, removed: Int) {
        let total = added + removed
        guard total > 0, width > 0 else { return (0, 0) }
        let cells = min(width, total)
        var burn = Int((Double(cells) * Double(added) / Double(total)).rounded())
        if added > 0 { burn = max(burn, 1) }
        if removed > 0 { burn = min(burn, cells - 1) }
        return (burn, cells - burn)
    }

    /// What the files list says of a file that cannot be drawn, or nil for one that can.
    public var cannotDraw: String? {
        if binary { return "binary" }
        if tooLarge { return "\(Self.grouped(added + removed)) lines · too large to draw · open in your editor" }
        return nil
    }

    /// `48,210`, whatever the phone's locale: the line reads as the desk's does.
    static func grouped(_ n: Int) -> String {
        var digits = String(n.magnitude)
        var out = ""
        while digits.count > 3 {
            out = "," + String(digits.suffix(3)) + out
            digits.removeLast(3)
        }
        return (n < 0 ? "-" : "") + digits + out
    }
}
