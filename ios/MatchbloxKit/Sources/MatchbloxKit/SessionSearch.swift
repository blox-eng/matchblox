import Foundation

/// The list's search: a session matches when each word of the query is in its name, repo,
/// machine, agent or chain, or starts its pull request's number. A review matches by its name
/// or branch. Case and accents do not count.
public enum SessionSearch {
    public static func matches(_ s: PhoneSession, query: String) -> Bool {
        matches([s.name, s.repo, s.host, s.agent, s.chain ?? ""], number: s.ship?.number, query: query)
    }

    public static func matches(_ card: ReviewCard, query: String) -> Bool {
        matches([card.name, card.branch], number: nil, query: query)
    }

    private static func matches(_ fields: [String], number: Int?, query: String) -> Bool {
        query.split(whereSeparator: \.isWhitespace).allSatisfy { word in
            if let number, word != "#", "#\(number)".hasPrefix(word) || "\(number)".hasPrefix(word) { return true }
            return fields.contains { $0.range(of: word, options: [.caseInsensitive, .diacriticInsensitive]) != nil }
        }
    }
}
