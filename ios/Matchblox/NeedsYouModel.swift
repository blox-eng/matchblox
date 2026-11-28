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
        case asleep(since: Date)
        case fallback(PhoneStream.Outdated)
    }

    /// One computer: the paired host that opens its sessions, and what its feed said last.
    struct Link: Identifiable {
        let id: Int
        let host: Host
        let feed: any PhoneFeed
        /// The computer's name: the paired label until the host names itself.
        var label: String
        var phase: Phase = .connecting
        var state: PhoneState?
    }

    private(set) var links: [Link] = []
    var marks: [String: Marks] = [:]
    var grouping: Cards.Grouping = .chain
    /// The names of the open piles.
    var open: Set<String> = []
    private(set) var now = Date()

    @ObservationIgnored private var tasks: [Task<Void, Never>] = []
    @ObservationIgnored private var clock: Task<Void, Never>?

    var cards: Cards {
        Cards(states: links.compactMap(\.state), marks: marks, now: now)
    }

    /// Starts a feed for each paired host that has none yet.
    func connect(hosts: [Host]) {
        for host in hosts where !links.contains(where: { $0.host.fingerprint == host.fingerprint }) {
            if host.isDemo {
                for feed in DemoPhoneStream.load(now: now) {
                    add(host: host, label: feed.label, feed: feed)
                }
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

    /// The paired host whose feed sent this session.
    func host(of session: PhoneSession) -> Host? {
        links.first(where: { $0.state?.host == session.host })?.host
    }

    private func add(host: Host, label: String, feed: any PhoneFeed) {
        let id = links.count
        links.append(Link(id: id, host: host, feed: feed, label: label))
        tasks.append(Task { [weak self] in
            for await event in feed.events() {
                self?.handle(event, link: id)
            }
        })
    }

    private func handle(_ event: PhoneStream.Event, link id: Int) {
        guard links.indices.contains(id) else { return }
        switch event {
        case .live(let host):
            links[id].phase = .live
            if !host.isEmpty { links[id].label = host }
        case .state(let state):
            links[id].state = state
            if !state.host.isEmpty { links[id].label = state.host }
            now = Date()
        case .result:
            break
        case .error:
            break
        case .fallback(let outdated):
            links[id].phase = .fallback(outdated)
        case .asleep(let since):
            links[id].phase = .asleep(since: since)
        }
    }
}
