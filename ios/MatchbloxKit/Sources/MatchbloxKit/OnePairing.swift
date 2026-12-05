import Foundation

/// Each machine shows once on home. A machine comes on a link as the paired computer itself or as
/// a machine its desk lists; two sources are one machine only when their host keys meet, never
/// by name, since two machines can share a name.
///
/// A paired computer that lists no machine of its own is hidden when a live desk reaches it now,
/// vouches for the key the phone pinned at pairing, and lists for it the very sessions (by phone
/// id) the computer's own live feed lists: its rows come through that desk. A desk taken over so
/// cannot hide a machine's real rows behind made-up ones. Once it gave way, the pairing stays
/// hidden through a difference shorter than `grace` (a session that just started or ended on one
/// side) and while its own feed is down; a pairing that shows gives way only on a match. Of two
/// desks that list one machine, the one that reaches it shows it; and a desk's listing of a
/// paired computer that shows by itself goes. The keys a desk named for a machine are kept while
/// it lists that machine, so its "not reachable" line never sits beside the same machine's live
/// rows; kept keys only ever hide an entry, never a paired computer.
///
/// Two paired computers that list each other both stay: each session shows once by its phone id
/// (`OneRow`), and a desk's listing that lists a session another paired computer runs is that
/// computer, whatever name the desk gives it, so it folds into that computer's chip. The match is
/// kept while the desk lists the machine, so its "not reachable" line never sits beside the
/// computer's own live rows.
public struct OnePairing: Equatable, Sendable {
    /// One paired computer's feed, as home has it.
    public struct Feed: Sendable {
        public let link: Int
        /// The host key the phone pinned at pairing.
        public let fingerprint: String
        /// Its last state, claimed (`PhoneLinks.claim`).
        public let state: PhoneState?
        /// The feed is live and its state is the desk's list.
        public let live: Bool

        public init(link: Int, fingerprint: String, state: PhoneState?, live: Bool) {
            self.link = link
            self.fingerprint = fingerprint
            self.state = state
            self.live = live
        }
    }

    /// A machine as one link brings it: the paired computer itself (`host` nil), or a machine its
    /// desk lists by that name.
    public struct Source: Hashable, Sendable {
        public let link: Int
        public let host: String?

        public init(link: Int, host: String?) {
            self.link = link
            self.host = host
        }

        public static func own(_ link: Int) -> Source { Source(link: link, host: nil) }

        public static func of(_ session: PhoneSession, link: Int) -> Source {
            session.own ? .own(link) : Source(link: link, host: session.host)
        }

        public static func of(_ host: PhoneHost, link: Int) -> Source {
            host.own ? .own(link) : Source(link: link, host: host.name)
        }
    }

    /// A paired computer a desk reaches: its rows come through `via`, where it is `machine`.
    public struct Through: Equatable, Sendable {
        public let link: Int
        public let via: Int
        public let machine: String

        public init(link: Int, via: Int, machine: String) {
            self.link = link
            self.via = via
            self.machine = machine
        }
    }

    /// How long a desk's rows may differ from a paired computer's own before its pairing shows.
    public static let grace: TimeInterval = 10

    /// The sources whose rows and chips home leaves out.
    public private(set) var hidden: Set<Source> = []
    public private(set) var through: [Through] = []
    /// When the earliest difference inside its grace runs out: `update` again then.
    public private(set) var settles: Date?
    /// The keys each desk last vouched for, by the machine it lists.
    private var kept: [Source: Set<String>] = [:]
    /// The paired computers that gave way on a match.
    private var gaveWay: Set<Int> = []
    /// Since when a paired computer that gave way lists other rows than its desk does.
    private var differs: [Int: Date] = [:]
    /// The listings that are a paired computer shown by itself, by a session both list: their
    /// chips go, and that computer's chip stands for them.
    public private(set) var folded: Set<Source> = []
    /// The paired computer each listing was last seen to be, by a session both list.
    private var sameAs: [Source: Int] = [:]

    public init() {}

    /// Whether a desk ever named the keys of the machine it lists as `source`, since it listed it.
    public func knowsKeys(of source: Source) -> Bool {
        !(kept[source] ?? []).isEmpty
    }

    public mutating func update(_ feeds: [Feed], now: Date = Date()) {
        // The keys a live desk vouches for now: only for a machine it reaches.
        var vouched: [(source: Source, keys: Set<String>, order: Int)] = []
        var listed: [(source: Source, reachable: Bool, order: Int)] = []
        var listsOthers: Set<Int> = []
        var order = 0
        for feed in feeds {
            for host in feed.state?.hosts ?? [] where !host.own {
                let source = Source.of(host, link: feed.link)
                listsOthers.insert(feed.link)
                let now = feed.live && host.reachable && !host.hostKeys.isEmpty
                if now {
                    vouched.append((source, Set(host.hostKeys), order))
                    kept[source] = Set(host.hostKeys)
                }
                listed.append((source, now, order))
                order += 1
            }
        }
        let names = Set(listed.map(\.source))
        kept = kept.filter { names.contains($0.key) }

        // Listings whose keys meet are one machine, whatever their names: the one that reaches
        // it now shows it, else the first; the machine's keys are all of its listings'.
        let ranked = listed.sorted { ($0.reachable ? 0 : 1, $0.order) < ($1.reachable ? 0 : 1, $1.order) }
        var machines: [(shows: Source, reachable: Bool, keys: Set<String>, listings: [Source])] = []
        for entry in ranked {
            let keys = kept[entry.source] ?? []
            if !keys.isEmpty, let i = machines.firstIndex(where: { !$0.keys.isDisjoint(with: keys) }) {
                machines[i].keys.formUnion(keys)
                machines[i].listings.append(entry.source)
            } else {
                machines.append((entry.source, entry.reachable, keys, [entry.source]))
            }
        }
        var hidden = Set(machines.flatMap { $0.listings.dropFirst() })
        var through: [Through] = []
        // A paired computer that relays no machine of its own goes when a desk reaches it, vouches
        // for its key now and lists its sessions; its rows come through the listing that shows
        // the machine.
        var gaveWay: Set<Int> = []
        var differs: [Int: Date] = [:]
        for feed in feeds where !listsOthers.contains(feed.link) && !feed.fingerprint.isEmpty {
            let reached = machines.first { m in
                m.reachable && vouched.contains { m.listings.contains($0.source) && $0.keys.contains(feed.fingerprint) }
            }
            guard let via = reached?.shows,
                  case .givesWay(let since) = way(of: feed, to: via, feeds: feeds, now: now) else { continue }
            gaveWay.insert(feed.link)
            differs[feed.link] = since
            hidden.insert(.own(feed.link))
            through.append(Through(link: feed.link, via: via.link, machine: via.host ?? ""))
        }
        // A paired computer that shows by itself: every desk's listing of that machine goes.
        func hideListings(of feed: Feed) {
            for m in machines where m.keys.contains(feed.fingerprint) {
                hidden.formUnion(m.listings.filter { $0.link != feed.link })
            }
        }
        for feed in feeds where feed.state != nil && !feed.fingerprint.isEmpty && !hidden.contains(.own(feed.link)) {
            hideListings(of: feed)
        }
        // A desk whose listing went cannot carry the computer: it shows by itself.
        for item in through where hidden.contains(Source(link: item.via, host: item.machine)) {
            hidden.remove(.own(item.link))
            if let feed = feeds.first(where: { $0.link == item.link && $0.state != nil }) {
                hideListings(of: feed)
            }
        }
        self.through = through.filter { !hidden.contains(Source(link: $0.via, host: $0.machine)) }
        self.hidden = hidden
        fold(feeds, listed: names)
        self.gaveWay = gaveWay.filter { hidden.contains(.own($0)) }
        self.differs = differs.filter { self.gaveWay.contains($0.key) }
        settles = self.differs.values.map { $0.addingTimeInterval(Self.grace) }.min()
    }

    /// A listing that lists a session a paired computer runs is that computer.
    private mutating func fold(_ feeds: [Feed], listed: Set<Source>) {
        var sameAs = self.sameAs.filter { listed.contains($0.key) }
        for feed in feeds {
            for session in feed.state?.sessions ?? [] where !session.own && !session.id.isEmpty {
                let runs = feeds.first { other in
                    other.link != feed.link && other.state?.sessions.contains { $0.own && $0.id == session.id } == true
                }
                if let runs { sameAs[Source(link: feed.link, host: session.host)] = runs.link }
            }
        }
        self.sameAs = sameAs.filter { listed.contains($0.key) }
        folded = Set(self.sameAs.filter { _, link in
            !hidden.contains(.own(link)) && feeds.contains { $0.link == link && $0.state != nil }
        }.keys)
    }

    private enum Way { case shows, givesWay(differsSince: Date?) }

    /// Whether `feed`'s pairing gives way to the listing `via`: only when the computer's own live
    /// feed lists the sessions `via` lists for it, by phone id. A pairing that gave way holds
    /// through a difference shorter than `grace`, and while its own feed is down.
    private func way(of feed: Feed, to via: Source, feeds: [Feed], now: Date) -> Way {
        let gave = gaveWay.contains(feed.link)
        guard feed.live, let own = feed.state else { return gave ? .givesWay(differsSince: nil) : .shows }
        let mine = own.sessions.filter(\.own)
        let desk = feeds.first { $0.link == via.link }?.state?.sessions.filter { Source.of($0, link: via.link) == via } ?? []
        if !(mine + desk).contains(where: \.id.isEmpty), Set(mine.map(\.id)) == Set(desk.map(\.id)) {
            return .givesWay(differsSince: nil)
        }
        guard gave else { return .shows }
        let since = differs[feed.link] ?? now
        return now.timeIntervalSince(since) < Self.grace ? .givesWay(differsSince: since) : .shows
    }
}
