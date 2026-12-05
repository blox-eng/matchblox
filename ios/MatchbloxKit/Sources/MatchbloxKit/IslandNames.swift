import Foundation

/// The names the phone keeps for the numbers and machine tags the island shows; the host never
/// sends them in clear.
public struct IslandNames: Codable, Equatable, Sendable {
    public var sessions: [Int: String]
    public var accounts: [Int: String]
    /// Each other machine of the desk by its tag (internal/push MachineTag).
    public var machines: [String: String]

    public init(sessions: [Int: String] = [:], accounts: [Int: String] = [:], machines: [String: String] = [:]) {
        self.sessions = sessions; self.accounts = accounts; self.machines = machines
    }

    public func session(_ n: Int) -> String { sessions[n] ?? "session \(n)" }
    public func account(_ n: Int) -> String { accounts[n] ?? "account \(n)" }
    /// The machine a tag names; nil for the desk's own ("") and for a tag the phone does not know,
    /// which shows no machine, never the tag.
    public func machine(_ tag: String) -> String? { tag.isEmpty ? nil : machines[tag] }

    /// The file in the App Group for one host.
    public static func fileName(host: String) -> String { "island-names-\(host).json" }

    enum CodingKeys: String, CodingKey { case sessions, accounts, machines }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sessions = try decodeIntKeyed(c, CodingKeys.sessions)
        accounts = try decodeIntKeyed(c, CodingKeys.accounts)
        machines = try c.decodeIfPresent([String: String].self, forKey: .machines) ?? [:]
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(stringKeyed(sessions), forKey: .sessions)
        try c.encode(stringKeyed(accounts), forKey: .accounts)
        if !machines.isEmpty { try c.encode(machines, forKey: .machines) }
    }
}
