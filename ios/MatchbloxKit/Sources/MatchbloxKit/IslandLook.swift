import Foundation

/// The state of the top session as the island draws it (design 0006 §6.6).
public enum TopState: String, Equatable, Sendable {
    case burns, waits, done, out, quiet
    /// A session that neither works nor waits: alive, so the match stays lit.
    case idle
}

/// The words and numbers the two faces show, as plain values; the widget only draws them.
public enum IslandLook {
    /// What the match draws: its state and where the front of the burn sits (0...1).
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

    /// The match of the top session. Done is burnt to the end; a session with no progress
    /// keeps the flame near the head and the wood whole.
    public static func match(_ top: IslandState.Top?) -> Match {
        let s = state(top)
        let pct = Double(min(max(top?.pct ?? 0, 0), 100)) / 100
        return Match(state: s, front: s == .done ? 1 : max(0.03, pct))
    }

    /// Whether the match burns: while any session lives (owner, 2026-11-27). A limit that
    /// stops the top session, or no session at all, puts it out.
    public static func lit(_ s: TopState) -> Bool { s != .out && s != .quiet }

    /// Whether anything is on: a top session that is not quiet. Nothing on, the Usage
    /// compact shows the host mark `▰` where the match would be.
    public static func anythingOn(_ s: IslandState) -> Bool { state(s.top) != .quiet }

    /// The word at the right of the lock screen's last line.
    public static func word(_ top: IslandState.Top?, zone: TimeZone = .current) -> String {
        switch state(top) {
        case .burns: "✦ burns"
        case .idle: ""
        case .waits: "╿ waits"
        case .done: "╿ done"
        case .out: top?.out.map { "out until \(clock($0, zone: zone))" } ?? "out"
        case .quiet: ""
        }
    }

    /// The right of the Sessions compact island.
    public static func compact(_ top: IslandState.Top?, names: IslandNames, zone: TimeZone = .current) -> String {
        switch state(top) {
        case .burns: names.session(top!.n)
        case .idle: "" // a name here is the sign of one need
        case .waits: "╿ waits"
        case .done: "╿ done"
        case .out: top?.out.map { "out \(clock($0, zone: zone))" } ?? "out"
        case .quiet: "quiet"
        }
    }

    /// The name and what it does, for the lock screen. No percent on the lock screen: the match is the number.
    public static func who(_ top: IslandState.Top?, names: IslandNames) -> (name: String, detail: String?) {
        switch state(top) {
        case .burns: (names.session(top!.n), nil)
        case .idle: (names.session(top!.n), "idle")
        case .waits: (names.session(top!.n), "waits for you")
        case .done: (names.session(top!.n), "finished its turn")
        case .out: (names.session(top!.n), "the limit stopped it")
        case .quiet: ("All quiet", nil)
        }
    }

    /// The same for the expanded island, which shows the percent of a burning session.
    public static func expandedWho(_ top: IslandState.Top?, names: IslandNames) -> (name: String, detail: String?) {
        if state(top) == .burns, let top { return (names.session(top.n), "\(top.pct)%") }
        return who(top, names: names)
    }

    /// `Answer` for a session that waits, `Open` for the rest.
    public static func button(_ top: IslandState.Top?) -> String { state(top) == .waits ? "Answer" : "Open" }

    /// When a content state goes stale: the end of a wait's break-through, while it is
    /// still ahead. The system draws the activity again then, and the Usage face comes back.
    public static func staleDate(_ s: IslandState, now: Date) -> Date? {
        guard let end = breakThroughEnds(s), end > now else { return nil }
        return end
    }

    /// Where a tap and the button go: the top session by its id, on the machine the desk lists it
    /// on, to its answer sheet when it asks; else (idle, quiet or no id) the host, which opens
    /// Needs you.
    public static func link(_ s: IslandState) -> URL? {
        guard let top = s.top, state(top) != .idle else { return OpenLink.pushed(host: s.host, id: nil)?.url }
        return OpenLink.pushed(host: s.host, id: top.id, machine: top.host, ask: top.asks)?.url
    }

    /// The link of one render: none for a face that shows nothing, so a tap there opens nothing.
    public static func link(_ s: IslandState, face: Face) -> URL? {
        face == .nothing ? nil : link(s)
    }

    // MARK: what needs you

    /// What a session that needs the person wants, for the lock screen.
    public static func ask(_ kind: String) -> String {
        switch kind {
        case "command": "asks to run a command"
        case "question": "asks you a question"
        default: "finished its turn"
        }
    }

    /// The right of the compact island while something needs the person: the name of the
    /// one, `╿ N` for more; nil when nothing does.
    public static func attention(_ s: IslandState, names: IslandNames) -> String? {
        switch s.need {
        case 0: nil
        case 1: s.needs.first.map { names.session($0.n) } ?? "╿ 1"
        default: "╿ \(s.need)"
        }
    }

    /// The lock screen's rows: each session that needs the person and what it wants, then
    /// `+ N more` past the rows the state carries.
    public static func rows(_ s: IslandState, names: IslandNames) -> (rows: [(name: String, ask: String)], more: String?) {
        let rows = s.needs.map { (name: names.session($0.n), ask: ask($0.kind)) }
        let rest = s.need - rows.count
        return (rows, rest > 0 ? "+ \(rest) more" : nil)
    }

    /// One line of limits: the fullest unspent window of each working account.
    public static func limitsLine(_ s: IslandState) -> String? {
        let parts = s.accounts.filter { !$0.idle }.compactMap { a in
            a.windows.filter { !$0.spent }.max { $0.pct < $1.pct }.map { "\($0.name) \($0.pct)%" }
        }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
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

    /// The accounts a face shows: up to 4 on the lock screen, 2 on the expanded island.
    public static func shown(_ s: IslandState, expanded: Bool) -> [AccountUse] {
        Array(s.accounts.prefix(expanded ? 2 : 4))
    }

    /// Whether the lock screen draws each account on one line: from 3 accounts on, as
    /// full blocks would not fit its height.
    public static func oneLine(_ s: IslandState) -> Bool { s.accounts.count > 2 }

    /// The fullest window of one account, which its one line shows.
    public static func fullest(_ a: AccountUse) -> WindowUse? { a.windows.max { $0.pct < $1.pct } }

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
        return BuzzEvent(host: host, n: n, id: b["id"] as? String, sealed: sealed, name: b["name"] as? String, via: b["via"] as? String)
    }

    /// The link a tap on the buzz opens, from its plain id: it needs no opened seal. A buzz
    /// with no phone id gives the host's link, which opens Needs you. A relayed buzz opens
    /// through its desk, on the machine it names.
    public static func link(_ userInfo: [AnyHashable: Any]) -> URL? {
        event(userInfo).flatMap { OpenLink.pushed(host: $0.target, id: $0.id, machine: $0.machine) }?.url
    }

    /// The line to show, the link a tap opens and the answer, if the buzz carries one; nil when
    /// anything fails, and the placeholder alert goes as it came (never the ciphertext).
    public static func open(
        _ userInfo: [AnyHashable: Any],
        open: (Data) throws -> String
    ) -> (body: String, link: URL, answer: BuzzAnswer?)? {
        guard let e = event(userInfo), let link = OpenLink.pushed(host: e.target, id: e.id, machine: e.machine),
              let text = try? open(e.sealed)
        else { return nil }
        let (line, answer) = sealed(text)
        guard !line.isEmpty else { return nil }
        return (line, link.url, answer)
    }

    /// The opened text of a buzz (internal/push/seal.go sealedLine): the line alone, or
    /// `{"line":…,"answer":{…}}`. An answer that does not read leaves the line with no answer.
    static func sealed(_ text: String) -> (line: String, answer: BuzzAnswer?) {
        guard text.hasPrefix("{"), let s = try? JSONDecoder().decode(SealedBuzz.self, from: Data(text.utf8))
        else { return (text, nil) }
        return (s.line, s.answer)
    }

    private struct SealedBuzz: Decodable {
        let line: String
        let answer: BuzzAnswer?

        enum CodingKeys: String, CodingKey { case line, answer }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            line = try c.decode(String.self, forKey: .line)
            answer = try? c.decodeIfPresent(BuzzAnswer.self, forKey: .answer)
        }
    }
}
