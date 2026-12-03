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

/// The sessions of every paired computer, for the Needs you screen. Each computer has its own
/// feed; the marks (seen, snoozed, cleared) stay on this phone.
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
        var phase: Phase = .connecting
        var state: PhoneState?
        /// Why the feed stopped and does not come back by itself.
        var problem: String?
    }

    private(set) var links: [Link] = []
    var marks: [String: Marks] = [:]
    var grouping: Cards.Grouping = .chain
    /// The names of the open piles.
    var open: Set<String> = []
    private(set) var now = Date()
    /// The card whose sheet is up.
    var sheet: Card?
    /// The session to open once the sheet is gone: a push under a sheet still on screen leaves
    /// the session screen blank.
    var opening: SessionTarget?
    /// The repo the screen shows alone, picked in the sidebar.
    var space: String?
    /// The match head's stop.
    var head = 0
    /// A new card that arrived while the screen is open, for 1.5 s.
    private(set) var banner: Card?
    /// Counts the answers that went, for a firm tick each.
    private(set) var sends = 0
    /// Counts the clears, for a firm tick each.
    private(set) var clears = 0
    /// `Cleared 3. Nothing was answered.`, for a moment after a clear.
    private(set) var toast: String?

    /// What came of an answer.
    enum SendOutcome: Equatable {
        case sent
        /// The question the sheet showed is gone: nothing was typed.
        case gone
        /// Nothing was typed; the words say why.
        case refused(String)
    }

    /// Every session is claimed under the name of the link it came on, and routed by it.
    @ObservationIgnored private var names = PhoneLinks()
    /// One link per paired computer, which the sessions it opens share.
    @ObservationIgnored private let hostLinks = Links()
    /// A host whose matchblox speaks no phone mode, when no other computer feeds the screen:
    /// the app opens its console with the line.
    @ObservationIgnored var onFallback: (Host, String) -> Void = { _, _ in }
    @ObservationIgnored private var tasks: [Int: Task<Void, Never>] = [:]
    @ObservationIgnored private var nextID = 0
    @ObservationIgnored private var clock: Task<Void, Never>?
    @ObservationIgnored private var toastTask: Task<Void, Never>?
    @ObservationIgnored private var bannerTask: Task<Void, Never>?
    /// The cards this screen has shown, so a new one drops in as a banner.
    @ObservationIgnored private var shown: Set<String> = []
    /// The links whose first state came: their cards are not new.
    @ObservationIgnored private var seeded: Set<Int> = []
    @ObservationIgnored private let defaults = UserDefaults.standard
    /// The answers that wait for their result, by act id, with their link's id.
    @ObservationIgnored private var pending: [String: (link: Int, done: CheckedContinuation<SendOutcome, Never>)] = [:]

    var cards: Cards {
        var states = links.compactMap(\.state)
        if let space {
            states = states.map { state in
                var state = state
                state.sessions = state.sessions.filter { $0.repo == space }
                return state
            }
        }
        return Cards(states: states, marks: marks, now: now)
    }

    struct Space: Identifiable {
        let name: String
        let count: Int

        var id: String { name }
    }

    /// The repos of every session, with their counts, most first.
    var spaces: [Space] {
        var counts: [String: Int] = [:]
        for s in links.compactMap(\.state).flatMap(\.sessions) where !s.repo.isEmpty {
            counts[s.repo, default: 0] += 1
        }
        return counts.map { Space(name: $0.key, count: $0.value) }.sorted { $0.count != $1.count ? $0.count > $1.count : $0.name < $1.name }
    }

    var chains: [PhoneChain] { links.compactMap(\.state).flatMap(\.chains) }

    var meters: [PhoneMeter] { links.compactMap(\.state).flatMap(\.meters) }

    /// Starts a feed for each paired host that has none yet, and stops the feeds of hosts that
    /// are no longer paired.
    func connect(hosts: [Host]) {
        let paired = Set(hosts.map(\.fingerprint))
        for link in links where !paired.contains(link.host.fingerprint) {
            tasks.removeValue(forKey: link.id)?.cancel()
            finishAll(link: link.id, "\(link.label) is removed; the answer was not sent")
        }
        for link in links where !paired.contains(link.host.fingerprint) {
            names.remove(id: link.id)
        }
        links.removeAll { !paired.contains($0.host.fingerprint) }
        hostLinks.keep(hosts)
        for host in hosts where !links.contains(where: { $0.host.fingerprint == host.fingerprint }) {
            if host.isDemo {
                for feed in DemoPhoneStream.load(now: now) {
                    add(host: host, label: feed.label, feed: feed)
                }
            } else {
                add(host: host, label: host.label, feed: hostLinks.link(host))
            }
        }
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

    /// `Can't reach desk yet · seen 4 min ago` for a session of a computer that the feed has
    /// tried to reach for longer than `QuietRetry.window`. A shorter drop says nothing.
    func reachLine(_ session: PhoneSession) -> String? {
        guard let link = self.link(of: session),
              case .reaching(let since, says: true) = link.phase else { return nil }
        return "Can't reach \(link.label) yet · seen \(CardText.ago(since, now: now))"
    }

    /// `Can't reach build-box yet · trying again`, for each computer that is not live, so
    /// `Nothing needs you` never stands alone while one of them may have agents waiting.
    var reachLines: [String] {
        links.compactMap { link in
            guard link.problem == nil else { return nil }
            switch link.phase {
            case .reaching(let since, says: true):
                return link.state == nil
                    ? "Can't reach \(link.label) yet · trying again"
                    : "Can't reach \(link.label) yet · seen \(CardText.ago(since, now: now))"
            case .connecting where link.state == nil, .reaching(_, says: false) where link.state == nil:
                return "Connecting to \(link.label)…"
            case .connecting, .reaching, .live, .outdated:
                return nil
            }
        }
    }

    /// The paired host whose feed sent this session.
    func host(of session: PhoneSession) -> Host? {
        link(of: session)?.host
    }

    /// The sessions the feeds of `host` list now: the demo's two computers share one host.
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

    /// Hides the cards for 15 minutes; nothing reaches the host.
    func snooze(_ cards: [Card]) {
        now = Date()
        for card in cards {
            marks[card.session.host, default: Marks()].snooze(card.session, now: now)
        }
        save()
    }

    /// Removes the cards until their sessions ask again or finish another turn; nothing reaches
    /// the host.
    func clear(_ cards: [Card]) {
        guard !cards.isEmpty else { return }
        for card in cards {
            marks[card.session.host, default: Marks()].clear(card.session)
        }
        save()
        clears += 1
        toast = "Cleared \(cards.count). Nothing was answered."
        toastTask?.cancel()
        toastTask = Task { [weak self] in
            try? await Task.sleep(for: .seconds(3))
            guard !Task.isCancelled else { return }
            self?.toast = nil
        }
    }

    /// The owner opened the session: its finished turn is seen.
    func opened(_ session: PhoneSession) {
        marks[session.host, default: Marks()].open(session)
        save()
    }

    /// The marks of each real computer, kept per host on this phone. The demo's are not kept.
    private func save() {
        for link in links where !link.host.isDemo {
            guard let mark = marks[link.label], let data = try? JSONEncoder().encode(mark) else { continue }
            defaults.set(data, forKey: Self.marksKey(link.host))
        }
    }

    private func loadMarks(_ link: Link) {
        guard marks[link.label] == nil, let data = defaults.data(forKey: Self.marksKey(link.host)),
              let mark = try? JSONDecoder().decode(Marks.self, from: data) else { return }
        marks[link.label] = mark
    }

    /// By the host's key fingerprint: a host that renames itself keeps its marks.
    private static func marksKey(_ host: Host) -> String { "needsYou.marks." + host.fingerprint }

    /// The link a session came on, by the name it was claimed under.
    private func link(of session: PhoneSession) -> Link? {
        guard let id = names.link(of: session) else { return nil }
        return links.first(where: { $0.id == id })
    }

    /// The session as the latest state of its computer has it.
    func session(of card: Card) -> PhoneSession? {
        link(of: card.session)?.state?.sessions.first(where: { $0.key == card.session.key })
    }

    /// Sends an answer, and only to a computer that is live: one it cannot reach refuses it here.
    func send(_ act: PhoneAct, for session: PhoneSession) async -> SendOutcome {
        guard let link = self.link(of: session) else {
            return .refused("\(session.host) is not connected; the answer was not sent")
        }
        let unreached = "Can't reach \(link.label) yet; the answer was not sent"
        guard link.phase == .live else { return .refused(unreached) }
        let id = UUID().uuidString
        let feed = link.feed
        let outcome = await withCheckedContinuation { (done: CheckedContinuation<SendOutcome, Never>) in
            pending[id] = (link.id, done)
            Task { @MainActor in
                if await !feed.send(act, id: id) { self.finish(id, .refused(unreached)) }
            }
        }
        if outcome == .sent { sends += 1 }
        return outcome
    }

    /// A card is new when its session asks a new question or finishes a new turn.
    private static func key(_ card: Card) -> String {
        card.id + " " + (card.session.ask?.id ?? "") + " " + (card.at.map { "\($0.timeIntervalSince1970)" } ?? "")
    }

    private func drop(_ card: Card) {
        banner = card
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

    private func finishAll(link: Int, _ why: String) {
        for (act, wait) in pending where wait.link == link {
            finish(act, .refused(why))
        }
    }

    private func add(host: Host, label: String, feed: any PhoneFeed) {
        let link = Link(id: nextID, host: host, feed: feed, label: names.add(id: nextID, label: label))
        nextID += 1
        links.append(link)
        listen(link)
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

    private func handle(_ event: PhoneStream.Event, link: Int) {
        guard let id = links.firstIndex(where: { $0.id == link }) else { return }
        switch event {
        case .live:
            links[id].phase = .live
        case .state(let state):
            let before = Set(cards.cards.map(Self.key))
            links[id].state = names.claim(state, for: link)
            links[id].problem = nil
            if !links[id].host.isDemo { loadMarks(links[id]) }
            now = Date()
            let after = cards.cards
            if seeded.contains(link), let new = after.first(where: { $0.kind != .done && !before.contains(Self.key($0)) && !shown.contains(Self.key($0)) }) {
                drop(new)
            }
            seeded.insert(link)
            shown.formUnion(after.map(Self.key))
        case .result(let actID, let outcome):
            switch outcome {
            case .sent: finish(actID, .sent)
            case .gone: finish(actID, .gone)
            case .failed(let why): finish(actID, .refused("\(links[id].label) refused the answer: \(why)"))
            }
        case .error(let why):
            links[id].problem = why
        case .outdated(let outdated):
            links[id].phase = .outdated(outdated)
            if links.allSatisfy({ $0.state == nil }) {
                onFallback(links[id].host, Opening.fallbackLine(host: links[id].label, update: outdated))
            }
        case .reaching(let since, let says):
            links[id].phase = .reaching(since: since, says: says)
            finishAll(link: link, "Can't reach \(links[id].label) yet; the answer was not sent")
        case .opened, .output, .ended, .pong:
            break
        }
    }
}
