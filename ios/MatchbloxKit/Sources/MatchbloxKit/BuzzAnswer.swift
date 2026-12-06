import Foundation
import UserNotifications

/// The answer an approval's buzz carries in its sealed part (internal/push/payload.go `Answer`):
/// what `choose` checks, the two picks, and the one-use ticket. A pick with `n` 0 is the Esc key.
/// The ticket is a secret: nothing logs it, nor the request that holds it.
public struct BuzzAnswer: Codable, Equatable, Sendable {
    public struct Pick: Codable, Equatable, Sendable {
        public let n: Int
        public let text: String

        public init(n: Int, text: String) {
            self.n = n
            self.text = text
        }
    }

    public enum Choice: String, CaseIterable, Sendable { case approve, decline }

    public let pane: String
    public let pid: Int
    public let start: UInt64
    public let sign: String
    public let approve: Pick
    public let reject: Pick
    public let ticket: String

    public init(pane: String, pid: Int, start: UInt64, sign: String, approve: Pick, reject: Pick, ticket: String) {
        self.pane = pane; self.pid = pid; self.start = start; self.sign = sign
        self.approve = approve; self.reject = reject; self.ticket = ticket
    }

    public func pick(_ choice: Choice) -> Pick {
        switch choice {
        case .approve: approve
        case .decline: reject
        }
    }

    // MARK: The notification

    /// A notification action. Each needs the unlock, and none brings the app to the foreground:
    /// the answer goes from the lock screen, by the phone's paired key, and only after Face ID
    /// or the passcode.
    public struct Action {
        public let choice: Choice
        public let title: String
        public let options: UNNotificationActionOptions

        public var id: String { "answer.\(choice.rawValue)" }

        public var notificationAction: UNNotificationAction {
            UNNotificationAction(identifier: id, title: title, options: options)
        }
    }

    public static var actions: [Action] {
        [
            Action(choice: .approve, title: "Approve", options: [.authenticationRequired]),
            Action(choice: .decline, title: "Decline", options: [.authenticationRequired, .destructive]),
        ]
    }

    /// The choice of a tapped action; nil for a tap on the notification itself or a dismiss.
    public static func choice(action id: String) -> Choice? {
        actions.first { $0.id == id }?.choice
    }

    /// The buzz extension keeps the answer in the notification's `userInfo` under this key, as JSON text.
    public static let userInfoKey = "answer"

    public var userInfoValue: String {
        String(decoding: try! JSONEncoder().encode(self), as: UTF8.self)
    }

    public init?(userInfo: [AnyHashable: Any]) {
        guard let text = userInfo[Self.userInfoKey] as? String,
              let answer = try? JSONDecoder().decode(Self.self, from: Data(text.utf8))
        else { return nil }
        self = answer
    }

    // MARK: The host

    /// The one JSON line `matchblox push answer` reads (cmd/matchblox/answer.go `answerRequest`).
    /// `host` names the machine of a wait the desk relays; "" for the desk's own.
    public func requestLine(pick choice: Choice, host: String = "") -> Data {
        let p = pick(choice)
        let request = Request(
            ticket: ticket, pane: pane, pid: pid, start: start, n: p.n, text: p.text, sign: sign, host: host.isEmpty ? nil : host)
        var d = try! JSONEncoder().encode(request)
        d.append(UInt8(ascii: "\n"))
        return d
    }

    private struct Request: Encodable {
        let ticket: String
        let pane: String
        let pid: Int
        let start: UInt64
        let n: Int
        let text: String
        let sign: String
        let host: String?
    }

    /// What `matchblox push answer` replies: `{"ok":true}`, or `{"ok":false,"error":"<words>"}`.
    public struct Reply: Decodable, Equatable, Sendable {
        public let ok: Bool
        public let error: String?

        public init(ok: Bool, error: String?) {
            self.ok = ok
            self.error = error
        }
    }

    /// The first complete line of `output` that is a reply. The login shell of the host can print
    /// other lines first.
    public static func reply(in output: Data) -> Reply? {
        var lines = output.split(separator: UInt8(ascii: "\n"), omittingEmptySubsequences: false)
        lines.removeLast()
        for line in lines {
            let text = String(decoding: line, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
            guard text.hasPrefix("{") else { continue }
            if let reply = try? JSONDecoder().decode(Reply.self, from: Data(text.utf8)) { return reply }
        }
        return nil
    }

    // MARK: The words

    /// What the phone says once the host took the answer.
    public static func result(_ choice: Choice, name: String) -> String {
        switch choice {
        case .approve: "Approved: \(name)"
        case .decline: "Declined: \(name)"
        }
    }

    /// Who asks, from a buzz line (internal/push/seal.go `BuzzLine`):
    /// `work-1 · desk asks: "Bash"` gives `work-1 · desk`.
    public static func name(line: String) -> String {
        var who = line.range(of: ": \"").map { String(line[..<$0.lowerBound]) } ?? line
        for word in [" asks", " waits", " finished its turn"] where who.hasSuffix(word) {
            who.removeLast(word.count)
            break
        }
        return who
    }
}
