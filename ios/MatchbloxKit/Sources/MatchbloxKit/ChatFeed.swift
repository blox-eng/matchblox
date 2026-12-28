import Foundation
import Observation

/// What a chat feed asks of its host: send a line to the agent, ask for an older page, answer
/// the agent's prompt, and switch its mode, with the person's confirm or without.
public struct ChatLink: Sendable {
    public var send: @Sendable (String) async throws -> Void
    public var older: @Sendable (_ stream: String, _ before: String, _ n: Int) async -> Void
    public var answer: @Sendable (ChatAnswer) async throws -> Void
    public var mode: @Sendable (_ mode: String, _ confirmed: Bool) async throws -> Void

    public init(
        send: @escaping @Sendable (String) async throws -> Void,
        older: @escaping @Sendable (_ stream: String, _ before: String, _ n: Int) async -> Void,
        answer: @escaping @Sendable (ChatAnswer) async throws -> Void = { _ in },
        mode: @escaping @Sendable (_ mode: String, _ confirmed: Bool) async throws -> Void = { _, _ in }
    ) {
        self.send = send
        self.older = older
        self.answer = answer
        self.mode = mode
    }
}

/// An answer to the agent's prompt: an option of a menu, with the sign of the menu the card
/// showed and the person's confirm of an option that widens, or the picks of a question tool's
/// call.
public enum ChatAnswer: Equatable, Sendable {
    case choose(PhonePromptOption, sign: String, confirmed: Bool = false)
    case pick(PhoneAnswer)
}

extension PhoneAnswer {
    /// What the person picked and typed, in one line: each question's answers, then the next
    /// question's after a dot.
    public func words(_ questions: [PhoneQuestion]) -> String {
        zip(choices, questions).map { choice, question in
            let labels = choice.picks.compactMap { question.options.indices.contains($0 - 1) ? question.options[$0 - 1].label : nil }
            let typed = (choice.text?.trimmingCharacters(in: .whitespacesAndNewlines)).map { [$0] } ?? []
            return (labels + typed.filter { !$0.isEmpty }).joined(separator: ", ")
        }
        .joined(separator: " · ")
    }

    /// It answers each question of the call, with options the question has, and one answer
    /// where the question takes one.
    func fits(_ questions: [PhoneQuestion]) -> Bool {
        guard choices.count == questions.count else { return false }
        return zip(choices, questions).allSatisfy { choice, question in
            let picks = Set(choice.picks)
            guard picks.count == choice.picks.count, picks.allSatisfy({ $0 >= 1 && $0 <= question.options.count }) else { return false }
            let typed = choice.text?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty == false
            let count = picks.count + (typed ? 1 : 0)
            return question.multiSelect ? count >= 1 : count == 1
        }
    }
}

/// One open chat: its entries as the host streams them, the messages sent from here until the
/// transcript has them, and whether the agent works. Entries live only in memory.
@MainActor
@Observable
public final class ChatFeed {
    public enum State: Equatable, Sendable {
        case loading
        case live
        case empty
        case needsUpdate
        case failed(String)
    }

    /// A message sent from here that the transcript does not have yet.
    public struct Sending: Identifiable, Equatable, Sendable {
        public enum Phase: Equatable, Sendable {
            case sending
            case failed(String)
            case unconfirmed(String)
        }

        public let id: UUID
        public let text: String
        public fileprivate(set) var at: Date
        public fileprivate(set) var phase: Phase
        /// The host took the message: it is never offered to send again.
        public fileprivate(set) var sent = false
    }

    static let openWait: TimeInterval = 5
    static let confirmWait: TimeInterval = 60
    static let openFailed = "Can't open this chat. Open the terminal."
    static let notSent = "Not sent. Tap to retry."
    static let notConfirmed = "Sent, not in the chat yet."
    static let notAnswered = "Not sent. Tap to try again."
    /// A snapshot this long after an answer that still shows the same menu, with a fresh ticket,
    /// asks again: the menu before its redraw comes sooner.
    static let redrawWait: TimeInterval = 2
    /// How long a refused mode switch says why.
    static let refusalShows: TimeInterval = 6
    static let notSwitched = "Not switched. Switch it in the terminal."

    /// The agent's prompt as the chat shows it: open, answered from here until the snapshot no
    /// longer shows it, or refused.
    public struct PromptCard: Identifiable, Equatable, Sendable {
        public enum Phase: Equatable, Sendable {
            case open
            /// The answer, in words, shows at once in place of the card.
            case answering(String)
            case failed(String)
        }

        public let id: UUID
        public fileprivate(set) var prompt: PhonePrompt
        public fileprivate(set) var phase: Phase
        /// The newest entry when the prompt came, or of the first window when it came before
        /// one: its answer stays under it.
        public fileprivate(set) var after: String?
        /// The ticket of the menu the answer went to, and when it went.
        fileprivate var answeredTicket = ""
        fileprivate var answeredAt: Date?

        /// An answer went from here, and the card waits for the snapshot to clear it.
        public var answering: Bool {
            if case .answering = phase { return true }
            return false
        }
    }

    /// A prompt answered from here, as one line under the entry it came after.
    public struct Chosen: Identifiable, Equatable, Sendable {
        public let id: UUID
        public let text: String
        public let after: String?
    }

    /// The line of a typed option: it goes as a message once the answer went and the menu is gone.
    private struct FollowUp {
        let card: UUID
        let text: String
        var delivered = false
        var cleared = false
    }

    public private(set) var entries: [ChatEntry] = []
    public private(set) var sending: [Sending] = []
    public private(set) var more: Bool = false
    public private(set) var state: State = .loading
    /// The entry that was first before the last older page went in: the view keeps it in place.
    public private(set) var anchor: String? = nil
    /// What the agent asks now, from the snapshot.
    public private(set) var prompt: PromptCard?
    /// The prompts answered from here while the chat is open.
    public private(set) var chosen: [Chosen] = []
    /// The agent's permission mode: one switched to from here until the snapshot shows it, else
    /// the snapshot's. Nil for an agent with no modes, or a mode this app does not know.
    public var mode: ChatMode? { switching?.to ?? ChatMode(rawValue: snapshotMode) }
    /// The mode a pick made while the agent works switches to when its turn ends: one picked
    /// from here until the snapshot shows it, else the snapshot's. Nil when none waits.
    public var next: ChatMode? {
        if let queuing { return queuing.to }
        return ChatMode(rawValue: snapshotNext)
    }
    /// The chip's words for the mode that waits for the turn's end.
    public var nextLabel: String? { next?.queuedLabel }
    /// The line over the input while a mode waits for the turn's end.
    public var nextNote: String? { next?.queuedNote }
    /// Why the last switch from here was refused, or a switch that waited for the turn's end
    /// failed, in the service's words, for a few seconds.
    public private(set) var modeRefusal: String?
    /// The snapshot says the agent works, or a message sent from here waits for its turn to end.
    public var working: Bool { busy || waiting }
    /// The last turn of the entries is the one the agent works on. False while a message sent
    /// to an idle agent is on its way: the last turn is then the one before it, and it is done.
    public var turnRuns: Bool { working && !(sentIdle && sending.contains { $0.phase == .sending }) }
    /// The agent's todo list as the window leaves it, pinned above the input.
    public private(set) var todo: ChatTodo?
    /// The window's newest Progress line, pinned at the top.
    public private(set) var progress: ChatProgress?

    private var busy: Bool = false
    private var waiting: Bool = false
    /// The agent was idle when the last message was sent from here.
    private var sentIdle: Bool = false
    /// The snapshot said busy since the last send: a not-busy one now means the turn ended.
    private var sawBusy: Bool = false
    /// A window came: later frames add to it.
    private var hasWindow: Bool = false
    private var stream: String = ""
    private var followUp: FollowUp?
    private var snapshotMode = ""
    private var snapshotNext = ""
    private var snapshotFailed = ""
    /// A switch from here: the mode it went to, and when the service said it is done.
    private var switching: (to: ChatMode, done: Date?)?
    /// A pick from here while the agent works: the mode it waits to switch to, nil for a cancel,
    /// and when the service said it took it.
    private var queuing: (to: ChatMode?, done: Date?)?
    private var refusedAt: Date?
    private let n: Int
    private let link: ChatLink
    private let now: @Sendable () -> Date
    private let opened: Date

    public init(n: Int, link: ChatLink, now: @escaping @Sendable () -> Date = { Date() }) {
        self.n = n
        self.link = link
        self.now = now
        opened = now()
    }

    /// Takes one frame of the chat's stream.
    public func receive(_ frame: ChatEntries) {
        guard frame.code.isEmpty else {
            state = frame.code == PaneCode.old ? .needsUpdate : .failed(Self.openFailed)
            return
        }
        if !frame.err.isEmpty {
            if state == .loading { state = .failed(Self.openFailed) }
            return
        }
        if !frame.stream.isEmpty { stream = frame.stream }
        let known = Set(entries.map(\.id))
        if frame.older {
            anchor = entries.first?.id
            entries = Self.unique(frame.entries.filter { !known.contains($0.id) } + entries)
            more = frame.more
        } else if frame.replace || !hasWindow {
            entries = Self.unique(frame.entries)
            more = frame.more
            if !hasWindow, var card = prompt, card.after == nil {
                card.after = entries.last?.id
                prompt = card
            }
            hasWindow = true
        } else {
            entries = Self.unique(entries + frame.entries)
        }
        let list = ChatTodo.current(entries), bar = ChatProgress.latest(entries)
        if list != todo { todo = list }
        if bar != progress { progress = bar }
        confirm(frame.older ? [] : frame.entries.filter { $0.kind == "user" && !known.contains($0.id) })
        state = entries.isEmpty ? .empty : .live
        if sawBusy { settle() }
    }

    /// The snapshot's `busy` for this session.
    public func session(busy: Bool) {
        self.busy = busy
        if busy { sawBusy = true }
        settle()
    }

    /// The snapshot's prompt for this session. A new one shows as a card; the same menu takes its
    /// new ticket. When it is gone, an answer sent from here settles into its line, and a card the
    /// terminal answered goes with no word.
    public func session(prompt next: PhonePrompt?) {
        if let next, var card = prompt, Self.same(card.prompt, next) {
            card.prompt = next
            if card.answering, next.kind != "question", next.ticket != card.answeredTicket,
               let at = card.answeredAt, now().timeIntervalSince(at) > Self.redrawWait {
                card.phase = .open
                if followUp?.card == card.id { followUp = nil }
            }
            prompt = card
            return
        }
        settlePrompt()
        prompt = next.map { PromptCard(id: UUID(), prompt: $0, phase: .open, after: entries.last?.id) }
    }

    /// The snapshot's mode for this session, the mode that waits for its turn's end, and why
    /// the last such switch failed. A switch or a pick from here settles when the snapshot shows
    /// it, or gives way to the snapshot a moment after the service said it took it.
    public func session(mode running: String, next waiting: String = "", failed: String = "") {
        snapshotMode = running
        snapshotNext = waiting
        if let switched = switching {
            if switched.to.rawValue == running {
                switching = nil
            } else if let done = switched.done, now().timeIntervalSince(done) > Self.redrawWait {
                switching = nil
            }
        }
        if let queued = queuing {
            let target = queued.to?.rawValue ?? ""
            if target == waiting || waiting.isEmpty && target == running {
                queuing = nil
            } else if let done = queued.done, now().timeIntervalSince(done) > Self.redrawWait {
                queuing = nil
            }
        }
        if !failed.isEmpty, failed != snapshotFailed {
            modeRefusal = failed
            refusedAt = now()
        }
        snapshotFailed = failed
    }

    /// Switches the agent to `to`, shown at once. A mode that runs without asking goes only with
    /// the person's `confirmed`, given in that moment, and carries it. While the agent works,
    /// the pick waits for its turn to end, and picking the running mode cancels a waiting one.
    /// Nil, and nothing sent, for a session with no mode, the mode it is in or already waits
    /// for, a switch on its way, or no confirm.
    @discardableResult
    public func switchMode(to next: ChatMode, confirmed: Bool = false) -> Task<Void, Never>? {
        guard let current = mode, switching == nil || switching?.done != nil,
              queuing == nil || queuing?.done != nil else { return nil }
        if working {
            return queue(next == current ? nil : next, confirmed: confirmed)
        }
        guard current != next, !next.widens || confirmed else { return nil }
        switching = (next, nil)
        modeRefusal = nil
        refusedAt = nil
        return Task {
            do {
                try await link.mode(next.rawValue, next.widens)
                guard switching?.to == next else { return }
                if snapshotMode == next.rawValue { switching = nil } else { switching?.done = now() }
            } catch {
                guard switching?.to == next else { return }
                switching = nil
                modeRefusal = (error as? LocalizedError)?.errorDescription ?? Self.notSwitched
                refusedAt = now()
            }
        }
    }

    /// Sends a pick made while the agent works: `to` waits for the turn's end, nil cancels the
    /// mode that waits. The act names the mode picked, the running one for a cancel, which
    /// carries no confirm: it widens nothing, and the service refuses it once the turn ended.
    private func queue(_ to: ChatMode?, confirmed: Bool) -> Task<Void, Never>? {
        guard to != self.next, !(to?.widens ?? false) || confirmed,
              let picked = to ?? mode else { return nil }
        queuing = (to, nil)
        modeRefusal = nil
        refusedAt = nil
        return Task {
            do {
                try await link.mode(picked.rawValue, to?.widens ?? false)
                guard let queued = queuing, queued.to == to, queued.done == nil else { return }
                if snapshotNext == (to?.rawValue ?? "") { queuing = nil } else { queuing?.done = now() }
            } catch {
                guard let queued = queuing, queued.to == to, queued.done == nil else { return }
                queuing = nil
                modeRefusal = (error as? LocalizedError)?.errorDescription ?? Self.notSwitched
                refusedAt = now()
            }
        }
    }

    /// Answers the menu with one of its options, shown at once. A typed option takes the
    /// person's line, which goes to the agent once its menu is gone. An option that lets the
    /// agent run without asking goes only `confirmed`, and carries the confirm. Nil, and nothing
    /// sent, for a card that cannot take it.
    @discardableResult
    public func choose(_ option: PhonePromptOption, typed line: String = "", confirmed: Bool = false) -> Task<Void, Never>? {
        guard var card = prompt, card.prompt.kind != "question", card.prompt.answerable, !card.answering,
              card.prompt.options.contains(option), !option.widens || confirmed else { return nil }
        let words = line.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !option.typed || !words.isEmpty else { return nil }
        card.phase = .answering(option.text)
        card.answeredTicket = card.prompt.ticket
        card.answeredAt = now()
        prompt = card
        followUp = option.typed ? FollowUp(card: card.id, text: words) : nil
        return deliver(.choose(option, sign: card.prompt.sign, confirmed: option.widens), card: card.id)
    }

    /// Answers every question of the question tool's call at once, shown at once. Nil, and
    /// nothing sent, for an answer that does not fit the questions.
    @discardableResult
    public func pick(_ choices: [PhoneChoice]) -> Task<Void, Never>? {
        guard var card = prompt, card.prompt.kind == "question", card.prompt.answerable, !card.answering else { return nil }
        let answer = PhoneAnswer(id: card.prompt.ask, choices: choices)
        guard answer.fits(card.prompt.questions) else { return nil }
        card.phase = .answering(answer.words(card.prompt.questions))
        prompt = card
        followUp = nil
        return deliver(.pick(answer), card: card.id)
    }

    /// Shows the message at once as `.sending`, then sends it.
    @discardableResult
    public func send(_ text: String) -> Task<Void, Never> {
        let bubble = Sending(id: UUID(), text: text, at: now(), phase: .sending)
        sending.append(bubble)
        sentIdle = !busy
        waiting = true
        sawBusy = false
        return deliver(bubble.id)
    }

    /// Sends a message that failed to go again. One the host took is not sent twice.
    @discardableResult
    public func retry(_ id: UUID) -> Task<Void, Never> {
        guard let i = sending.firstIndex(where: { $0.id == id }), case .failed = sending[i].phase else {
            return Task {}
        }
        sending[i].phase = .sending
        sending[i].at = now()
        sentIdle = !busy
        waiting = true
        sawBusy = false
        return deliver(id)
    }

    /// Asks for the page before the first entry, when the host has older ones.
    public func older() async {
        guard more, !stream.isEmpty, let first = entries.first else { return }
        await link.older(stream, first.at, n)
    }

    /// Moves the waits on: an open with no frame fails, a sent message the transcript lacks says so.
    public func tick() {
        let at = now()
        if state == .loading, at.timeIntervalSince(opened) >= Self.openWait {
            state = .failed(Self.openFailed)
        }
        var lapsed = false
        for i in sending.indices where sending[i].phase == .sending && sending[i].sent
            && at.timeIntervalSince(sending[i].at) >= Self.confirmWait {
            sending[i].phase = .unconfirmed(Self.notConfirmed)
            lapsed = true
        }
        if lapsed || sawBusy { settle() }
        if let refusedAt, at.timeIntervalSince(refusedAt) >= Self.refusalShows {
            modeRefusal = nil
            self.refusedAt = nil
        }
    }

    /// Forgets every entry and message.
    public func close() {
        entries = []
        todo = nil
        progress = nil
        sending = []
        anchor = nil
        waiting = false
        sentIdle = false
        prompt = nil
        chosen = []
        followUp = nil
        switching = nil
        queuing = nil
        modeRefusal = nil
        refusedAt = nil
    }

    private func deliver(_ answer: ChatAnswer, card id: UUID) -> Task<Void, Never> {
        Task {
            do {
                try await link.answer(answer)
                if var next = followUp, next.card == id {
                    next.delivered = true
                    followUp = next
                    sendFollowUp()
                }
            } catch {
                if followUp?.card == id { followUp = nil }
                if let i = chosen.firstIndex(where: { $0.id == id }) {
                    chosen.remove(at: i)
                } else if var card = prompt, card.id == id, card.answering {
                    card.phase = .failed(Self.refusal(error))
                    prompt = card
                }
            }
        }
    }

    /// The prompt is gone: its answer from here stays as a line.
    private func settlePrompt() {
        guard let card = prompt else { return }
        prompt = nil
        guard case .answering(let words) = card.phase else {
            if followUp?.card == card.id { followUp = nil }
            return
        }
        chosen.append(Chosen(id: card.id, text: words, after: card.after))
        if var next = followUp, next.card == card.id {
            next.cleared = true
            followUp = next
            sendFollowUp()
        }
    }

    private func sendFollowUp() {
        guard let next = followUp, next.delivered, next.cleared else { return }
        followUp = nil
        send(next.text)
    }

    /// A refusal that tells the person what to do says so in its own words; any other, the
    /// generic ones.
    private static func refusal(_ error: any Error) -> String {
        let words = (error as? LocalizedError)?.errorDescription ?? ""
        return [ChatReadError.questionChanged, ChatReadError.answerInTerminal].contains(words) ? words : notAnswered
    }

    /// One prompt across snapshots: a question by its call, a menu by its screen's sign.
    private static func same(_ a: PhonePrompt, _ b: PhonePrompt) -> Bool {
        a.kind == b.kind && (a.kind == "question" ? a.ask == b.ask : a.sign == b.sign)
    }

    private func deliver(_ id: UUID) -> Task<Void, Never> {
        Task {
            guard let text = sending.first(where: { $0.id == id })?.text else { return }
            do {
                try await link.send(text)
                if let i = sending.firstIndex(where: { $0.id == id }) { sending[i].sent = true }
            } catch {
                guard let i = sending.firstIndex(where: { $0.id == id }) else { return }
                sending[i].phase = .failed(Self.notSent)
                settle()
            }
        }
    }

    /// The dots stop once the agent is not busy and no message waits for the transcript.
    private func settle() {
        if !busy, !sending.contains(where: { $0.phase == .sending }) { waiting = false }
    }

    /// A new user entry with the words of a message on its way takes its place, however late.
    private func confirm(_ users: [ChatEntry]) {
        for entry in users {
            let words = entry.text.trimmingCharacters(in: .whitespacesAndNewlines)
            if let i = sending.firstIndex(where: { bubble in
                if case .failed = bubble.phase { return false }
                return bubble.text.trimmingCharacters(in: .whitespacesAndNewlines) == words
            }) {
                sending.remove(at: i)
            }
        }
    }

    private static func unique(_ entries: [ChatEntry]) -> [ChatEntry] {
        var seen = Set<String>()
        return entries.filter { seen.insert($0.id).inserted }
    }
}
