import Foundation

/// A session that needs the owner: it asks a question, shows an approval menu, or finished
/// a turn this phone has not seen.
public struct Card: Equatable, Sendable, Identifiable {
    public enum Kind: Equatable, Sendable {
        case asks
        case allow
        case done
    }

    public let session: PhoneSession
    public let kind: Kind
    /// When the session last changed: the newest card tops its pile.
    public let at: Date?

    public var id: String { session.host + " " + session.key }
}

/// A session that is not a card, with the word Other sessions shows for it.
public struct OtherLine: Equatable, Sendable, Identifiable {
    public let session: PhoneSession
    public let word: String

    public var id: String { session.host + " " + session.key }
}

/// What the owner did with one host's cards, kept on the phone per session (`PhoneSession.key`):
/// the host keeps no seen mark. Snoozing and clearing never reach the host.
public struct Marks: Codable, Equatable, Sendable {
    public struct Pane: Codable, Equatable, Sendable {
        /// The last finished turn the owner saw.
        public var seen: Date?
        public var snoozedUntil: Date?
        /// The question and the turn that were cleared: a new one is a card again.
        public var clearedAsk: String?
        public var clearedTurn: Date?

        public init() {}
    }

    public static let snooze: TimeInterval = 15 * 60

    public var panes: [String: Pane]

    public init(panes: [String: Pane] = [:]) {
        self.panes = panes
    }

    public mutating func snooze(_ s: PhoneSession, now: Date) {
        panes[s.key, default: Pane()].snoozedUntil = now.addingTimeInterval(Self.snooze)
    }

    public mutating func clear(_ s: PhoneSession) {
        var p = panes[s.key] ?? Pane()
        p.clearedAsk = s.ask?.id
        p.clearedTurn = s.turnEnd ?? s.statusAt
        p.snoozedUntil = nil
        panes[s.key] = p
    }

    /// The owner opened the session, or its sheet: its finished turn is seen.
    public mutating func open(_ s: PhoneSession) {
        guard let end = s.turnEnd else { return }
        panes[s.key, default: Pane()].seen = end
    }
}

/// Which sessions of the paired hosts are cards, how they group, and the rest. Every session
/// is either a card or a line of `other`.
public struct Cards: Equatable, Sendable {
    public enum Grouping: String, CaseIterable, Sendable {
        case chain = "Chain"
        case repo = "Repo"
        case computer = "Computer"
    }

    /// One group's cards, newest first: its pile.
    public struct Group: Equatable, Sendable, Identifiable {
        public let name: String
        public let cards: [Card]

        public var id: String { name }
    }

    public static let noChain = "No chain"
    public static let noRepo = "No repo"

    /// Newest first.
    public let cards: [Card]
    public let other: [OtherLine]

    private static let neverCards: Set<String> = ["busy", "held", "out", "failed", "retry"]

    /// `marks` are keyed by host.
    public init(states: [PhoneState], marks: [String: Marks] = [:], now: Date, timeZone: TimeZone = .current) {
        let clock = DateFormatter()
        clock.locale = Locale(identifier: "en_US_POSIX")
        clock.timeZone = timeZone
        clock.dateFormat = "H:mm"

        var found: [Card] = []
        var other: [OtherLine] = []
        for state in states {
            for s in state.sessions {
                let mark = marks[s.host]?.panes[s.key] ?? Marks.Pane()
                switch Self.place(s, mark: mark, now: now) {
                case .card(let kind):
                    found.append(Card(session: s, kind: kind, at: s.turnEnd ?? s.statusAt))
                case .snoozed(let until):
                    other.append(OtherLine(session: s, word: "Snoozed until " + clock.string(from: until)))
                case .cleared:
                    other.append(OtherLine(session: s, word: "Cleared"))
                case .other:
                    other.append(OtherLine(session: s, word: Self.word(s)))
                }
            }
        }
        cards = found.enumerated().sorted { a, b in
            let x = a.element.at ?? .distantPast
            let y = b.element.at ?? .distantPast
            return x != y ? x > y : a.offset < b.offset
        }.map { $0.element }
        self.other = other
    }

    public init(state: PhoneState, marks: Marks = Marks(), now: Date, timeZone: TimeZone = .current) {
        self.init(states: [state], marks: [state.host: marks], now: now, timeZone: timeZone)
    }

    /// The groups, the one with the newest card first.
    public func groups(by grouping: Grouping = .chain) -> [Group] {
        var names: [String] = []
        var piles: [String: [Card]] = [:]
        for card in cards {
            let name = Self.groupName(card.session, grouping)
            if piles[name] == nil { names.append(name) }
            piles[name, default: []].append(card)
        }
        return names.map { Group(name: $0, cards: piles[$0] ?? []) }
    }

    private static func groupName(_ s: PhoneSession, _ grouping: Grouping) -> String {
        switch grouping {
        case .chain: return s.chain ?? noChain
        case .repo: return s.repo.isEmpty ? noRepo : s.repo
        case .computer: return s.host
        }
    }

    private enum Place {
        case card(Card.Kind)
        case snoozed(until: Date)
        case cleared
        case other
    }

    private static func place(_ s: PhoneSession, mark: Marks.Pane, now: Date) -> Place {
        guard !s.busy, !neverCards.contains(s.word) else { return .other }
        let turn = s.turnEnd ?? s.statusAt
        let kind: Card.Kind
        if let ask = s.ask, !ask.questions.isEmpty {
            if mark.clearedAsk == ask.id { return .cleared }
            kind = .asks
        } else if s.permits {
            if let cleared = mark.clearedTurn, let turn, turn <= cleared { return .cleared }
            kind = .allow
        } else if s.word == "idle", let end = s.turnEnd {
            if let cleared = mark.clearedTurn, end <= cleared { return .cleared }
            if let seen = mark.seen, end <= seen { return .other }
            kind = .done
        } else {
            return .other
        }
        if let until = mark.snoozedUntil, now < until { return .snoozed(until: until) }
        return .card(kind)
    }

    private static func word(_ s: PhoneSession) -> String {
        if s.busy { return "Working" }
        switch s.word {
        case "busy": return "Working"
        case "idle": return "Idle"
        case "held": return "Held"
        case "out": return "Out of limit"
        case "failed": return "Failed"
        case "retry": return "Retry"
        case "": return "Idle"
        default: return s.word.prefix(1).uppercased() + s.word.dropFirst()
        }
    }
}
