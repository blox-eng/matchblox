import Foundation

/// The state of the top session as the island draws it (design 0006 §6.6).
public enum TopState: String, Equatable, Sendable {
    case burns, waits, done, out, quiet
    /// A session that neither works nor waits: alive, so the match stays lit.
    case idle
}

/// What the island shows, as plain values: session dots in the desk's order,
/// subscription usage, and who needs the owner next.
public enum IslandLook {
    /// What the app's tray match draws: its state and where the front of the burn sits (0...1).
    public struct Match: Equatable, Sendable {
        public var state: TopState
        public var front: Double
        public init(state: TopState, front: Double) { self.state = state; self.front = front }
    }

    /// The state of the top session; no top session, or a state the phone does not know, is quiet.
    public static func state(_ top: IslandState.Top?) -> TopState {
        guard let top else { return .quiet }
        return TopState(rawValue: top.state) ?? .quiet
    }

    /// Whether a match burns: not when a limit stopped it or nothing runs.
    public static func lit(_ s: TopState) -> Bool { s != .out && s != .quiet }

    /// When a content state goes stale: the end of a wait's break-through, while it is
    /// still ahead. The system draws the activity again then, and the Usage face comes back.
    public static func staleDate(_ s: IslandState, now: Date) -> Date? {
        guard let end = breakThroughEnds(s), end > now else { return nil }
        return end
    }

    /// Where a tap and the button go: the top session by its id, on the machine the desk lists it
    /// on, to its answer sheet when it asks; else (idle, quiet, no id, or a machine tag `names`
    /// does not know) the host, which opens Needs you.
    public static func link(_ s: IslandState, names: IslandNames = IslandNames()) -> URL? {
        let home = OpenLink.pushed(host: s.host, id: nil)?.url
        guard let top = s.top, state(top) != .idle else { return home }
        if top.host.isEmpty { return OpenLink.pushed(host: s.host, id: top.id, ask: top.asks)?.url }
        guard let machine = names.machine(top.host) else { return home }
        return OpenLink.pushed(host: s.host, id: top.id, machine: machine, ask: top.asks)?.url
    }

    /// The link of one render: none for a face that shows nothing, so a tap there opens nothing.
    public static func link(_ s: IslandState, face: Face, names: IslandNames = IslandNames()) -> URL? {
        face == .nothing ? nil : link(s, names: names)
    }

    // MARK: the dots

    /// One session's dot: it waits for you, works, is idle, finished its turn, or a limit stopped it.
    public enum Dot: Character, Equatable, Sendable {
        case waits = "w", works = "b", idle = "i", done = "d", out = "o"
    }

    /// The compact island's dots, two rows beside the camera.
    public static let compactDots = 10
    /// The loading screen's dots: two rows of `dotsPerRow`.
    public static let wideDots = 24
    public static let dotsPerRow = 12
    /// The lock screen, the expanded island, the Smart Stack and CarPlay: all the desk sends, as
    /// up to two rows of dots, then `+N`.
    public static let glanceDots = 66

    /// The halo of a dot that waits (red) or works (yellow), as its opacity; the others are flat.
    public static func glow(_ d: Dot) -> Double? {
        switch d {
        case .waits: 0.60
        case .works: 0.48
        case .idle, .done, .out: nil
        }
    }

    /// The halo's size over the dot's.
    public static let glowSpread = 1.1

    /// Every session's dot in the desk's order; a letter the phone does not know is idle. An older
    /// desk sends no dots: its counts give them, the waits first.
    public static func dots(_ s: IslandState) -> [Dot] {
        guard !s.dots.isEmpty else {
            return Array(repeating: .waits, count: s.wait) + Array(repeating: .works, count: s.burn)
        }
        return s.dots.map { Dot(rawValue: $0) ?? .idle }
    }

    /// At most `max` dots in the desk's order, the slots going by rank (`capped`), and how many
    /// sessions are left out (the muted `+N`).
    public static func dotsShown(_ s: IslandState, max: Int) -> (dots: [Dot], more: Int) {
        let shown = capped(dots(s), max: max)
        return (shown.dots, shown.more + (s.dots.isEmpty ? 0 : s.more))
    }

    /// The home list's rows as the island's dots, by the letter the desk gives each row, and at
    /// most `max` as the island keeps them: the loading screen is the island it turns into.
    public static func dots(of sessions: [PhoneSession], max: Int = wideDots) -> [Dot] {
        capped(sessions.map { $0.dot.first.flatMap(Dot.init(rawValue:)) ?? .idle }, max: max).dots
    }

    /// The dot beside a group's name on home, in the island's colours: red for NEEDS YOU, yellow
    /// for WORKING, grey for QUIET, unlit for HELD and for SHIP, whose work is done and asks
    /// nothing; none for a group an older desk names.
    public static func dot(ofGroup name: String) -> Dot? {
        switch name {
        case "NEEDS YOU": .waits
        case "WORKING": .works
        case "QUIET": .idle
        case "HELD", "SHIP": .done
        default: nil
        }
    }

    /// Who gets a slot past the cap (#621): a wait, then work, then done or stopped by a limit,
    /// then idle. The kept dots stay in the desk's order. Go's `capDotsTo` is the same rule.
    private static func rank(_ d: Dot) -> Int {
        switch d {
        case .waits: 0
        case .works: 1
        case .done, .out: 2
        case .idle: 3
        }
    }

    private static func capped(_ all: [Dot], max: Int) -> (dots: [Dot], more: Int) {
        guard all.count > max else { return (all, 0) }
        var keep = Set<Int>()
        for r in 0...3 {
            for (i, d) in all.enumerated() where keep.count < max && rank(d) == r {
                keep.insert(i)
            }
        }
        let shown = all.indices.filter(keep.contains).map { all[$0] }
        return (shown, all.count - shown.count)
    }

    /// Where the compact island puts its dot `i`: the column counted from the camera, so the
    /// first two sit nearest it, and the row, top first.
    public static func compactSlot(_ i: Int) -> (column: Int, row: Int) { (i / 2, i % 2) }

    public static func dotMetrics(small: Bool) -> (size: Double, gap: Double) {
        small ? (8, 4) : (11, 5)
    }

    /// The most points a face draws in: past it the system cuts the view. The lock screen's is
    /// Apple's. The expanded island's 160 hold the camera's row and the margins too, so its lower
    /// part gets what is left. The small face is a widget of the Watch, 69.5 on the smallest and
    /// 81.5 on the largest: the system says which.
    public static let lockHeight = 160.0
    public static let expandedHeight = 104.0
    public static let smallHeight = 81.5

    /// The small face's accounts in a row: its narrowest screen has no width for four.
    public static let smallAccountColumns = 3

    /// The accounts of one row of `columns` cells, and how many it leaves to `+N`, which takes
    /// a cell.
    public static func accountRow(_ s: IslandState, columns: Int = lockAccountColumns) -> (accounts: [AccountUse], more: Int) {
        let all = s.accounts.count + s.moreAccounts
        let shown = all <= columns ? s.accounts : Array(s.accounts.prefix(columns - 1))
        return (shown, all - shown.count)
    }

    /// Small surfaces fill the first row. The phone balances two rows when all dots fit. With
    /// `rows` 1, the one row holds the dots that fit and the count of the rest.
    public static func dotRows(_ state: IslandState, width: Double, small: Bool, rows: Int = 2)
        -> (first: [Dot], second: [Dot], more: Int) {
        let (size, gap) = dotMetrics(small: small)
        let pitch = size + gap
        let capacity = max(0, Int((width + gap) / pitch))
        let all = dots(state)
        let left = state.dots.isEmpty ? 0 : state.more
        let full = capacity * (rows - 1) // the slots before the last row
        var slots = min(glanceDots, capacity * rows, all.count)
        // Reserve the suffix only on the last row, including when its digit count changes.
        while slots > full && slots < all.count + left {
            let suffix = Double(String(all.count + left - slots).count + 1) * 7.5
            if Double(slots - full) * pitch + suffix <= width { break }
            slots -= 1
        }
        let shown = capped(all, max: slots)
        let more = shown.more + left
        let balance = !small && more == 0 && slots > capacity
        let split = balance ? (slots + 1) / 2 : min(slots, capacity)
        return (Array(shown.dots.prefix(split)), Array(shown.dots.dropFirst(split)), more)
    }

    public static func sessionSummary(_ state: IslandState) -> (headline: String, detail: String) {
        let sessions = dots(state)
        let waiting = max(state.wait, sessions.filter { $0 == .waits }.count)
        let working = max(state.burn, sessions.filter { $0 == .works }.count)
        let ended = sessions.filter { $0 == .done }.count
        let limited = sessions.filter { $0 == .out }.count
        let headline: String
        if waiting > 0 {
            headline = waiting == 1 ? "1 needs you" : "\(waiting) need you"
        } else if limited > 0 {
            headline = "\(limited) limited"
        } else {
            headline = working > 0 ? "\(working) working" : "All quiet"
        }
        var detail: [String] = []
        if working > 0 && (waiting > 0 || limited > 0) { detail.append("\(working) working") }
        if limited > 0 && waiting > 0 { detail.append("\(limited) limited") }
        if ended > 0 { detail.append("\(ended) ended") }
        return (headline, detail.joined(separator: " · "))
    }

    /// The muted count past the dots shown; nil for none.
    public static func moreText(_ n: Int) -> String? { n > 0 ? "+\(n)" : nil }

    // MARK: account usage

    /// One percentage per measured account. Prefer the five-hour window and use the
    /// first reported window for plans with a different period.
    public static func glanceWindow(_ account: AccountUse) -> WindowUse? {
        account.windows.first { $0.name == "5h" } ?? account.windows.first
    }

    public static let lockAccountColumns = 4

    /// Leave space for the account grid before showing session details.
    public static func lockAccountRows(_ s: IslandState) -> Int {
        let count = s.accounts.count + (s.moreAccounts > 0 ? 1 : 0)
        return (count + lockAccountColumns - 1) / lockAccountColumns
    }

    /// A limit stopped the agents: a session is out and none works.
    public static func stopped(_ s: IslandState) -> Bool {
        let d = dots(s)
        return (d.contains(.out) || state(s.top) == .out) && s.burn == 0 && !d.contains(.works)
    }

    /// When the agents a limit stopped come back: the first stopped session's return, else the
    /// top's, else the first reset of a window the limit filled.
    public static func backAt(_ s: IslandState) -> Date? {
        s.back ?? (state(s.top) == .out ? s.top?.out : nil)
            ?? s.accounts.flatMap(\.windows).filter { $0.pct >= 100 && !$0.spent }.compactMap(\.resets).min()
    }

    /// `Back at 17:00`, the line of a face a limit stopped.
    public static func back(_ s: IslandState, zone: TimeZone = .current) -> String {
        backAt(s).map { "Back at \(clock($0, zone: zone))" } ?? "Back soon"
    }

    // MARK: beside the camera

    /// The compact island's right: `╿ N` while anything waits, else `✦ N` while work runs,
    /// else, when a limit stopped everything, the time it comes back.
    public enum Beside: Equatable, Sendable {
        case waits(Int), works(Int), back(String)

        public var text: String {
            switch self {
            case .waits(let n): "╿ \(n)"
            case .works(let n): "✦ \(n)"
            case .back(let at): at
            }
        }
    }

    public static func beside(_ s: IslandState, zone: TimeZone = .current) -> Beside? {
        let waits = max(s.wait, dots(s).filter { $0 == .waits }.count)
        if waits > 0 { return .waits(waits) }
        if s.burn > 0 { return .works(s.burn) }
        if stopped(s) { return .back(backAt(s).map { clock($0, zone: zone) } ?? "soon") }
        return nil
    }

    // MARK: who needs you

    /// One line under the dots: a session (with its machine when it is not the desk's own and
    /// what it asks, muted) or the state of all of them; the button only on the expanded island.
    public struct Line: Equatable, Sendable {
        public var name: String
        public var machine: String?
        public var detail: String?
        public var button: String?
        public init(name: String, machine: String? = nil, detail: String? = nil, button: String? = nil) {
            self.name = name; self.machine = machine; self.detail = detail; self.button = button
        }
    }

    /// What a session that needs the person wants.
    public static func ask(_ kind: String) -> String {
        switch kind {
        case "command": "asks to run a command"
        case "question": "asks you a question"
        case "review": "waits for your review"
        default: "finished its turn"
        }
    }

    /// The expanded island's line: the next session that needs the owner, with `Answer` when it
    /// asks and `Open` else; else `api and 2 more` that work; else `Back at 17:00`; else `All quiet`.
    public static func next(_ s: IslandState, names: IslandNames, zone: TimeZone = .current) -> Line {
        guard let top = s.top else { return calm(s, zone: zone) }
        switch state(top) {
        case .waits, .done:
            let need = s.needs.first { $0.n == top.n && $0.host == top.host }
            let detail = need.map { ask($0.kind) } ?? (state(top) == .done ? ask("done") : "waits for you")
            return Line(name: names.session(top.n), machine: names.machine(top.host), detail: detail, button: top.asks ? "Answer" : "Open")
        case .burns:
            let more = s.burn - 1
            return Line(name: more > 0 ? "\(names.session(top.n)) and \(more) more" : names.session(top.n), button: "Open")
        default:
            return calm(s, zone: zone)
        }
    }

    /// The lock screen's remaining lines name sessions that need the owner, or summarize
    /// the sessions' state when none need attention.
    public static func lockLines(_ s: IslandState, names: IslandNames, zone: TimeZone = .current) -> [Line] {
        let lines = Swift.max(0, 3 - lockAccountRows(s))
        guard lines > 0 else { return [] }
        if !s.needs.isEmpty {
            return s.needs.prefix(lines).map { Line(name: names.session($0.n), machine: names.machine($0.host), detail: ask($0.kind)) }
        }
        var line = next(s, names: names, zone: zone)
        line.button = nil
        if let top = s.top, state(top) == .burns {
            line.name = s.burn > 1 ? "\(names.session(top.n)) and \(s.burn - 1) more work" : "\(names.session(top.n)) works"
        }
        return [line]
    }

    /// The first session summary, including when the account grid fills the lock screen.
    public static func smallLine(_ s: IslandState, names: IslandNames, zone: TimeZone = .current) -> Line {
        lockLines(s, names: names, zone: zone).first ?? next(s, names: names, zone: zone)
    }

    private static func calm(_ s: IslandState, zone: TimeZone) -> Line {
        Line(name: stopped(s) ? back(s, zone: zone) : "All quiet")
    }

    // MARK: usage

    /// The bar of the console's dock: 8 cells, `▰` filled and `▱` empty.
    public static func cells(_ pct: Int) -> (filled: Int, empty: Int) {
        let n = min(8, max(0, Int((Double(pct) / 12.5).rounded())))
        return (n, 8 - n)
    }

    /// The right of the Usage compact island: `╿` while anything waits, and the tightest window.
    public static func usageCompact(_ s: IslandState) -> (waits: Bool, text: String, pct: Int)? {
        guard let w = tightest(s) else { return nil }
        return (s.wait > 0, "\(w.name) \(w.pct)%", w.pct)
    }

    /// The forecast of one account: `lasts the week` (muted), `resets Dec 17` for a month (muted)
    /// or `out Fri ~20:00` (warn).
    public static func forecast(_ a: AccountUse, now: Date, zone: TimeZone = .current) -> (text: String, out: Bool)? {
        if a.lasts, !a.windows.contains(where: { $0.name == "wk" }),
           let r = a.windows.compactMap(\.resets).max() {
            return ("resets \(day(r, zone: zone))", false)
        }
        if a.lasts { return ("lasts the week", false) }
        guard let at = a.runsOut else { return nil }
        return ("out \(when(at, now: now, zone: zone, approx: true))", true)
    }

    /// When a window resets: the time on the same day, else the weekday and the time.
    public static func resets(_ w: WindowUse, now: Date, zone: TimeZone = .current) -> String? {
        w.resets.map { when($0, now: now, zone: zone, approx: false) }
    }

    static func day(_ date: Date, zone: TimeZone) -> String {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.timeZone = zone
        f.dateFormat = "MMM d"
        return f.string(from: date)
    }

    static func when(_ date: Date, now: Date, zone: TimeZone, approx: Bool) -> String {
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = zone
        let t = (approx ? "~" : "") + clock(date, zone: zone)
        guard !cal.isDate(date, inSameDayAs: now) else { return t }
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.timeZone = zone
        f.dateFormat = "EEE"
        return "\(f.string(from: date)) \(t)"
    }

    static func clock(_ date: Date, zone: TimeZone) -> String {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.timeZone = zone
        f.dateFormat = "HH:mm"
        return f.string(from: date)
    }
}

/// Where the app keeps the island's setting and names for the widget, by name.
public enum IslandShelf {
    /// The App Group UserDefaults key of the encoded `IslandPrefs`.
    public static let prefsKey = "island-prefs"
    /// The App Group UserDefaults key of a host's short name, by its 8 characters.
    public static func labelKey(host: String) -> String { "island-label-\(host)" }

    /// The followed host's 8 characters, which a content state's `host` is compared with.
    public static func followed(_ prefs: IslandPrefs) -> String? { prefs.follow.map(host8) }
}

/// The notify key in the shared keychain group: the app makes it, the buzz extension opens with it.
public enum NotifyKeyItem {
    public static let service = "com.blox.matchblox.notify"
    public static let account = "notify-key"
}

/// A buzz as the Notification Service Extension gets it (internal/push/sender.go buzzBody):
/// `{"aps":{...,"mutable-content":1},"buzz":{"host":"f10f7812","n":3,"id":"<12 hex>","sealed":"<base64>"}}`.
public enum BuzzPayload {
    /// The category of an opened buzz. A locked phone that hides previews shows
    /// `hiddenBody` in place of the line.
    public static let category = "buzz"
    /// The category of a buzz that carries an answer: Approve and Decline (`BuzzAnswer.actions`).
    public static let answerCategory = "buzz-answer"
    public static let hiddenBody = "An agent needs you"

    public static func categoryIdentifier(_ answer: BuzzAnswer?) -> String {
        answer == nil ? category : answerCategory
    }

    /// The buzz event of a notification's userInfo, or nil if it is not one.
    public static func event(_ userInfo: [AnyHashable: Any]) -> BuzzEvent? {
        guard let b = userInfo["buzz"] as? [String: Any],
              let host = b["host"] as? String,
              let n = b["n"] as? Int,
              let s = b["sealed"] as? String, let sealed = Data(base64Encoded: s)
        else { return nil }
        return BuzzEvent(host: host, n: n, id: b["id"] as? String, sealed: sealed, via: b["via"] as? String)
    }

    /// The link a tap on the buzz opens, from its plain id: it needs no opened seal. A buzz
    /// with no phone id gives the host's link, which opens Needs you; so does a relayed buzz,
    /// whose machine only the seal names.
    public static func link(_ userInfo: [AnyHashable: Any]) -> URL? {
        event(userInfo).flatMap { OpenLink.pushed(host: $0.target, id: $0.relayed ? nil : $0.id) }?.url
    }

    /// The line to show, the link a tap opens and the answer, if the buzz carries one; nil when
    /// anything fails, and the placeholder alert goes as it came (never the ciphertext). A relayed
    /// buzz opens through its desk on the machine its seal names; one whose seal names none
    /// opens Needs you and carries no answer, which would go to the desk's own pane.
    public static func open(
        _ userInfo: [AnyHashable: Any],
        open: (Data) throws -> String
    ) -> (body: String, link: URL, answer: BuzzAnswer?)? {
        guard let e = event(userInfo), let text = try? open(e.sealed) else { return nil }
        let s = sealed(text)
        guard !s.line.isEmpty else { return nil }
        let lost = e.relayed && s.machine.isEmpty
        guard let link = OpenLink.pushed(host: e.target, id: lost ? nil : e.id, machine: e.relayed ? s.machine : "")
        else { return nil }
        return (s.line, link.url, lost ? nil : s.answer)
    }

    /// The machine an answer names to the desk: "" for the paired computer's own wait, the
    /// machine the opened seal named (kept in `userInfo["open"]`) for a relayed one, and nil
    /// when a relayed buzz names none: no answer goes then.
    public static func answerMachine(_ userInfo: [AnyHashable: Any]) -> String? {
        guard let e = event(userInfo) else { return nil }
        guard e.relayed else { return "" }
        let link = (userInfo["open"] as? String).flatMap(URL.init(string:)).flatMap(OpenLink.init(url:))
        guard let machine = link?.machine, !machine.isEmpty else { return nil }
        return machine
    }

    /// The opened text of a buzz (internal/push/seal.go sealedLine): the line alone, or
    /// `{"line":…,"machine":…,"answer":{…}}`. An answer that does not read leaves the line with
    /// no answer.
    static func sealed(_ text: String) -> (line: String, machine: String, answer: BuzzAnswer?) {
        guard text.hasPrefix("{"), let s = try? JSONDecoder().decode(SealedBuzz.self, from: Data(text.utf8))
        else { return (text, "", nil) }
        return (s.line, s.machine, s.answer)
    }

    private struct SealedBuzz: Decodable {
        let line: String
        let machine: String
        let answer: BuzzAnswer?

        enum CodingKeys: String, CodingKey { case line, machine, answer }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            line = try c.decode(String.self, forKey: .line)
            machine = (try? c.decodeIfPresent(String.self, forKey: .machine)) ?? ""
            answer = try? c.decodeIfPresent(BuzzAnswer.self, forKey: .answer)
        }
    }
}
