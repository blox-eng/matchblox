/// Each machine shows once on home. A machine comes on a link as the paired computer itself or as
/// a machine its desk lists; two sources are one machine only when their host keys meet, never
/// by name, since two machines can share a name.
///
/// A paired computer that lists no machine of its own is hidden when a live desk reaches it now
/// and vouches for the key the phone pinned at pairing: its rows come through that desk. Of two
/// desks that list one machine, the one that reaches it shows it; and a desk's listing of a
/// paired computer that shows by itself goes. The keys a desk named for a machine are kept while
/// it lists that machine, so its "not reachable" line never sits beside the same machine's live
/// rows; kept keys only ever hide an entry, never a paired computer.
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

    /// The sources whose rows and chips home leaves out.
    public private(set) var hidden: Set<Source> = []
    public private(set) var through: [Through] = []
    /// The keys each desk last vouched for, by the machine it lists.
    private var kept: [Source: Set<String>] = [:]

    public init() {}

    /// Whether a desk ever named the keys of the machine it lists as `source`, since it listed it.
    public func knowsKeys(of source: Source) -> Bool {
        !(kept[source] ?? []).isEmpty
    }

    public mutating func update(_ feeds: [Feed]) {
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
        // A paired computer that relays no machine of its own goes when a desk reaches it and
        // vouches for its key now; its rows come through the listing that shows the machine.
        for feed in feeds where !listsOthers.contains(feed.link) && !feed.fingerprint.isEmpty {
            let reached = machines.first { m in
                m.reachable && vouched.contains { m.listings.contains($0.source) && $0.keys.contains(feed.fingerprint) }
            }
            if let via = reached?.shows {
                hidden.insert(.own(feed.link))
                through.append(Through(link: feed.link, via: via.link, machine: via.host ?? ""))
            }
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
    }
}
