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

    public init(picks: [Int]) {
        self.picks = picks
    }
}

/// An act the phone sends (`proto.Act`). The service runs only `pick:` acts from a phone.
public struct PhoneAct: Codable, Equatable, Sendable {
    public var recID: String
    public var text: String
    public var confirm: String

    public init(recID: String, text: String, confirm: String) {
        self.recID = recID
        self.text = text
        self.confirm = confirm
    }

    enum CodingKeys: String, CodingKey {
        case recID = "rec_id"
        case text, confirm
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
        let answer = PhoneAnswer(id: ask.id, choices: [PhoneChoice(picks: [option])])
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        guard let text = try? encoder.encode(answer) else { return .ignored }
        return .send(PhoneAct(recID: "pick:" + pane, text: String(decoding: text, as: UTF8.self), confirm: "y"))
    }

    /// The host typed nothing for the sent `option`. While the session still asks the same
    /// question, the pane only hid it: the mark comes back for a tap again. Else it is gone.
    public mutating func notTyped(option: Int, session: PhoneSession) -> String {
        switch tap(option: option, session: session) {
        case .gone(let text): text
        default: "The pane does not show the question now; nothing was typed. Tap again to send."
        }
    }
}
