import Foundation

/// `matchblox://open?host=<8 hex>&id=<12 hex>`: opens a session of a host in the app by its
/// phone id. `&machine=<name>` names the machine the host's desk lists it on, and `&ask=1` says
/// it asks, so the tap opens its answer sheet. An older `session=<n>` link still reads, and opens
/// Needs you, as one with neither does; in raw mode every link opens the host's console
/// (`Router.open`).
public struct OpenLink: Equatable, Sendable {
    public let host: String
    public let id: String?
    public let session: Int?
    /// The machine the desk relays the session to; nil for the desk's own, or when the link
    /// does not say, and the desk's list names it.
    public let machine: String?
    /// The session asks: a tap opens its answer sheet.
    public let ask: Bool

    public init?(host: String, id: String? = nil, session: Int? = nil, machine: String? = nil, ask: Bool = false) {
        guard OpenLink.isHost8(host), (session ?? 1) > 0, id.map(OpenLink.isPhoneID) ?? true,
              id == nil || session == nil,
              machine.map(OpenLink.isMachine) ?? true, id != nil || machine == nil && !ask
        else { return nil }
        self.host = host
        self.id = id
        self.session = session
        self.machine = machine
        self.ask = ask
    }

    /// The link of an id a push names: one that is not a phone id gives the host's link, which
    /// opens Needs you, never a session. An empty machine is the desk's own; one no desk could
    /// name is left out, and the desk's list names it.
    public static func pushed(host: String, id: String?, machine: String = "", ask: Bool = false) -> OpenLink? {
        guard let id, isPhoneID(id) else { return OpenLink(host: host) }
        return OpenLink(host: host, id: id, machine: isMachine(machine) ? machine : nil, ask: ask)
    }

    public init?(url: URL) {
        guard url.scheme == "matchblox", url.host == "open", url.path.isEmpty,
              let items = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems,
              Set(items.map(\.name)).count == items.count,
              Set(items.map(\.name)).isSubset(of: ["host", "id", "session", "machine", "ask"]),
              items.allSatisfy({ $0.value != nil })
        else { return nil }
        func value(_ name: String) -> String? { items.first { $0.name == name }?.value }
        guard let host = value("host") else { return nil }
        var session: Int?
        if let s = value("session") {
            guard s.first != "0", s.allSatisfy({ $0.isASCII && $0.isNumber }), let n = Int(s) else { return nil }
            session = n
        }
        let ask = value("ask")
        guard ask == nil || ask == "1" else { return nil }
        self.init(host: host, id: value("id"), session: session, machine: value("machine"), ask: ask != nil)
    }

    public var url: URL {
        var item = id.map { "&id=\($0)" } ?? session.map { "&session=\($0)" } ?? ""
        if let machine, let m = machine.addingPercentEncoding(withAllowedCharacters: .alphanumerics.union(.init(charactersIn: "-._"))) {
            item += "&machine=\(m)"
        }
        if ask { item += "&ask=1" }
        return URL(string: "matchblox://open?host=\(host)" + item)!
    }

    /// Whether `s`, a session a feed of the link's host lists, is the one the link names: its id,
    /// on the link's machine when the link names one.
    public func names(_ s: PhoneSession) -> Bool {
        s.id == id && (machine == nil || s.answerHost == machine)
    }

    /// A machine's name as the desk's `remote.ValidHost` takes it: ssh reads it as a host, never
    /// as an option.
    static func isMachine(_ s: String) -> Bool {
        let ok = Set("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_.@:%[]-")
        return !s.isEmpty && s.utf8.count <= 255 && s.first != "-" && s.allSatisfy(ok.contains)
    }

    static func isHost8(_ s: String) -> Bool {
        s.utf8.count == 8 && s.utf8.allSatisfy(isLowerHex)
    }

    /// A session's phone id, as the host's `proto.IsPhoneID` takes it: 12 lowercase hex digits.
    static func isPhoneID(_ s: String) -> Bool {
        s.utf8.count == 12 && s.utf8.allSatisfy(isLowerHex)
    }

    private static func isLowerHex(_ c: UInt8) -> Bool { (c >= 48 && c <= 57) || (c >= 97 && c <= 102) }
}
