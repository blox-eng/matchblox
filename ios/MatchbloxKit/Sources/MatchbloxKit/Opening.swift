import Foundation

/// The session a console opens on: an island number, from a link, or a session's id, from a
/// tap on Needs you.
public enum SessionTarget: Equatable, Sendable {
    case number(Int)
    case id(String)
}

public enum Route: Equatable, Sendable {
    case scan
    case demoScan
    case pair(PairDraft)
    case console(Host, open: SessionTarget?)
    /// The agents that need the owner, over every paired host.
    case needsYou
    case hosts
    case island
    case reach(Host, ConnectFailure)
}

public enum Opening {
    /// No host opens home (pair or demo). The console Pocket left from opens again while its
    /// host is paired. Any other paired host opens Needs you, over every host.
    public static func first(hosts: [Host], last: LastPlace = LastPlace()) -> Route {
        if hosts.isEmpty { return .hosts }
        return last.route(hosts: hosts) ?? .needsYou
    }

    /// The session a tap on Needs you opens: by its id when the host reads ids, since numbers
    /// stop at 9 and a card's number is not the island's; else by its number; else none, and the
    /// console opens on its list.
    public static func target(of session: PhoneSession, opensByID: Bool) -> SessionTarget? {
        if opensByID, isSessionID(session.id) { return .id(session.id) }
        return session.number.map(SessionTarget.number)
    }

    /// 12 lowercase hex digits: the form the host's gate reads as an id.
    static func isSessionID(_ s: String) -> Bool {
        s.utf8.count == 12 && s.utf8.allSatisfy { ($0 >= 48 && $0 <= 57) || ($0 >= 97 && $0 <= 102) }
    }

    /// A host whose matchblox speaks no phone mode opens its console, as before Needs you.
    public static func fallback(host: Host) -> Route {
        .console(host, open: nil)
    }

    /// Why a Needs you feed stopped trying: the console's words for a key the person must fix,
    /// and for a host never reached, whose address its console can change.
    public static func feedStopLine(_ failure: ConnectFailure, host: String) -> String {
        switch failure {
        case .hostKeyChanged, .refused: message(for: failure, host: host)
        case .unreachable, .closed: "Can't reach \(host). Open it to check its address, then tap Try again."
        }
    }

    /// The one line over that console: which side to update.
    public static func fallbackLine(host: String, update: PhoneStream.Outdated) -> String {
        switch update {
        case .host: "Update matchblox on \(host) for the native list"
        case .pocket: "Update Pocket for the native list of \(host)"
        }
    }

    /// The console offers the Hosts screen while any host is paired, so the only host can be
    /// removed there too. Before, Hosts showed with two or more, and a single host could not be
    /// unpaired from the app: it opened straight into its console with no list to swipe.
    public static func consoleOffersHosts(hostCount: Int) -> Bool { hostCount >= 1 }

    /// The texts for a host that was paired before. Pairing.message keeps the texts for the pairing itself.
    public static func message(for failure: ConnectFailure, host: String) -> String {
        switch failure {
        case .unreachable:
            "Can't reach \(host)."
        case .hostKeyChanged:
            "\(host) has a new host key. Run matchblox pair on \(host) again."
        case .refused:
            "The key of this device no longer opens \(host). Run matchblox pair on \(host), then scan the new code."
        case .closed:
            "The connection to \(host) closed. Tap Try again, or scan again."
        }
    }

    public static func stopsAtOnceMessage(host: String) -> String {
        "matchblox console on \(host) stops at once. Run matchblox console on the host to see why, then tap Try again."
    }

    /// How long an opened console may go without matchblox's answer (its first signal) before
    /// Pocket says so: a stale tmux screen draws, but nothing answers under it.
    public static let answerWait = Duration.seconds(15)
    /// The seconds Pocket counts down to its own try after no answer.
    public static let retryCount = 10
    /// How long Pocket keeps trying on its own after the first silence.
    public static let retryFor = Duration.seconds(120)

    /// The line for a console that does not answer: the seconds to Pocket's own try, or, once
    /// that try is spent, the button alone.
    public static func noAnswerMessage(host: String, retryIn: Int?) -> String {
        guard let retryIn else { return "matchblox on \(host) still doesn't answer. Tap Try again." }
        return "matchblox on \(host) doesn't answer. Trying again in \(retryIn) s."
    }

    public static func endedMessage(host: String) -> String {
        "matchblox console on \(host) ended."
    }

    /// The demo has no key on a host, so only the real hosts are named in the sentence on keys.
    public static func removedNotice(_ hosts: [Host]) -> String {
        let real = hosts.filter { !$0.isDemo }.map(\.label)
        if hosts.count == 1 {
            return real.isEmpty
                ? "\(hosts[0].label) is removed."
                : "\(hosts[0].label) is removed. Remove its key on the host with matchblox devices rm."
        }
        let removed = "\(spoken(hosts.map(\.label))) are removed."
        switch real.count {
        case 0: return removed
        case 1: return "\(removed) Remove \(real[0])'s key on the host with matchblox devices rm."
        default: return "\(removed) Remove the keys of \(spoken(real)) on those hosts with matchblox devices rm."
        }
    }

    private static func spoken(_ labels: [String]) -> String {
        guard let last = labels.last, labels.count > 1 else { return labels.first ?? "" }
        return "\(labels.dropLast().joined(separator: ", ")) and \(last)"
    }
}
