/// Home's machine chips: one machine of a desk's list, or a paired computer that sends none. A
/// chip is keyed by its link and host, never by its name, which two machines may share.
public struct MachineChip: Identifiable, Equatable, Sendable {
    public let source: OnePairing.Source
    public let name: String
    public let reachable: Bool
    /// Why the desk does not reach it now.
    public let why: String
    /// The paired computer that reaches it.
    public let via: String
    /// The chip's words: the name, and the computer that reaches it when another machine shares
    /// the name.
    public var label: String

    public var id: OnePairing.Source { source }

    public init(source: OnePairing.Source, name: String, reachable: Bool, why: String, via: String, label: String) {
        self.source = source
        self.name = name
        self.reachable = reachable
        self.why = why
        self.via = via
        self.label = label
    }
}

public enum MachineChips {
    /// One paired computer, as home has it.
    public struct Link: Sendable {
        public let id: Int
        /// Its pairing's name.
        public let label: String
        public let live: Bool
        /// Its state is the desk's own list of every machine.
        public let list: Bool
        public let hosts: [PhoneHost]

        public init(id: Int, label: String, live: Bool, list: Bool, hosts: [PhoneHost]) {
            self.id = id
            self.label = label
            self.live = live
            self.list = list
            self.hosts = hosts
        }
    }

    /// One chip per machine: each desk's list of machines, or a paired computer that sends none.
    /// A machine another link shows, or that is another paired computer, has no chip here.
    public static func chips(_ links: [Link], pairing: OnePairing) -> [MachineChip] {
        var out: [MachineChip] = []
        for link in links {
            if link.list, !link.hosts.isEmpty {
                for host in link.hosts {
                    let source = OnePairing.Source.of(host, link: link.id)
                    guard !pairing.hidden.contains(source), !pairing.folded.contains(source) else { continue }
                    out.append(MachineChip(source: source, name: host.name, reachable: host.reachable && link.live, why: host.why,
                                           via: link.label, label: host.name))
                }
            } else if !pairing.hidden.contains(.own(link.id)) {
                out.append(MachineChip(source: .own(link.id), name: link.label, reachable: link.live, why: "", via: link.label, label: link.label))
            }
        }
        for i in out.indices where out.filter({ $0.name == out[i].name }).count > 1 && out[i].source.host != nil {
            out[i].label = "\(out[i].name) via \(out[i].via)"
        }
        return out
    }

    /// The machines the pick shows that a live desk cannot reach now, each with its line. A
    /// listing whose keys no desk ever named, of a name a reachable chip shows, says nothing: it
    /// may be that machine, and its line would sit beside its live rows. It hides a line only,
    /// never a chip or a pairing.
    public static func unreachable(_ chips: [MachineChip], live: Set<Int>, pick: OnePairing.Source?, pairing: OnePairing) -> [MachineChip] {
        chips.filter { chip in
            guard !chip.reachable, live.contains(chip.source.link) else { return false }
            if let pick, pick != chip.source { return false }
            let keyless = chip.source.host != nil && !pairing.knowsKeys(of: chip.source)
            return !(keyless && chips.contains { $0.reachable && $0.name == chip.name })
        }
    }
}
