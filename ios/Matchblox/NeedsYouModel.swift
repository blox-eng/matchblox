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

    /// A group of the desk's list, with its rows in the desk's order.
    struct Section: Identifiable, Equatable {
        /// The name, made unique when the desk names a group twice.
        let id: String
        let name: String
        var rows: [Row]
    }

    /// A machine chip: one machine of a desk's list, or a paired computer that sends none. It is
    /// keyed by its link and host, never by its name, which two machines may share.
    struct Machine: Identifiable, Equatable {
        let source: OnePairing.Source
        let name: String
        let reachable: Bool
        /// Why the desk does not reach it now.
        let why: String
        /// The paired computer that reaches it.
        let via: String
        /// The chip's words: the name, and the computer that reaches it when another machine
        /// shares the name.
        var label: String

        var id: OnePairing.Source { source }
    }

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

    /// A review that waits for the owner, on the link it came on.
    struct Review: Identifiable, Equatable {
        let link: Int
        let card: ReviewCard

        var id: String { "\(link) \(card.id)" }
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

    /// Each link's rows for the chip, as its desk ordered them, without the machines another
    /// link shows.
    private var lists: [(link: Link, list: DeskList)] {
        links.compactMap { link in
            guard let state = link.state, let chip = deskChip(on: link) else { return nil }
            var shown = state
            shown.sessions.removeAll { pairing.hidden.contains(.of($0, link: link.id)) }
            return (link: link, list: DeskList(state: shown, chip: chip, list: link.list))
        }
    }

    /// The pick as `link`'s desk names it; nil when the pick is a machine of another link.
    private func deskChip(on link: Link) -> DeskList.Chip? {
        switch chip {
        case .all: return .all
        case .machine(let source) where source.link == link.id: return source.host.map(DeskList.Chip.machine) ?? .own
        case .machine: return nil
        }
    }

    private func covered(_ link: Link) -> Bool {
        pairing.hidden.contains(.own(link.id))
    }

    /// The desk's groups, in its order. A second paired computer adds its rows to the group of
    /// the same name, after the first's.
    var sections: [Section] {
        var out: [Section] = []
        for (n, shown) in lists.enumerated() {
            for group in shown.list.groups {
                let rows = group.rows.map { Row(link: shown.link.id, session: $0) }
                if n > 0, let i = out.firstIndex(where: { $0.name == group.name }) {
                    out[i].rows += rows
                } else {
                    let again = out.filter { $0.name == group.name }.count
                    out.append(Section(id: again == 0 ? group.name : "\(group.name) \(again + 1)", name: group.name, rows: rows))
                }
            }
        }
        return out
    }

    /// One chip per machine: each desk's list of machines, or a paired computer that sends none.
    /// A machine another link shows has no chip here.
    var machines: [Machine] {
        var out: [Machine] = []
        for link in links {
            let hosts = link.state?.hosts ?? []
            let live = link.phase == .live
            if link.list, !hosts.isEmpty {
                for host in hosts {
                    let source = OnePairing.Source.of(host, link: link.id)
                    guard !pairing.hidden.contains(source) else { continue }
                    out.append(Machine(source: source, name: host.name, reachable: host.reachable && live, why: host.why, via: link.label, label: host.name))
                }
            } else if !covered(link) {
                out.append(Machine(source: .own(link.id), name: link.label, reachable: live, why: "", via: link.label, label: link.label))
            }
        }
        for i in out.indices where out.filter({ $0.name == out[i].name }).count > 1 && out[i].source.host != nil {
            out[i].label = "\(out[i].name) via \(out[i].via)"
        }
        return out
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
        machines.filter { machine in
            guard !machine.reachable, links.contains(where: { $0.id == machine.source.link && $0.phase == .live }) else { return false }
            if case .machine(let source) = chip { return source == machine.source }
            return true
        }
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
            return link.reviews.reviews
                .filter { $0.state == "waits" || $0.state == "pushed-unreviewed" }
                .map { Review(link: link.id, card: $0) }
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
                for feed in DemoPhoneStream.load(now: now) {
                    add(host: host, label: feed.label, fingerprint: feed.fingerprint, feed: feed)
                }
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

    /// Drops a demo computer paired directly, as removing its pairing does for a real one.
    func removeDemo(link id: Int) {
        guard let link = self.link(id), link.host.isDemo else { return }
        tasks.removeValue(forKey: id)?.cancel()
        finishAll(link: id) { "\(link.label) is removed; the \($0) was not sent" }
        names.remove(id: id)
        links.removeAll { $0.id == id }
        refreshPairing()
    }

    /// Works out again which link shows each machine, after any link's state or reach changes.
    private func refreshPairing() {
        pairing.update(links.map {
            OnePairing.Feed(link: $0.id, fingerprint: $0.fingerprint, state: $0.state, live: $0.phase == .live && $0.list)
        })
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
        sections.flatMap(\.rows).filter(\.session.asks)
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
    /// none.
    private func watchReviews(_ link: Link) {
        guard !link.host.isDemo, let core = hostLinks.core(link.host, computer: link.label) else { return }
        let id = link.id
        reviewTasks[id] = Task { [weak self] in
            for await cards in core.reviewFeed() {
                guard let self, let i = self.links.firstIndex(where: { $0.id == id }) else { return }
                self.links[i].reviews = cards
            }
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
            let before = Set(asking.map(Self.key))
            links[id].state = names.claim(state, for: link)
            links[id].problem = nil
            now = Date()
            refreshPairing()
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
        case .outdated(let outdated):
            links[id].phase = .outdated(outdated)
            refreshPairing()
        case .reaching(let since, let says):
            links[id].phase = .reaching(since: since, says: says)
            refreshPairing()
            let label = links[id].label
            finishAll(link: link) { "Can't reach \(label) yet; the \($0) was not sent" }
        case .opened, .output, .ended, .pong:
            break
        }
    }
}
