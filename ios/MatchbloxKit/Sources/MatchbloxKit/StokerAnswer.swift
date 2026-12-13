import Foundation

/// What the stoker says back from the match on Needs you. It answers from the live state the phone
/// already streams, and never says a number it does not have (design/0022).
public enum StokerAnswer {
    static let fallback = "I can tell you who waits, your limits and your sessions. Orders come next."
    static let unreachable = "I can't reach your machines right now."

    private enum Intent { case waits, limits, sessions }

    public static func answer(to question: String, states: [PhoneState], now: Date, locale: Locale, timeZone: TimeZone) -> String {
        guard !states.isEmpty else { return unreachable }
        switch intent(of: question) {
        case .waits?: return waits(sessions(in: states))
        case .limits?: return limits(states, locale: locale, timeZone: timeZone)
        case .sessions?: return count(sessions(in: states))
        case nil: return fallback
        }
    }

    private static func intent(of question: String) -> Intent? {
        let words = Set(question.lowercased().split { !$0.isLetter && $0 != "'" }.map(String.init))
        func has(_ keys: [String]) -> Bool { keys.contains { key in words.contains { $0.hasPrefix(key) } } }
        if has(["wait", "need", "anyone", "anybody", "who"]) { return .waits }
        if has(["limit", "usage", "left", "window", "quota"]) { return .limits }
        if has(["session", "night", "status", "doing", "going", "how"]) { return .sessions }
        return nil
    }

    /// A session waits for the owner now: the head shows `A session needs you`.
    public static func someoneWaits(in states: [PhoneState]) -> Bool {
        sessions(in: states).contains(where: waitsForYou)
    }

    /// Every session once, though two links may both list a machine's sessions.
    private static func sessions(in states: [PhoneState]) -> [PhoneSession] {
        var seen = Set<String>()
        return states.flatMap(\.sessions).filter { seen.insert($0.host + " " + $0.key).inserted }
    }

    /// The desk's own grouping decides; an older desk sends no group, so an open ask counts.
    private static func waitsForYou(_ session: PhoneSession) -> Bool {
        session.group.isEmpty ? session.asks || session.ask != nil : session.group == DeskList.needsYou
    }

    private static func waits(_ sessions: [PhoneSession]) -> String {
        let names = sessions.filter(waitsForYou).map { spoken($0.name) }
        switch names.count {
        case 0: return "Nobody waits for you."
        case 1: return "One session waits for you: \(names[0])."
        default:
            let head = names.prefix(3)
            let list = names.count > 3
                ? head.joined(separator: ", ") + " and \(names.count - 3) more"
                : head.dropLast().joined(separator: ", ") + " and " + head.last!
            return "\(number(names.count)) sessions wait for you: \(list)."
        }
    }

    private static func limits(_ states: [PhoneState], locale: Locale, timeZone: TimeZone) -> String {
        let meters = states.flatMap { $0.meters + $0.hosts.flatMap(\.meters) }
        guard let top = meters.max(by: { $0.percent < $1.percent }) else {
            return "Your machines report no limits right now."
        }
        let window = switch top.window {
        case "5h": "5-hour"
        case "wk": "weekly"
        default: top.window
        }
        let line = "Your busiest window is the \(window) one at \(Int(top.percent.rounded())) %."
        guard let resets = top.resets else { return line }
        let clock = DateFormatter()
        clock.locale = locale
        clock.timeZone = timeZone
        clock.dateStyle = .none
        clock.timeStyle = .short
        return line + " It resets at \(clock.string(from: resets))."
    }

    private static func count(_ sessions: [PhoneSession]) -> String {
        let machines = Set(sessions.map(\.host)).count
        let waiting = sessions.filter(waitsForYou).count
        let working = sessions.filter { !waitsForYou($0) && $0.busy }.count
        let resting = sessions.count - waiting - working
        let total = sessions.count == 1 ? "1 session" : "\(sessions.count) sessions"
        let on = machines == 1 ? "1 machine" : "\(machines) machines"
        let work = working == 1 ? "1 works" : "\(working) work"
        return "\(total) on \(on). \(work), \(waiting) wait for you, \(resting) rest."
    }

    private static func number(_ n: Int) -> String {
        let words = ["Zero", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine", "Ten"]
        return n < words.count ? words[n] : String(n)
    }

    /// A session name as the voice reads it: no control characters, one space between words,
    /// at most 40 characters.
    static func spoken(_ name: String) -> String {
        let flat = String(String.UnicodeScalarView(name.unicodeScalars.compactMap { scalar in
            if CharacterSet.whitespacesAndNewlines.contains(scalar) { return " " }
            return CharacterSet.controlCharacters.contains(scalar) ? nil : scalar
        }))
        let clean = flat.split(separator: " ").joined(separator: " ")
        return clean.count > 40 ? String(clean.prefix(40)) + "…" : clean
    }
}
