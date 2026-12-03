import Foundation

/// `matchblox://open?host=<8 hex>&id=<12 hex>`: opens a session of a host in the app by its
/// phone id. An older `session=<n>` link still reads; without either, the host's console.
public struct OpenLink: Equatable, Sendable {
    public let host: String
    public let id: String?
    public let session: Int?

    public init?(host: String, id: String? = nil, session: Int? = nil) {
        guard OpenLink.isHost8(host), (session ?? 1) > 0, id.map(OpenLink.isPhoneID) ?? true,
              id == nil || session == nil
        else { return nil }
        self.host = host
        self.id = id
        self.session = session
    }

    /// The link of an id a push names: one that is not a phone id gives the host's link, which
    /// opens Needs you, never a session.
    public static func pushed(host: String, id: String?) -> OpenLink? {
        OpenLink(host: host, id: id.flatMap { isPhoneID($0) ? $0 : nil })
    }

    public init?(url: URL) {
        guard url.scheme == "matchblox", url.host == "open", url.path.isEmpty,
              let items = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems,
              Set(items.map(\.name)).count == items.count,
              let host = items.first(where: { $0.name == "host" })?.value
        else { return nil }
        if items.count == 1 {
            self.init(host: host)
            return
        }
        guard items.count == 2 else { return nil }
        if let id = items.first(where: { $0.name == "id" }) {
            guard let value = id.value else { return nil }
            self.init(host: host, id: value)
            return
        }
        guard let s = items.first(where: { $0.name == "session" })?.value,
              s.first != "0", s.allSatisfy({ $0.isASCII && $0.isNumber }), let n = Int(s)
        else { return nil }
        self.init(host: host, session: n)
    }

    public var url: URL {
        let item = id.map { "&id=\($0)" } ?? session.map { "&session=\($0)" } ?? ""
        return URL(string: "matchblox://open?host=\(host)" + item)!
    }

    /// The command that opens the same session on the host, or the console.
    public var command: String { session.map { "matchblox console --open \($0)" } ?? "matchblox console" }

    static func isHost8(_ s: String) -> Bool {
        s.utf8.count == 8 && s.utf8.allSatisfy(isLowerHex)
    }

    /// A session's phone id, as the host's `proto.IsPhoneID` takes it: 12 lowercase hex digits.
    static func isPhoneID(_ s: String) -> Bool {
        s.utf8.count == 12 && s.utf8.allSatisfy(isLowerHex)
    }

    private static func isLowerHex(_ c: UInt8) -> Bool { (c >= 48 && c <= 57) || (c >= 97 && c <= 102) }
}
