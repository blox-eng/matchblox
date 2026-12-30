import Foundation

/// One turn of a chat: what the person or another agent sent, the work the agent did for it,
/// and its answer. The chat folds the work under one line.
public struct ChatTurn: Identifiable, Equatable, Sendable {
    /// The id of the turn's first entry.
    public let id: String
    /// What opened the turn: user, message and review entries. Empty when the window starts
    /// inside the turn, and for a divider.
    public let opener: [ChatEntry]
    /// What the work line folds: thinking, steps, their results, and what the agent said
    /// before a later step.
    public let work: [ChatEntry]
    /// Never folded: a plan, a question, an unknown row, a cut and a divider, each with its
    /// result.
    public let open: [ChatEntry]
    /// What the agent said after its last step.
    public let answer: [ChatEntry]
    /// `open` and `answer` in the order the agent wrote them.
    public let tail: [ChatEntry]
    /// The tool and diff entries of `work`.
    public let steps: Int
    /// The steps that failed.
    public let failed: Int
    /// The paths the turn's edits changed, each once, in order. A failed edit changed nothing.
    public let changed: [String]
    /// From the opener to the last entry. Nil with no opener, with no time, and under a second.
    public let seconds: Int?
    public let running: Bool
    /// When the turn opened; nil with no opener or no time.
    let began: Date?
    /// When its last entry was written.
    let ended: Date?
    /// Every entry of the turn, the ones with no row included.
    let ids: Set<String>

    /// A divider between two sessions of one pane: no turn of the agent's.
    public var isDivider: Bool {
        opener.isEmpty && work.isEmpty && answer.isEmpty && open.count == 1 && open[0].kind == "divider"
    }

    /// The turns of a window, oldest first. `working`: the agent works now, on the last turn.
    public static func turns(_ entries: [ChatEntry], working: Bool) -> [ChatTurn] {
        var groups: [Group] = []
        var group = Group()
        // A todo entry has no row, and neither has its result.
        let todoCalls = Set(entries.filter { $0.kind == "todo" }.compactMap { $0.extra["call"] })
        // The turn of each step that a later turn may still answer: a message sent while a
        // step runs comes before the step's result, and the result stays with its step.
        var owner: [String: Int] = [:]
        func close() {
            for call in group.body.compactMap({ $0.kind == "result" ? nil : $0.extra["call"] }) { owner[call] = groups.count }
            groups.append(group)
            group = Group()
        }
        for entry in entries {
            if entry.kind == "result", let call = entry.extra["call"] {
                if todoCalls.contains(call) {
                    group.unseen.append(entry.id)
                    continue
                }
                if let at = owner[call] {
                    groups[at].body.append(entry)
                    continue
                }
            }
            switch entry.kind {
            case "user", "message", "review":
                if !group.body.isEmpty { close() }
                group.opener.append(entry)
            case "divider":
                if !group.isEmpty { close() }
                groups.append(Group(body: [entry]))
            case "todo":
                group.unseen.append(entry.id)
            default:
                group.body.append(entry)
            }
        }
        if !group.isEmpty { groups.append(group) }
        let last = groups.lastIndex(where: { !$0.isDivider })
        return groups.enumerated().map { index, group in group.turn(running: working && index == last, last: index == last) }
    }

    /// The turn that holds the entry `id`: a row scrolls to its turn, since a fold may hide it.
    public static func turn(holding id: String, in turns: [ChatTurn]) -> ChatTurn? {
        turns.first { $0.ids.contains(id) }
    }

    /// `Worked 2m 14s · 9 steps · 1 failed`, or `Working 41s · 2 steps` while the turn runs. Nil
    /// when the turn folds nothing.
    public func line(now: Date) -> String? {
        guard !work.isEmpty else { return nil }
        var parts: [String] = []
        if running {
            let since = began.flatMap { ChatTurn.whole(now.timeIntervalSince($0)) } ?? 0
            parts.append(since >= 1 ? "Working " + ChatTurn.span(since) : "Working")
        } else if let seconds {
            parts.append("Worked " + ChatTurn.span(seconds))
        } else if steps == 0 {
            parts.append("Worked")
        }
        if steps > 0 { parts.append(steps == 1 ? "1 step" : "\(steps) steps") }
        if failed > 0 { parts.append("\(failed) failed") }
        return parts.joined(separator: " · ")
    }

    /// `Changed 3 files`; nil when the turn changed none.
    public var changedLine: String? {
        guard !changed.isEmpty else { return nil }
        return changed.count == 1 ? "Changed 1 file" : "Changed \(changed.count) files"
    }

    /// Whole seconds of an interval. Nil for one no `Int` holds: a host may send any number as
    /// a time, and `Int(_:)` traps on such a number.
    static func whole(_ interval: TimeInterval) -> Int? {
        Int(exactly: interval.rounded(.towardZero))
    }

    /// `41s`, `2m 14s`, `1h 03m`.
    static func span(_ seconds: Int) -> String {
        if seconds < 60 { return "\(seconds)s" }
        if seconds < 3600 { return "\(seconds / 60)m \(seconds % 60)s" }
        return "\(seconds / 3600)h " + String(format: "%02d", seconds % 3600 / 60) + "m"
    }

    /// The entries of one turn while the window is read.
    private struct Group {
        var opener: [ChatEntry] = []
        var body: [ChatEntry] = []
        /// The ids of entries with no row.
        var unseen: [String] = []

        var isEmpty: Bool { opener.isEmpty && body.isEmpty && unseen.isEmpty }
        var isDivider: Bool { opener.isEmpty && body.count == 1 && body[0].kind == "divider" }

        func turn(running: Bool, last: Bool) -> ChatTurn {
            let shown: Set<String> = ["plan", "question", "unknown", "cut", "divider"]
            let shownCalls = Set(body.filter { shown.contains($0.kind) }.compactMap { $0.extra["call"] })
            func isOpen(_ entry: ChatEntry) -> Bool {
                if shown.contains(entry.kind) { return true }
                return entry.kind == "result" && entry.extra["call"].map { shownCalls.contains($0) } == true
            }
            // The answer is what the agent said after its last step. A plan or a question after
            // it does not end the run: the words before a question are not folded.
            var from = body.count
            for (index, entry) in body.enumerated().reversed() {
                guard entry.kind == "assistant" || isOpen(entry) else { break }
                from = index
            }
            // The last turn stopped on a step with no result: the agent waits on the person
            // for it, or was cut. What it said before that step, and the step, stay in sight.
            if last, !running, from == body.count, let step = body.last, step.kind == "tool" || step.kind == "diff" {
                from = body.count - 1
                while from > 0, body[from - 1].kind == "assistant" { from -= 1 }
            }
            var work: [ChatEntry] = []
            var open: [ChatEntry] = []
            var answer: [ChatEntry] = []
            var tail: [ChatEntry] = []
            for (index, entry) in body.enumerated() {
                if isOpen(entry) {
                    open.append(entry)
                    tail.append(entry)
                } else if index >= from {
                    answer.append(entry)
                    tail.append(entry)
                } else {
                    work.append(entry)
                }
            }
            let failedCalls = Set(work.filter { $0.kind == "result" && $0.extra["error"] == "true" }.compactMap { $0.extra["call"] })
            var steps = 0
            var failed = 0
            var changed: [String] = []
            for entry in work where entry.kind == "tool" || entry.kind == "diff" {
                steps += 1
                let bad = entry.extra["error"] == "true" || entry.extra["call"].map { failedCalls.contains($0) } == true
                if bad {
                    failed += 1
                } else if entry.kind == "diff", let path = entry.extra["path"], !path.isEmpty, !changed.contains(path) {
                    changed.append(path)
                }
            }
            let all = opener + body
            let began = opener.first?.time
            let ended = all.last(where: { $0.time != nil })?.time
            var seconds: Int?
            if let began, let ended, let whole = ChatTurn.whole(ended.timeIntervalSince(began)), whole >= 1 {
                seconds = whole
            }
            return ChatTurn(
                id: all.first?.id ?? unseen.first ?? "", opener: opener, work: work, open: open, answer: answer, tail: tail,
                steps: steps, failed: failed, changed: changed, seconds: seconds, running: running,
                began: began, ended: ended, ids: Set(all.map(\.id) + unseen)
            )
        }
    }
}

/// The line that says what is new since the person last looked at a chat.
public struct ChatNewLine: Equatable, Sendable {
    /// The id of the last turn the person saw: the line is drawn after it.
    public let after: String
    /// `New since you looked · 2 turns · 41 min`.
    public let text: String

    /// `seen` is the id of the last entry the person saw. Nil when there is none, when it is
    /// not in the window (the line never counts every turn as new), and when nothing follows
    /// its turn.
    public init?(seen: String?, turns: [ChatTurn], now: Date) {
        guard let seen, let at = turns.firstIndex(where: { $0.ids.contains(seen) }) else { return nil }
        let new = turns[(at + 1)...].filter { !$0.isDivider }
        guard let first = new.first else { return nil }
        var parts = ["New since you looked", new.count == 1 ? "1 turn" : "\(new.count) turns"]
        let from = first.began ?? first.ended
        let to = new.last?.running == true ? now : new.last(where: { $0.ended != nil })?.ended
        if let from, let to, let whole = ChatTurn.whole(to.timeIntervalSince(from)) {
            let minutes = whole / 60
            if minutes >= 60 {
                parts.append(ChatTurn.span(minutes * 60))
            } else if minutes >= 1 {
                parts.append("\(minutes) min")
            }
        }
        after = turns[at].id
        text = parts.joined(separator: " · ")
    }
}

/// The last entry the person saw in each chat, by its id: the app stores no entry text. It
/// keeps the newest `limit` chats, so the store does not grow with every session that ends.
public struct ChatSeen {
    public static let limit = 200
    static let storeKey = "chat-seen"

    private let defaults: UserDefaults

    public init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
    }

    /// The chat of a session: its link, the machine the desk relays it to, and its id.
    public static func key(link: String, machine: String?, session: String) -> String {
        [link, machine ?? "", session].joined(separator: "|")
    }

    public func entry(for key: String) -> String? {
        pairs.last(where: { $0.first == key })?.last
    }

    public func set(_ entry: String, for key: String) {
        var next = pairs.filter { $0.first != key }
        next.append([key, entry])
        defaults.set(Array(next.suffix(ChatSeen.limit)), forKey: ChatSeen.storeKey)
    }

    /// `[key, entry id]`, oldest first.
    private var pairs: [[String]] {
        (defaults.array(forKey: ChatSeen.storeKey) as? [[String]] ?? []).filter { $0.count == 2 }
    }
}
