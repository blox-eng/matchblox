import Foundation

public enum Route: Equatable, Sendable {
    case scan
    case demoScan
    case pair(PairDraft)
    case console(Host)
    /// One session of a host, by its phone id. A link and the kept place carry no name: "".
    case session(Host, id: String, name: String)
    /// The agents that need the owner, over every paired host.
    case needsYou
    case hosts
    case island
    /// The Stoker screen: hold the match and ask (design/0022). Never kept as the opening place.
    case stoker
    case reach(Host, ConnectFailure)
}

public enum Opening {
    /// No host opens home (pair or demo). The place Pocket left from opens again while its host
    /// is paired, in the mode `Raw console` is in now: a kept console opens Needs you with it
    /// off, and a kept session its computer's console with it on. Else Needs you, over every host.
    public static func first(hosts: [Host], last: LastPlace = LastPlace(), raw: Bool) -> Route {
        if hosts.isEmpty { return .hosts }
        switch last.route(hosts: hosts) {
        case .console(let host)?: return raw ? .console(host) : .needsYou
        case .session(let host, _, _)? where raw: return .console(host)
        case let kept?: return kept
        case nil: return .needsYou
        }
    }

    /// A host whose matchblox speaks no phone mode opens its console, as before Needs you.
    public static func fallback(host: Host) -> Route {
        .console(host)
    }

    /// Why a Needs you feed stopped trying: the console's words for a key the person must fix,
    /// and for a host never reached, whose address its console can change.
    public static func feedStopLine(_ failure: ConnectFailure, host: String) -> String {
        switch failure {
        case .hostKeyChanged, .refused: message(for: failure, host: host)
        case .unreachable, .closed: "Can't reach \(host). Open it to check its address, then tap Try again."
        }
    }

    /// Face ID was cancelled or failed: every feed and session stops with this line, and one Try
    /// again opens them all.
    public static let faceIDLine = "Face ID did not unlock. Tap Try again."

    /// The key would not load for a reason other than Face ID.
    public static func keyLockedLine(host: String) -> String {
        "The key of \(host) is still locked. Tap Try again to unlock it."
    }

    /// The one line over that console: which side to update.
    public static func fallbackLine(host: String, update: PhoneStream.Outdated) -> String {
        switch update {
        case .host: "Update matchblox on \(host) for the native list"
        case .pocket: "Update Pocket for the native list of \(host)"
        }
    }

    /// What is too old for Pocket to open sessions on a computer.
    public enum Update: Equatable, Sendable {
        case matchblox
        case tmux
        case pocket
    }

    public static func updateLine(host: String, need: Update) -> String {
        switch need {
        case .matchblox: "Update matchblox on \(host) to open sessions in Pocket"
        case .tmux: "Update tmux on \(host) to 3.2 or later to open sessions in Pocket"
        case .pocket: "Update Pocket to open sessions on \(host)"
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

    /// How long an opened console may draw nothing before Pocket says so.
    public static let firstDrawWait = Duration.seconds(15)

    public static func silentMessage(host: String) -> String {
        "matchblox console on \(host) opened but shows nothing. Tap Try again."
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
