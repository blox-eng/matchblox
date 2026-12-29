import Foundation

/// What the owner picked for each question of a call (`said.Answer`); picks count from 1.
public struct PhoneAnswer: Codable, Equatable, Sendable {
    public var id: String
    public var choices: [PhoneChoice]

    public init(id: String, choices: [PhoneChoice]) {
        self.id = id
        self.choices = choices
    }
}

public struct PhoneChoice: Codable, Equatable, Sendable {
    public var picks: [Int]
    public var text: String?

    public init(picks: [Int], text: String? = nil) {
        self.picks = picks
        self.text = text
    }
}

/// An act the phone sends (`proto.Act`). `host` names the machine of a row the desk relays;
/// empty for the desk itself, and then left out of the wire. `id` is the phone id of the row a
/// hold, a snooze or a kill acts on: the desk acts only while that session is the one in the
/// pane. Empty for an answer, and then left out too. `ticket` is the one-use ticket a `choose:`
/// carries, from the snapshot's prompt; empty, and left out, for every other act.
public struct PhoneAct: Codable, Equatable, Sendable {
    public var recID: String
    public var text: String
    public var confirm: String
    public var host: String
    public var id: String
    public var ticket: String

    public init(recID: String, text: String, confirm: String, host: String = "", id: String = "", ticket: String = "") {
        self.recID = recID
        self.text = text
        self.confirm = confirm
        self.host = host
        self.id = id
        self.ticket = ticket
    }

    enum CodingKeys: String, CodingKey {
        case recID = "rec_id"
        case text, confirm, host, id, ticket
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        recID = try c.decode(String.self, forKey: .recID)
        text = try c.decodeIfPresent(String.self, forKey: .text) ?? ""
        confirm = try c.decodeIfPresent(String.self, forKey: .confirm) ?? ""
        host = try c.decodeIfPresent(String.self, forKey: .host) ?? ""
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        ticket = try c.decodeIfPresent(String.self, forKey: .ticket) ?? ""
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(recID, forKey: .recID)
        try c.encode(text, forKey: .text)
        try c.encode(confirm, forKey: .confirm)
        if !host.isEmpty { try c.encode(host, forKey: .host) }
        if !id.isEmpty { try c.encode(id, forKey: .id) }
        if !ticket.isEmpty { try c.encode(ticket, forKey: .ticket) }
    }

    /// Holds the row's session (`on`) or lets it go (`off`): a phone never toggles, so a hold
    /// sent twice stays one.
    public static func park(_ s: PhoneSession, on: Bool) -> PhoneAct {
        PhoneAct(recID: "park:" + s.pane, text: on ? "on" : "off", confirm: "", id: s.id)
    }

    /// Puts the row's session at the person's own place `at`, a number above 0, higher first.
    public static func place(_ s: PhoneSession, at: Double) -> PhoneAct {
        PhoneAct(recID: "place:" + s.pane, text: number(at), confirm: "", id: s.id)
    }

    /// `place` in SHIP: the person's own order of the merges.
    public static func queuePlace(_ s: PhoneSession, at: Double) -> PhoneAct {
        PhoneAct(recID: "queue-place:" + s.pane, text: number(at), confirm: "", id: s.id)
    }

    private static func number(_ at: Double) -> String {
        at == at.rounded() && abs(at) < 1e15 ? String(Int64(at)) : String(format: "%.6f", at)
            .replacingOccurrences(of: #"0+$"#, with: "", options: .regularExpression)
    }

    /// Puts the session in SHIP, or takes it out; never a toggle, so an act sent twice stays one.
    public static func queue(pane: String, id: String, on: Bool) -> PhoneAct {
        PhoneAct(recID: "queue:" + pane, text: on ? "on" : "off", confirm: "", id: id)
    }

    /// Merges the session's pull request at the commit and into the branch that the owner saw
    /// (`proto.ShipMerge`), sent only after the owner's check.
    public static func merge(pane: String, id: String, number: Int, repo: String, base: String, head: String) -> PhoneAct {
        struct Body: Encodable {
            let number: Int
            let repo: String
            let base: String
            let head: String
        }
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        let text = (try? encoder.encode(Body(number: number, repo: repo, base: base, head: head))).map { String(decoding: $0, as: UTF8.self) } ?? ""
        return PhoneAct(recID: "merge:" + pane, text: text, confirm: "y", id: id)
    }

    /// Sends the session's failed check to it, with the end of the log.
    public static func sendFailure(pane: String, id: String) -> PhoneAct {
        PhoneAct(recID: "send-failure:" + pane, text: "", confirm: "y", id: id)
    }

    /// Holds the row's session until the snooze ends.
    public static func snooze(_ s: PhoneSession, _ end: Snooze) -> PhoneAct {
        PhoneAct(recID: "snooze:" + s.pane, text: end.rawValue, confirm: "", id: s.id)
    }

    /// Ends the row's agent, sent only from the phone's own confirmation: `anyway` because the
    /// owner saw the name and machine and chose Kill, whatever the agent does now.
    public static func kill(_ s: PhoneSession) -> PhoneAct {
        PhoneAct(recID: "kill:" + s.pane, text: "anyway", confirm: "y", id: s.id)
    }
}

/// When a snooze lifts: the three ends the desk takes.
public enum Snooze: String, CaseIterable, Sendable {
    case quarter = "15m"
    case hour = "1h"
    case asks

    public var label: String {
        switch self {
        case .quarter: "15 min"
        case .hour: "1 h"
        case .asks: "Until it asks again"
        }
    }
}

public enum PickOutcome: Equatable, Sendable {
    /// The option is marked; nothing is sent.
    case marked
    case send(PhoneAct)
    /// The question the sheet showed is gone: nothing is sent, and this says what the session says now.
    case gone(String)
    /// The sheet answers no such option.
    case ignored
}

/// The sheet's answer: a first tap on an option marks it, a second tap on the same option
/// sends it, and only to the question the sheet showed.
public struct PickMark: Equatable, Sendable {
    public let pane: String
    public let askID: String?
    public private(set) var marked: Int?
    /// The option sent and not yet answered: the desk answers only after it typed the keys.
    public private(set) var sending: Int?

    public init(session: PhoneSession) {
        pane = session.pane
        askID = session.ask?.id
    }

    /// The sheet answers a call of one single-select question; any other opens the session.
    public static func answerable(_ ask: PhoneAsk) -> Bool {
        ask.questions.count == 1 && !ask.questions[0].multiSelect && !ask.questions[0].options.isEmpty
    }

    /// `option` counts from 1; `session` is the session as the latest state has it.
    public mutating func tap(option: Int, session: PhoneSession) -> PickOutcome {
        guard sending == nil else { return .ignored }
        guard let ask = session.ask, ask.id == askID else {
            marked = nil
            return .gone("This question is gone. \(session.name) now says: \(session.said.last ?? session.word)")
        }
        guard Self.answerable(ask), option >= 1, option <= ask.questions[0].options.count else {
            return .ignored
        }
        guard marked == option else {
            marked = option
            return .marked
        }
        marked = nil
        sending = option
        let answer = PhoneAnswer(id: ask.id, choices: [PhoneChoice(picks: [option])])
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        guard let text = try? encoder.encode(answer) else { return .ignored }
        return .send(PhoneAct(recID: "pick:" + pane, text: String(decoding: text, as: UTF8.self), confirm: "y"))
    }

    /// The host typed nothing for the sent `option`. While the session still asks the same
    /// question, the pane only hid it: the mark comes back for a tap again. Else it is gone.
    public mutating func notTyped(option: Int, session: PhoneSession) -> String {
        sending = nil
        return switch tap(option: option, session: session) {
        case .gone(let text): text
        default: "The pane does not show the question now; nothing was typed. Tap again to send."
        }
    }

    /// The desk refused the sent `option`: the mark comes back, so a tap again sends again.
    public mutating func refused(option: Int, session: PhoneSession) {
        sending = nil
        _ = tap(option: option, session: session)
    }
}
