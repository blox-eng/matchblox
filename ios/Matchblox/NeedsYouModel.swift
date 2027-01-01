import Foundation
import MatchbloxKit
import Observation

/// Where a computer's phone state comes from: the service stream over SSH, or the demo's
/// bundled state.
protocol PhoneFeed: Sendable {
    func events() -> AsyncStream<PhoneStream.Event>
    func send(_ act: PhoneAct, id: String) async -> Bool
}

extension PhoneStream: PhoneFeed {}

/// Home's one list: the desk's own list of every machine it reaches, as the desk sent it. Each
/// paired computer has its own feed; the phone keeps no marks and sorts nothing.
@MainActor
@Observable
final class NeedsYouModel {
    enum Phase: Equatable {
        case connecting
        case live
        /// The stream dropped, last seen at `since`, and the feed tries again. `says`: past
        /// `QuietRetry.window`, so the screen says it; before it the screen stays quiet.
        case reaching(since: Date, says: Bool)
        case outdated(PhoneStream.Outdated)
    }

    /// Home's loading dots (`LoadingDots`): unlit until the first list, then the rows' dots for a
    /// moment, then the list. A feed that stops ends them at once: its line says why.
    enum Loading: Equatable {
        case waiting
        case arrived([IslandLook.Dot])
        case done
    }

    private(set) var loading = Loading.waiting

    /// One computer: the paired host that opens its sessions, and what its feed said last.
    struct Link: Identifiable {
        let id: Int
        let host: Host
        let feed: any PhoneFeed
        /// The computer's name, from its pairing: never what its stream says it is.
        let label: String
        /// The host key the phone pinned at pairing, which a desk's list must name to stand in
        /// for this computer.
        let fingerprint: String
        var phase: Phase = .connecting
        var state: PhoneState?
        /// The hello said `list`: the state is the desk's own list of every machine.
        var list = true
        /// Why the feed stopped and does not come back by itself.
        var problem: String?
        /// The review cards of its last snapshot.
        var reviews = ReviewSnapshot()
    }

    /// One row of home, on the link it came on: answers and opens go back on that link.
    struct Row: Identifiable, Equatable {
        let link: Int
        let session: PhoneSession

        var id: String { "\(link) \(session.linkKey)" }
    }

    /// A row of home: a session, a review that waits for the owner, which sits in NEEDS YOU, or
    /// a branch ready for review, quiet, under its session in any group.
    enum Item: Identifiable, Equatable {
        case session(Row)
        case review(Review)
        case ready(Review)

        var id: String {
            switch self {
            case .session(let row): row.id
            case .review(let review): "review " + review.id
            case .ready(let review): "ready " + review.id
            }
        }
    }

    /// One drawn line of a section: a line of a link's rows (`ListLine`), or a review.
    enum Shown: Identifiable, Equatable {
        case line(link: Int, ListLine)
        case review(Review)
        case ready(Review)

        var id: String {
            switch self {
            case .review(let review): return "review " + review.id
            case .ready(let review): return "ready " + review.id
            case .line(let link, let line):
                switch line {
                case .row(let s), .member(let s, _): return "\(link) \(s.linkKey)"
                case .chainHead(let c, _): return "\(link) chain-\(c.host)-\(c.id)"
                case .heldLine(let s, _): return "\(link) held \(s.linkKey)"
                case .fold(let kind, _): return "\(link) fold-\(kind.rawValue)"
                }
            }
        }
    }

    /// A group of the desk's list, with its rows in the desk's order.
    struct Section: Identifiable, Equatable {
        /// The name, made unique when the desk names a group twice.
        let id: String
        let name: String
        var items: [Item]

        /// Its sessions, without the reviews.
        var rows: [Row] {
            items.compactMap { item -> Row? in
                if case .session(let row) = item { return row }
                return nil
            }
        }

        /// What the header counts: each session once, so a review right after its session's row
        /// adds nothing, as the island counts a session that waits for its review once. A branch
        /// ready for review never counts.
        var count: Int {
            let sessions = self.rows
            return items.filter {
                if case .ready = $0 { return false }
                guard case .review(let review) = $0 else { return true }
                return !sessions.contains { $0.link == review.link && $0.session.own && $0.session.id == review.card.id }
            }.count
        }
    }

    typealias Machine = MachineChip

    /// What home shows: every machine, or one.
    enum Pick: Hashable {
        case all
        case machine(OnePairing.Source)
    }

    /// A computer paired directly that a desk now reaches: its rows come through `via`.
    struct Direct: Identifiable, Equatable {
        let link: Int
        let host: Host
        let name: String
        let via: String

        var id: Int { link }
    }

    /// A review card, on the link it came on: one that waits, or a branch ready for review.
    struct Review: Identifiable, Equatable {
        let link: Int
        let card: ReviewCard

        var id: String { "\(link) \(card.id) \(card.branch)" }
    }

    private(set) var links: [Link] = []
    /// The machine home shows, or every machine.
    var chip: Pick = .all
    /// Which link shows each machine, so each shows once.
    private(set) var pairing = OnePairing()
    private(set) var now = Date()
    /// The row whose sheet is up.
    var sheet: Row?
    /// The session to open once the sheet is gone: a push under a sheet still on screen leaves
    /// the session screen blank.
    var opening: SessionTarget?
    /// A row that came to ask while the screen is open, for 1.5 s.
    private(set) var banner: Row?
    /// Counts the answers that went, for a firm tick each.
    private(set) var sends = 0
    /// Counts the row acts that went (a hold, a snooze, Undo, a kill), for a light tick each.
    private(set) var rowActs = 0

    /// What came of an answer.
    enum SendOutcome: Equatable {
        case sent
        /// The question the sheet showed is gone: nothing was typed.
        case gone
        /// Nothing was typed; the words say why.
        case refused(String)
    }

    /// Each link's own sessions are claimed under its paired name.
    @ObservationIgnored private var names = PhoneLinks()
    /// One link per paired computer, which the sessions it opens share.
    @ObservationIgnored private let hostLinks = Links()
    @ObservationIgnored private var tasks: [Int: Task<Void, Never>] = [:]
    @ObservationIgnored private var settle: Task<Void, Never>?
    @ObservationIgnored private var reviewTasks: [Int: Task<Void, Never>] = [:]
    @ObservationIgnored private var nextID = 0
    @ObservationIgnored private var clock: Task<Void, Never>?
    @ObservationIgnored private var bannerTask: Task<Void, Never>?
    /// The asks this screen has shown, so a new one drops in as a banner.
    @ObservationIgnored private var shown: Set<String> = []
    /// The links whose first state came: their asks are not new.
    @ObservationIgnored private var seeded: Set<Int> = []
    /// The acts that wait for their result, by act id, with their link's id and what they are
    /// (`answer`, `hold`, …) for the words of a refusal.
    @ObservationIgnored private var pending: [String: (link: Int, what: String, done: CheckedContinuation<SendOutcome, Never>)] = [:]

    /// What home's rows are worked out from: they change only when one of these does.
    private struct HomeInputs: Equatable {
        struct Feed: Equatable {
            let id: Int
            let state: PhoneState?
            let live: Bool
            let list: Bool
            let reviews: ReviewSnapshot
        }

        let chip: Pick
        let hidden: Set<OnePairing.Source>
        let feeds: [Feed]
    }

    /// Home's rows, worked out once for each change of their inputs: the list, the banner and an
    /// island's link all read them, and a frame that changes nothing must not build them again.
    @ObservationIgnored private var home: (inputs: HomeInputs, lists: [(link: Link, list: DeskList)], sections: [Section])?

    private func worked() -> (lists: [(link: Link, list: DeskList)], sections: [Section]) {
        let inputs = HomeInputs(
            chip: chip, hidden: pairing.hidden,
            feeds: links.map { HomeInputs.Feed(id: $0.id, state: $0.state, live: $0.phase == .live, list: $0.list, reviews: $0.reviews) }
        )
        if let home, home.inputs == inputs { return (home.lists, home.sections) }
        let lists = buildLists(for: chip)
        let sections = buildSections(lists)
        home = (inputs, lists, sections)
        return (lists, sections)
    }

    /// Each link's rows for the chip, as its desk ordered them, without the machines another
    /// link shows, and each session once (`OneRow`).
    private var lists: [(link: Link, list: DeskList)] { worked().lists }

    /// Only the links the chip shows take part: another link's copy of a session must not
    /// win the row and leave the picked machine's chip without it.
    private func buildLists(for pick: Pick) -> [(link: Link, list: DeskList)] {
        let once = OneRow.once(links.filter { deskChip(on: $0, for: pick) != nil }.compactMap { link in
            link.state.map { state in
                OneRow.List(link: link.id, live: link.phase == .live,
                            sessions: state.sessions.filter { !pairing.hidden.contains(OnePairing.Source.of($0, link: link.id)) })
            }
        })
        return links.compactMap { link in
            guard var shown = link.state, let chip = deskChip(on: link, for: pick) else { return nil }
            shown.sessions = once.first { $0.link == link.id }?.sessions ?? []
            return (link: link, list: DeskList(state: shown, chip: chip, list: link.list))
        }
    }

    /// The pick as `link`'s desk names it; nil when the pick is a machine of another link.
    private func deskChip(on link: Link, for pick: Pick) -> DeskList.Chip? {
        switch pick {
        case .all: return .all
        case .machine(let source) where source.link == link.id: return source.host.map(DeskList.Chip.machine) ?? .own
        case .machine: return nil
        }
    }

    private func covered(_ link: Link) -> Bool {
        pairing.hidden.contains(.own(link.id))
    }

    /// The desk's groups, in its order. A second paired computer adds its rows to the group of
    /// the same name, after the first's. The reviews that wait are rows of NEEDS YOU, in the
    /// desk's order (`DeskList.needsYou`); NEEDS YOU is always first. While the person touches
    /// the list (`pointer(over:)`, or `touched()` for a selection), each group keeps the order they see (`ListHold`).
    var sections: [Section] {
        _ = holdReleases
        let fresh = worked().sections
        let order = fresh.map { ListHold.Group(name: $0.id, ids: $0.items.map(\.id)) }
        guard holdClock.holds(at: .now), !drawn.isEmpty else {
            drawn = order
            return fresh
        }
        let held = ListHold.order(shown: drawn, fresh: order)
        drawn = held
        return zip(fresh, held).map { section, group in
            let byID = Dictionary(section.items.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
            var out = section
            out.items = group.ids.compactMap { byID[$0] }
            return out
        }
    }

    /// The folds of QUIET the person opened, by link; closed at start.
    var openFolds: [Int: Set<Fold>] = [:]

    func isOpen(_ fold: Fold, link: Int) -> Bool { openFolds[link, default: []].contains(fold) }

    func toggle(_ fold: Fold, link: Int) {
        if isOpen(fold, link: link) { openFolds[link, default: []].remove(fold) } else { openFolds[link, default: []].insert(fold) }
    }

    /// A section's lines: each link's run of rows laid out with its desk's chains and HELD rows
    /// (`ListLines`), and the reviews where they sit.
    func shown(_ section: Section) -> [Shown] {
        var out: [Shown] = []
        var run: [PhoneSession] = []
        var runLink = -1
        var turns = DeskList.Turns()
        func flush() {
            guard !run.isEmpty else { return }
            let chains = links.first { $0.id == runLink }?.state?.chains ?? []
            let held = lists.first { $0.link.id == runLink }?.list.groups.first { $0.name == "HELD" }?.rows ?? []
            out += ListLines.lines(group: section.name, rows: run, chains: chains, held: held, open: openFolds[runLink] ?? [])
                .map { Shown.line(link: runLink, $0) }
            run = []
        }
        for item in section.items {
            switch item {
            case .session(let row):
                if row.link != runLink {
                    flush()
                    runLink = row.link
                }
                run.append(turns.next(row.session, link: row.link))
            case .review(let review):
                flush()
                out.append(.review(review))
            case .ready(let review):
                flush()
                out.append(.ready(review))
            }
        }
        flush()
        return out
    }

    /// The section's rows the search finds, each on its own: no blocks and no folds, so a row in
    /// a closed fold is found too. A SHIP row keeps the number it has in the whole list.
    func found(_ section: Section, query: String) -> [Shown] {
        var turns = DeskList.Turns()
        return section.items.compactMap { item in
            switch item {
            case .session(let row):
                let session = turns.next(row.session, link: row.link)
                return SessionSearch.matches(session, query: query) ? .line(link: row.link, .row(session)) : nil
            case .review(let review):
                return SessionSearch.matches(review.card, query: query) ? .review(review) : nil
            case .ready(let review):
                return SessionSearch.matches(review.card, query: query) ? .ready(review) : nil
            }
        }
    }

    /// Whether a drawn line can be dragged: a session on its own, or a chain's head, which
    /// carries its block.
    static func movable(_ shown: Shown) -> Bool {
        switch shown {
        case .line(_, .row), .line(_, .chainHead): true
        default: false
        }
    }

    /// The person dropped the line at `from` at `to` (offsets into `shown(section)`, as `onMove`
    /// gives them). Each unit of the section's link (a row, or a chain block) keeps a place; the
    /// drop sets as few as it can (`Places.moves`), each through its session's desk. A block's
    /// place is set on every member. Says why, when a desk refused.
    func move(_ section: Section, from: IndexSet, to: Int) async -> String? {
        let lines = shown(section)
        guard let start = from.first, from.count == 1, Self.movable(lines[start]),
              case .line(let link, _) = lines[start] else { return nil }
        // The units of this link, each with its first line's offset and its sessions.
        var units: [(at: Int, sessions: [PhoneSession])] = []
        for (i, line) in lines.enumerated() {
            guard case .line(let l, let kind) = line, l == link else { continue }
            switch kind {
            case .row(let s): units.append((i, [s]))
            case .chainHead: units.append((i, []))
            case .member(let s, _): if !units.isEmpty { units[units.count - 1].sessions.append(s) }
            default: break
            }
        }
        guard let u = units.firstIndex(where: { $0.at == start }) else { return nil }
        let dest = units.filter { $0.at < to }.count
        // In SHIP a drag orders the merges, and no other group.
        let ships = section.name == DeskList.ship
        let places = units.map { $0.sessions.map { ships ? $0.ship?.place ?? 0 : $0.place }.max() ?? 0 }
        for (index, place) in Places.moves(places, from: u, to: dest) {
            for s in units[index].sessions {
                let outcome = await send(ships ? .queuePlace(s, at: place) : .place(s, at: place), for: Row(link: link, session: s), what: "move")
                switch outcome {
                case .sent: continue
                case .gone: return "That session ended"
                case .refused(let why): return why
                }
            }
        }
        return nil
    }

    /// The Mac overview includes every paired machine even while the list shows just one.
    var allSessionRows: [Row] {
        let groups = chip == .all ? sections : buildSections(buildLists(for: .all))
        return groups.flatMap(\.rows)
    }

    func statusHost(for row: Row?) -> PhoneHost? {
        if let row, let active = link(row.link), active.phase == .live, let state = active.state {
            return state.hosts.first { $0.name == (row.session.own ? state.host : row.session.host) }
        }
        if case .machine(let source) = chip, let active = link(source.link), active.phase == .live,
           let state = active.state {
            return state.hosts.first { $0.name == (source.host ?? state.host) }
        }
        return links.lazy.filter { $0.phase == .live }
            .compactMap { $0.state?.hosts.first }.first
    }

    /// The order the list last showed, by group.
    @ObservationIgnored private var drawn: [ListHold.Group<String>] = []
    @ObservationIgnored private var holdClock = ListHold.Clock()
    @ObservationIgnored private var holdEnd: Task<Void, Never>?
    /// Counts the ends of a hold: a change draws the desk's order, and the views animate it.
    private(set) var holdReleases = 0

    /// The person touches the list, or the pointer is over it: no row moves for use until
    /// `ListHold.rest` after the last touch.
    func touched() {
        holdClock.touched(at: .now)
        releaseLater()
    }

    /// The pointer comes over the list, or leaves it: a resting pointer holds the rows.
    func pointer(over: Bool) {
        holdClock.pointer(over: over, at: .now)
        if over {
            holdEnd?.cancel()
        } else {
            releaseLater()
        }
    }

    private func releaseLater() {
        holdEnd?.cancel()
        holdEnd = Task { [weak self] in
            try? await Task.sleep(for: .seconds(ListHold.rest))
            guard let self, !Task.isCancelled else { return }
            self.holdReleases += 1
        }
    }

    private func buildSections(_ lists: [(link: Link, list: DeskList)]) -> [Section] {
        var out: [Section] = []
        var left = reviews
        for (n, shown) in lists.enumerated() {
            let link = shown.link.id
            var groups = shown.list.groups.map { (name: $0.name, rows: $0.rows) }
            let mine = left.filter { $0.link == link }
            left.removeAll { $0.link == link }
            let ready = self.ready.filter { $0.link == link }
            if !mine.isEmpty, !groups.contains(where: { $0.name == DeskList.needsYou }) {
                groups.insert((name: DeskList.needsYou, rows: []), at: 0)
            }
            var placed = false
            for group in groups {
                var entries = group.rows.map { DeskList.Entry<Review>.session($0) }
                if group.name == DeskList.needsYou, !placed {
                    placed = true
                    entries = DeskList.needsYou(group.rows, reviews: mine, session: \.card.id)
                }
                let items = DeskList.under(entries, ready: ready, session: \.card.id).map { entry -> Item in
                    switch entry {
                    case .session(let session): return .session(Row(link: link, session: session))
                    case .review(let review): return .review(review)
                    case .ready(let review): return .ready(review)
                    }
                }
                Self.add(group.name, items, to: &out, merge: n > 0)
            }
        }
        // A computer with reviews and no list yet: its reviews lead NEEDS YOU.
        if !left.isEmpty {
            let items = left.map(Item.review)
            if let i = out.firstIndex(where: { $0.name == DeskList.needsYou }) {
                out[i].items = items + out[i].items
            } else {
                Self.add(DeskList.needsYou, items, to: &out, merge: true)
            }
        }
        return out
    }

    /// Adds a group's items: to the group of the same name when `merge`, else as a group of its
    /// own. A group only a later computer has goes to its place in the desk's order, so HELD
    /// stays last (#684).
    private static func add(_ name: String, _ items: [Item], to out: inout [Section], merge: Bool) {
        if merge, let i = out.firstIndex(where: { $0.name == name }) {
            out[i].items += items
            return
        }
        let again = out.filter { $0.name == name }.count
        let section = Section(id: again == 0 ? name : "\(name) \(again + 1)", name: name, items: items)
        if merge {
            out.insert(section, at: DeskList.place(name, among: out.map(\.name)))
        } else {
            out.append(section)
        }
    }

    /// One chip per machine: each desk's list of machines, or a paired computer that sends none.
    /// A machine another link shows has no chip here.
    var machines: [Machine] {
        MachineChips.chips(links.map {
            MachineChips.Link(id: $0.id, label: $0.label, live: $0.phase == .live, list: $0.list, hosts: $0.state?.hosts ?? [])
        }, pairing: pairing)
    }

    /// The limits line: the chosen machine's, or under `All` the first paired computer's that
    /// shows by itself.
    var meters: [PhoneMeter] {
        switch chip {
        case .all:
            return lists.first { !covered($0.link) }?.list.meters ?? []
        case .machine(let source):
            return lists.first { $0.link.id == source.link }?.list.meters ?? []
        }
    }

    /// The machines the chip shows that a live desk cannot reach now.
    var unreachable: [Machine] {
        var pick: OnePairing.Source?
        if case .machine(let source) = chip { pick = source }
        return MachineChips.unreachable(machines, live: Set(links.filter { $0.phase == .live }.map(\.id)), pick: pick, pairing: pairing)
    }

    /// The computers whose matchblox sends its own sessions and no list of every machine.
    var outdatedDesks: [String] {
        links.filter { $0.state != nil && !$0.list && !covered($0) }.map(\.label)
    }

    /// The computers paired directly that a desk now reaches, for ⚙ to offer their removal.
    var direct: [Direct] {
        pairing.through.compactMap { item in
            guard let link = self.link(item.link), let via = self.link(item.via) else { return nil }
            return Direct(link: link.id, host: link.host, name: link.label, via: via.label)
        }
    }

    /// The reviews that wait for the owner, on the machines the chip shows: a desk's reviews are
    /// its own.
    var reviews: [Review] {
        links.flatMap { link -> [Review] in
            if case .machine(let source) = chip, source != .own(link.id) { return [] }
            return link.reviews.waiting.map { Review(link: link.id, card: $0) }
        }
    }

    /// The branches ready for review, on the machines the chip shows: a desk's are its own.
    var ready: [Review] {
        links.flatMap { link -> [Review] in
            if case .machine(let source) = chip, source != .own(link.id) { return [] }
            return link.reviews.ready.map { Review(link: link.id, card: $0) }
        }
    }

    /// Starts a feed for each paired host that has none yet, and stops the feeds of hosts that
    /// are no longer paired.
    func connect(hosts: [Host]) {
        let paired = Set(hosts.map(\.fingerprint))
        for link in links where !paired.contains(link.host.fingerprint) {
            tasks.removeValue(forKey: link.id)?.cancel()
            reviewTasks.removeValue(forKey: link.id)?.cancel()
            finishAll(link: link.id) { "\(link.label) is removed; the \($0) was not sent" }
            names.remove(id: link.id)
        }
        links.removeAll { !paired.contains($0.host.fingerprint) }
        hostLinks.keep(hosts)
        for host in hosts where !links.contains(where: { $0.host.fingerprint == host.fingerprint }) {
            if host.isDemo {
                #if os(iOS)
                for feed in DemoPhoneStream.load(now: now) {
                    add(host: host, label: feed.label, fingerprint: feed.fingerprint, feed: feed)
                }
                #endif
            } else {
                add(host: host, label: host.label, fingerprint: host.fingerprint, feed: hostLinks.link(host))
            }
        }
        refreshPairing()
        if clock == nil {
            clock = Task { [weak self] in
                while !Task.isCancelled {
                    try? await Task.sleep(for: .seconds(15))
                    self?.now = Date()
                }
            }
        }
    }

    /// Pocket left or came back to the screen: the unlock keeps the console's grace.
    func scene(active: Bool) {
        hostLinks.scene(active: active)
    }

    /// A pull on home: each computer out of reach dials again now, and the relative times move.
    /// It ends when every link is live, or after `refreshWait`; a live desk sends its next state
    /// as soon as anything changes, so there is nothing more to ask it.
    func refresh() async {
        now = Date()
        for link in links where link.phase != .live && !link.host.isDemo {
            let core = hostLinks.link(link.host).core
            Task { await core.tryAgain() }
        }
        let deadline = Date().addingTimeInterval(Self.refreshWait)
        while Date() < deadline, links.contains(where: { $0.phase != .live }), !Task.isCancelled {
            try? await Task.sleep(for: .milliseconds(200))
        }
    }

    static let refreshWait: TimeInterval = 5

    /// Drops a demo computer paired directly, as removing its pairing does for a real one.
    func removeDemo(link id: Int) {
        guard let link = self.link(id), link.host.isDemo else { return }
        tasks.removeValue(forKey: id)?.cancel()
        finishAll(link: id) { "\(link.label) is removed; the \($0) was not sent" }
        names.remove(id: id)
        links.removeAll { $0.id == id }
        refreshPairing()
    }

    /// What the pairing is worked out from.
    private struct PairingInput: Equatable {
        let link: Int
        let fingerprint: String
        let state: PhoneState?
        let live: Bool
        let list: Bool
    }

    @ObservationIgnored private var pairingInputs: [PairingInput]?

    /// Works out again which link shows each machine, after any link's state or reach changes:
    /// only when one did, or `again` when its grace ran out.
    private func refreshPairing(again: Bool = false) {
        let inputs = links.map {
            PairingInput(link: $0.id, fingerprint: $0.fingerprint, state: $0.state, live: $0.phase == .live, list: $0.list)
        }
        guard again || inputs != pairingInputs else { return }
        pairingInputs = inputs
        pairing.update(inputs.map {
            OnePairing.Feed(link: $0.link, fingerprint: $0.fingerprint, state: $0.state, live: $0.live && $0.list)
        })
        // A desk's rows that differ from a machine's own give its pairing back once the grace runs
        // out, though no feed changes then.
        settle?.cancel()
        if let at = pairing.settles {
            settle = Task { [weak self] in
                try? await Task.sleep(for: .seconds(max(0, at.timeIntervalSinceNow)))
                guard !Task.isCancelled else { return }
                self?.refreshPairing(again: true)
            }
        }
        if case .machine(let source) = chip, !machines.contains(where: { $0.source == source }) {
            chip = .all
        }
    }

    /// Why feeds stopped, once each: one cancelled Face ID stops every computer with one line.
    var problems: [String] {
        var seen: Set<String> = []
        return links.compactMap(\.problem).filter { seen.insert($0).inserted }
    }

    /// Opens again every feed that stopped with this problem, under one Face ID prompt.
    func retry(_ problem: String) {
        for i in links.indices where links[i].problem == problem {
            links[i].problem = nil
            links[i].phase = .connecting
            listen(links[i])
        }
    }

    /// `Can't reach desk yet · trying again`, for each computer that is not live, so the list
    /// never stands empty and quiet while one of them may have agents waiting.
    var reachLines: [String] {
        links.compactMap { link in
            guard link.problem == nil, !covered(link) else { return nil }
            switch link.phase {
            case .reaching(let since, says: true):
                return link.state == nil
                    ? "Can't reach \(link.label) yet · trying again"
                    : "Can't reach \(link.label) yet · seen \(RowText.ago(since, now: now))"
            case .connecting where link.state == nil, .reaching(_, says: false) where link.state == nil:
                return "Connecting to \(link.label)…"
            case .connecting, .reaching, .live, .outdated:
                return nil
            }
        }
    }

    /// The row's computer cannot be reached now: it dims.
    func away(_ row: Row) -> Bool {
        guard let link = self.link(row.link), case .reaching(_, says: true) = link.phase else { return false }
        return true
    }

    /// The session a row opens: on the paired host whose feed listed it, on the row's machine.
    func target(of row: Row) -> SessionTarget? {
        self.link(row.link).map {
            SessionTarget(host: $0.host, id: row.session.id, name: row.session.name, machine: row.session.answerHost)
        }
    }

    /// The row home lists that a link names, on a feed of `host`: an asking island top or buzz
    /// opens its answer sheet. Nil before a list names it.
    func row(named link: OpenLink, on host: Host) -> Row? {
        sections.lazy.flatMap(\.rows).first {
            self.link($0.link)?.host.fingerprint == host.fingerprint && link.names($0.session)
        }
    }

    /// The machine a session opens on: the target's, else the one a feed of its host lists it
    /// on, else nil, for the desk's list to name.
    func machine(of target: SessionTarget) -> String? {
        if let machine = target.machine { return machine }
        return sessions(of: target.host).first { $0.id == target.id }?.answerHost
    }

    /// Whether a desk of `host` reaches `machine` now; nil when no list names it.
    func reachable(_ machine: String, on host: Host) -> Bool? {
        links.lazy.filter { $0.host.fingerprint == host.fingerprint && $0.list }
            .compactMap { $0.state?.hosts.first { $0.name == machine }?.reachable }
            .first
    }

    /// The sessions the feeds of `host` list now: the demo's computers share one host.
    func sessions(of host: Host) -> [PhoneSession] {
        links.filter { $0.host.fingerprint == host.fingerprint }.compactMap(\.state).flatMap(\.sessions)
    }

    /// The island dot of the session `target` opens, as its feed names it now; nil before a feed
    /// lists it or from an older desk.
    func dot(of target: SessionTarget) -> IslandLook.Dot? {
        sessions(of: target.host).first { $0.id == target.id }?.dot.first.flatMap(IslandLook.Dot.init(rawValue:))
    }

    /// The link a session opens on, and the name of its computer: the computer whose feed lists
    /// it, else the host's first. Nil before the host has a feed.
    func link(for target: SessionTarget) -> (core: HostLinkCore, computer: String)? {
        let ofHost = links.filter { $0.host.fingerprint == target.host.fingerprint }
        let listing = ofHost.first { $0.state?.sessions.contains { $0.id == target.id } == true }
        guard let link = listing ?? ofHost.first,
              let core = hostLinks.core(target.host, computer: link.label) else { return nil }
        return (core, link.label)
    }

    /// The link a review opens on, and the host its chat opens on.
    func reviewHost(_ review: Review) -> (core: HostLinkCore, host: Host)? {
        guard let link = self.link(review.link), let core = hostLinks.core(link.host, computer: link.label) else { return nil }
        return (core, link.host)
    }

    /// The row as the latest state of its computer has it.
    func session(of row: Row) -> PhoneSession? {
        self.link(row.link)?.state?.sessions.first { $0.linkKey == row.session.linkKey }
    }

    /// Sends an act on a row, and only to a computer that is live: one it cannot reach refuses it
    /// here. A row of another machine names it, and the desk relays the act there. `what` names
    /// the act in a refusal.
    func send(_ act: PhoneAct, for row: Row, what: String = "answer") async -> SendOutcome {
        guard let link = self.link(row.link) else {
            return .refused("\(row.session.host) is not connected; the \(what) was not sent")
        }
        let unreached = "Can't reach \(link.label) yet; the \(what) was not sent"
        guard link.phase == .live else { return .refused(unreached) }
        var act = act
        act.host = row.session.answerHost
        let sent = act
        let id = UUID().uuidString
        let feed = link.feed
        let outcome = await withCheckedContinuation { (done: CheckedContinuation<SendOutcome, Never>) in
            pending[id] = (link.id, what, done)
            Task { @MainActor in
                if await !feed.send(sent, id: id) { self.finish(id, .refused(unreached)) }
            }
        }
        if outcome == .sent {
            if what == "answer" { sends += 1 } else { rowActs += 1 }
        }
        return outcome
    }

    private func link(_ id: Int) -> Link? {
        links.first { $0.id == id }
    }

    /// An ask is new when its session asks a new question or changes again.
    private static func key(_ row: Row) -> String {
        row.id + " " + (row.session.ask?.id ?? "") + " " + (row.session.statusAt.map { "\($0.timeIntervalSince1970)" } ?? "")
    }

    private var asking: [Row] {
        sections.flatMap(\.rows).filter(\.session.asksYou)
    }

    private func drop(_ row: Row) {
        banner = row
        bannerTask?.cancel()
        bannerTask = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(1500))
            guard !Task.isCancelled else { return }
            self?.banner = nil
        }
    }

    private func finish(_ id: String, _ outcome: SendOutcome) {
        pending.removeValue(forKey: id)?.done.resume(returning: outcome)
    }

    private func finishAll(link: Int, _ why: (String) -> String) {
        for (act, wait) in pending where wait.link == link {
            finish(act, .refused(why(wait.what)))
        }
    }

    private func add(host: Host, label: String, fingerprint: String, feed: any PhoneFeed) {
        let link = Link(id: nextID, host: host, feed: feed, label: names.add(id: nextID, label: label), fingerprint: fingerprint)
        nextID += 1
        links.append(link)
        listen(link)
        watchReviews(link)
    }

    private func listen(_ link: Link) {
        let id = link.id
        let feed = link.feed
        tasks[id]?.cancel()
        tasks[id] = Task { [weak self] in
            for await event in feed.events() {
                self?.handle(event, link: id)
            }
        }
    }

    /// The review cards of a real computer's link, after each of its snapshots. The demo has
    /// none, but for the UI test's `-demoReview`.
    private func watchReviews(_ link: Link) {
        #if DEBUG && os(iOS)
        if link.host.isDemo, let i = links.firstIndex(where: { $0.id == link.id }) {
            links[i].reviews = DemoPhoneStream.reviews(on: link.label)
            return
        }
        #endif
        guard !link.host.isDemo, let core = hostLinks.core(link.host, computer: link.label) else { return }
        let id = link.id
        reviewTasks[id] = Task { [weak self] in
            for await cards in core.reviewFeed() {
                guard let self, let i = self.links.firstIndex(where: { $0.id == id }) else { return }
                if self.links[i].reviews != cards { self.links[i].reviews = cards } // each snapshot sends them again
            }
        }
    }

    /// The first list came: the dots take its rows' states, and the list shows after a moment.
    private func listCame() {
        loading = .arrived(IslandLook.dots(of: sections.flatMap(\.rows).map(\.session)))
        Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(700))
            self?.loading = .done
        }
    }

    private func handle(_ event: PhoneStream.Event, link: Int) {
        guard let id = links.firstIndex(where: { $0.id == link }) else { return }
        switch event {
        case .live(_, _, let list):
            links[id].phase = .live
            links[id].list = list
            refreshPairing()
        case .state(let state):
            // The same state again changes nothing on screen: home and the pairing stay as they are.
            let claimed = names.claim(state, for: link)
            if links[id].problem != nil { links[id].problem = nil }
            guard claimed != links[id].state else { break }
            let before = Set(asking.map(Self.key))
            links[id].state = claimed
            refreshPairing()
            if loading == .waiting { listCame() }
            let after = asking
            if seeded.contains(link), let new = after.first(where: { !before.contains(Self.key($0)) && !shown.contains(Self.key($0)) }) {
                drop(new)
            }
            seeded.insert(link)
            shown.formUnion(after.map(Self.key))
        case .result(let actID, let outcome):
            switch outcome {
            case .sent: finish(actID, .sent)
            case .gone: finish(actID, .gone)
            case .failed(let why):
                let what = pending[actID]?.what ?? "answer"
                finish(actID, .refused("\(links[id].label) refused the \(what): \(why)"))
            }
        case .error(let why):
            links[id].problem = why
            if loading == .waiting { loading = .done }
        case .outdated(let outdated):
            links[id].phase = .outdated(outdated)
            refreshPairing()
        case .reaching(let since, let says):
            links[id].phase = .reaching(since: since, says: says)
            refreshPairing()
            let label = links[id].label
            finishAll(link: link) { "Can't reach \(label) yet; the \($0) was not sent" }
        case .opened, .output, .ended, .chat, .pong:
            break
        }
    }
}
