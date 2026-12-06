/// Each session shows once on home, whichever paired computer lists it. Two computers that list
/// each other both list every session of both, under their own names for each other; the phone
/// id is the session's, whatever the name. Of the rows of one id, the one a live link brings
/// shows, then the one whose link runs the session (`own`), then the first paired link's. Two
/// links that each claim to run the session keep both rows: one computer cannot hide another's
/// own row. Rows with no phone id prove nothing and all show.
public enum OneRow {
    /// One link's rows, as home has them.
    public struct List: Equatable, Sendable {
        public let link: Int
        public let live: Bool
        public var sessions: [PhoneSession]

        public init(link: Int, live: Bool, sessions: [PhoneSession]) {
            self.link = link
            self.live = live
            self.sessions = sessions
        }
    }

    private struct Candidate {
        let link: Int
        let own: Bool
        let rank: (Int, Int, Int)
    }

    public static func once(_ lists: [List]) -> [List] {
        var best: [String: Candidate] = [:]
        var order = 0
        for list in lists {
            for session in list.sessions {
                defer { order += 1 }
                guard !session.id.isEmpty else { continue }
                let candidate = Candidate(link: list.link, own: session.own, rank: (list.live ? 0 : 1, session.own ? 0 : 1, order))
                if let kept = best[session.id], kept.rank <= candidate.rank { continue }
                best[session.id] = candidate
            }
        }
        order = 0
        var ownKept: Set<String> = []
        return lists.map { list in
            var out = list
            out.sessions = list.sessions.filter { session in
                defer { order += 1 }
                guard !session.id.isEmpty, let kept = best[session.id] else { return true }
                if kept.rank.2 == order { return true }
                guard session.own, kept.own, kept.link != list.link else { return false }
                return ownKept.insert("\(list.link) \(session.id)").inserted
            }
            return out
        }
    }
}
