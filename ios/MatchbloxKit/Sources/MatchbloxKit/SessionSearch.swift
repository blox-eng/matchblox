import Foundation

/// The list's search: a session matches when each word of the query is in its name, repo,
/// machine or agent. Case and accents do not count.
public enum SessionSearch {
    public static func matches(_ s: PhoneSession, query: String) -> Bool {
        let words = query.split(whereSeparator: \.isWhitespace)
        guard !words.isEmpty else { return true }
        let fields = [s.name, s.repo, s.host, s.agent]
        return words.allSatisfy { word in
            fields.contains { $0.range(of: word, options: [.caseInsensitive, .diacriticInsensitive]) != nil }
        }
    }
}
