import Foundation

/// The words the hand off's sheet and cards share.
enum HandoffWords {
    /// The agent's name; its id for an agent the app does not know.
    static func name(_ agent: String) -> String {
        AgentMark.name(agent) ?? agent
    }

    /// `Codex · work`; the agent's name alone with no account.
    static func title(_ agent: String, _ account: String) -> String {
        account.isEmpty ? name(agent) : name(agent) + " · " + account
    }

    static func week(_ meters: [PhoneMeter]) -> PhoneMeter? {
        meters.first { $0.window == "wk" }
    }

    /// `5h 25% · week 84%`; a reading that is not live adds `as of Mon 20:37`; `Limits not read`
    /// with no meter.
    static func limits(_ meters: [PhoneMeter], asOf: Date?, now: Date, zone: TimeZone) -> String {
        guard !meters.isEmpty else { return "Limits not read" }
        let line = meters.map { meter -> String in
            let window = meter.window == "wk" ? "week" : meter.window
            return "\(window) \(Int(meter.percent.rounded()))%"
        }.joined(separator: " · ")
        guard let read = asOf else { return line }
        return line + " · as of " + IslandLook.when(read, now: now, zone: zone, approx: false)
    }
}

extension PhoneSession {
    /// The row of a hand off whose pane holds no agent now (`proto.HandsOff`).
    public var holdsNoAgent: Bool {
        word == "hands off"
    }
}

/// The hand off sheet of one session: the row of what runs now, the choices in two groups, and
/// for the pick what happens, the note and the button. A view sets `when` and `note`, and picks
/// with `pick`. Times read in `zone`.
public struct HandoffSheetModel: Equatable, Sendable {
    /// One agent on one account: what runs now, or a choice.
    public struct Row: Equatable, Identifiable, Sendable {
        public let destination: ChatDestination
        /// `Codex · work`.
        public let title: String
        /// The account's email and plan; nil when the host read none.
        public let login: String?
        /// `5h 25% · week 84%`, with `as of Mon 20:37` for a reading that is not live, or
        /// `Limits not read`.
        public let limits: String
        /// The one meter of the row: the week's percent, else the first window's; nil with none.
        public let percent: Double?
        /// False for a row that cannot help: `no` says why, and `fix` what to do about it.
        public let canPick: Bool
        public let no: String
        public let fix: String
        /// The running agent on another account: the conversation moves with it.
        public let moves: Bool
        /// `personal has 89% of its week left. It resets Sun 22:00.`; nil with no week meter,
        /// and for a row that takes no pick.
        public let room: String?

        public var id: String {
            destination.agent + "\u{0}" + destination.account
        }

        /// `Not signed in. Sign in: Machine › Accounts.`; nil for a row that takes a pick.
        public var reason: String? {
            canPick ? nil : [no, fix].filter { !$0.isEmpty }.joined(separator: " ")
        }

        init(_ destination: ChatDestination, moves: Bool, now: Date, zone: TimeZone) {
            let title = HandoffWords.title(destination.agent, destination.account)
            let week = HandoffWords.week(destination.meters)
            let canPick = destination.no.isEmpty
            self.destination = destination
            self.title = title
            login = destination.login.isEmpty ? nil : destination.login
            limits = HandoffWords.limits(destination.meters, asOf: destination.asOf, now: now, zone: zone)
            percent = (week ?? destination.meters.first)?.percent
            self.canPick = canPick
            no = destination.no
            fix = destination.fix
            self.moves = moves
            if canPick, let week {
                let name = moves ? destination.account : title
                let left = 100 - Int(week.percent.rounded())
                var line = left >= 100 ? "\(name) has its whole week left." : "\(name) has \(max(left, 0))% of its week left."
                if let resets = week.resets, resets > now {
                    line += " It resets \(IslandLook.when(resets, now: now, zone: zone, approx: false))."
                }
                room = line
            } else {
                room = nil
            }
        }
    }

    /// The rows under one title, as `Another agent · starts from the task record`.
    public struct Group: Equatable, Identifiable, Sendable {
        public let title: String
        public let detail: String
        public let rows: [Row]

        public var id: String { title }

        /// The title and the detail in one line.
        public var line: String {
            title + " · " + detail
        }
    }

    /// What `handoffChat(to:note:when:id:machine:)` takes for the pick.
    public struct Start: Equatable, Sendable {
        public let destination: ChatDestination
        public let note: String
        public let when: String
    }

    /// What the field of the note shows while it is empty.
    public static let notePlaceholder = "One line. It wins over the task record."
    /// The line by the choice of when.
    public static let worksLine = "It works now"

    /// The session's name.
    public let session: String
    /// The host's name.
    public let host: String
    /// `rests`, `works` or `asks`; empty from an older host.
    public let state: String
    /// The host is older than the sheet: it names one account an agent, with no login and no
    /// limits. `choices` holds its rows, and `groups` is empty.
    public let isOldHost: Bool
    /// What the session runs on now; nil from an older host.
    public let nowRow: Row?
    /// `runs out Thu ~16:00`, when the week of the running account ends before it resets.
    public let runsOut: String?
    /// The choices that keep the conversation, then the other agents; a group with no row is
    /// absent.
    public let groups: [Group]
    /// Every choice, in the host's order.
    public let choices: [Row]
    /// The row the person picked; nil before a pick.
    public private(set) var picked: ChatDestination?
    /// `after` (this turn) or `now`: asked only while the session works.
    public var when = ChatHandoff.after
    /// The line for the new agent, as the person types it.
    public var note = ""

    private let fromAgent: String
    private let fromAccount: String

    public init(_ destinations: ChatDestinations, session: String, host: String, now: Date, zone: TimeZone = .current) {
        let running = destinations.now
        let rows = destinations.choices.map { choice -> Row in
            let moves = running.map { choice.keeps || choice.agent == $0.agent } ?? false
            return Row(choice, moves: moves, now: now, zone: zone)
        }
        self.session = session
        self.host = host
        state = destinations.state
        isOldHost = !destinations.isFull
        nowRow = running.map { Row($0, moves: false, now: now, zone: zone) }
        let agent = running.map { HandoffWords.name($0.agent) } ?? ""
        fromAgent = agent
        fromAccount = running?.account ?? ""
        choices = rows
        if let out = running.flatMap({ HandoffWords.week($0.meters)?.out }) {
            runsOut = "runs out " + IslandLook.when(out, now: now, zone: zone, approx: true)
        } else {
            runsOut = nil
        }
        var groups: [Group] = []
        if running != nil {
            let moves = rows.filter { $0.moves }
            let others = rows.filter { !$0.moves }
            if !moves.isEmpty {
                groups.append(Group(title: "\(agent) on another account", detail: "keeps the conversation", rows: moves))
            }
            if !others.isEmpty {
                groups.append(Group(title: "Another agent", detail: "starts from the task record", rows: others))
            }
        }
        self.groups = groups
    }

    /// Picks `row`. A row that cannot help takes no pick.
    public mutating func pick(_ row: Row) {
        guard row.canPick else { return }
        picked = row.destination
    }

    /// `Hand off hearth-api`.
    public var title: String {
        "Hand off \(session)"
    }

    /// `Update matchblox on ws-1 to see accounts and limits.`, for an older host only.
    public var updateLine: String? {
        isOldHost ? "Update matchblox on \(host) to see accounts and limits." : nil
    }

    /// The session works: the sheet asks when to hand off.
    public var asksWhen: Bool {
        !isOldHost && state == "works"
    }

    /// The session asks the person a question: no hand off starts, and the button shows the
    /// question.
    public var showsQuestion: Bool {
        !isOldHost && state == "asks"
    }

    /// The notice while the session asks: its title, then what to do. Empty otherwise.
    public var asksLines: [String] {
        showsQuestion ? ["\(session) asks you a question.", "Answer it first: a hand off would lose it."] : []
    }

    /// `After this turn` or `Now`.
    public static func whenTitle(_ when: String) -> String {
        when == ChatHandoff.now ? "Now" : "After this turn"
    }

    /// The room of the pick's week; nil with no pick, with no week meter, and while the session
    /// asks.
    public var room: String? {
        showsQuestion ? nil : pickedRow?.room
    }

    /// The three lines of what happens for the pick. Empty with no pick, while the session
    /// asks, and for an older host.
    public var steps: [String] {
        guard let row = pickedRow, !isOldHost, !showsQuestion else { return [] }
        let to = row.destination
        if row.moves {
            return [
                "\(fromAgent) stops on \(fromAccount).",
                "The conversation is copied to \(to.account).",
                "\(fromAgent) goes on there. Nothing is lost."
            ]
        }
        let first: String
        if asksWhen, when == ChatHandoff.now {
            first = "\(fromAgent) stops in the middle of its turn. It writes no new task record."
        } else if asksWhen {
            first = "When the turn ends, \(session) writes its task record."
        } else {
            first = "\(session) writes its task record."
        }
        let agent = HandoffWords.name(to.agent)
        let starts = to.account.isEmpty ? "\(agent) starts and reads the record." : "\(agent) starts on \(to.account) and reads the record."
        return [first, "\(fromAgent) stops. The pane and the branch stay.", starts]
    }

    /// A note is for another agent only: a move takes none.
    public var offersNote: Bool {
        guard let row = pickedRow, !isOldHost, !showsQuestion else { return false }
        return !row.moves
    }

    /// `Add for Codex (optional)`; nil when no note is offered.
    public var noteLabel: String? {
        guard offersNote, let row = pickedRow else { return nil }
        return "Add for \(HandoffWords.name(row.destination.agent)) (optional)"
    }

    /// The characters the note can still take of its 333; below 0 when it is too long.
    public var noteLeft: Int {
        ChatHandoff.noteLimit - sentNote.unicodeScalars.count
    }

    /// The note fits: one line of at most 333 characters.
    public var noteFits: Bool {
        noteLeft >= 0 && !sentNote.contains { $0.isNewline }
    }

    /// The button's title: `Hand off to Codex · work`, `Hand off after this turn` while the
    /// session works and the pick waits for its turn's end, `Continue on personal` for a move,
    /// `Show the question` while the session asks. Nil with no pick: the button is off.
    public var button: String? {
        if showsQuestion { return "Show the question" }
        guard let row = pickedRow else { return nil }
        if row.moves { return "Continue on \(row.destination.account)" }
        if asksWhen, when != ChatHandoff.now { return "Hand off after this turn" }
        return "Hand off to \(row.title)"
    }

    /// What the button sends. Nil with no pick, while the session asks, and for a note that
    /// does not fit. For an older host it has no note and no time: the hand off of before.
    public var start: Start? {
        guard let row = pickedRow, !showsQuestion else { return nil }
        if isOldHost { return Start(destination: row.destination, note: "", when: "") }
        guard !offersNote || noteFits else { return nil }
        return Start(
            destination: row.destination,
            note: offersNote ? sentNote : "",
            when: asksWhen && when == ChatHandoff.now ? ChatHandoff.now : ChatHandoff.after
        )
    }

    private var pickedRow: Row? {
        guard let pick = picked else { return nil }
        return choices.first { $0.destination == pick }
    }

    private var sentNote: String {
        note.trimmingCharacters(in: .whitespacesAndNewlines)
    }
}

/// The card of a hand off in the chat, from its record: the three steps while it runs, and for
/// one that failed the host's words and what the person can do.
public struct HandoffCardModel: Equatable, Sendable {
    public enum StepState: Equatable, Sendable {
        case done, now, toDo
    }

    public struct Step: Equatable, Identifiable, Sendable {
        /// 1 to 3.
        public let n: Int
        /// The step's line; the step that runs ends in `…`.
        public let text: String
        public let state: StepState

        public var id: Int { n }

        /// `✓` done, `✦` runs now, `·` to do.
        public var sign: String {
            switch state {
            case .done: "✓"
            case .now: "✦"
            case .toDo: "·"
            }
        }
    }

    /// What a button of the card does: `drop` a hand off that waits (`cancelHandoff`), hand off
    /// `now` without the wait for the task record (`handoffChat` with `now`), `restart` the old
    /// agent (`restartAgent`), `retry` the same hand off, open the `terminal`.
    public enum Act: Equatable, Sendable {
        case drop, now, restart, retry, terminal
    }

    public struct Button: Equatable, Identifiable, Sendable {
        public let act: Act
        public let title: String

        public var id: Act { act }
    }

    /// The line under the steps while the hand off runs.
    public static let draftLine = "Your draft is kept."
    /// What the chip reads while the hand off waits for the turn's end.
    public static let waitLine = "after this turn"

    /// `Handing off to Codex · work`, or `Codex did not start`.
    public let title: String
    /// `✗` for a hand off that failed; nil while it runs.
    public let sign: String?
    /// The hand off waits for the turn's end: no step runs yet.
    public let waits: Bool
    public let failed: Bool
    public let steps: [Step]
    /// Why it failed, in the host's words, and the pane's last lines.
    public let err: String
    public let lines: [String]
    /// What the pane holds after a failure, as `It went back to work.`; nil while it runs.
    public let says: String?
    /// The hand off failed and its pane holds no agent.
    public let noAgentRuns: Bool
    /// The card's buttons, the first one first.
    public let buttons: [Button]
    /// What the input reads while it is off: `Codex starts…` or `No agent runs`; nil when the
    /// input is on.
    public let inputLine: String?

    /// The card of `session`'s hand off; nil for a session with none.
    public init?(session: PhoneSession) {
        guard let record = session.handoff else { return nil }
        self.init(record, agentRuns: !session.holdsNoAgent)
    }

    /// `agentRuns`: an agent runs in the record's pane now, as the list says (`holdsNoAgent`).
    public init(_ record: HandoffRecord, agentRuns: Bool) {
        let old = HandoffWords.name(record.from.agent)
        let new = HandoffWords.name(record.to.agent)
        let move = record.kind == HandoffRecord.accountKind
        let failed = !record.err.isEmpty
        let starts = record.to.account.isEmpty ? "\(new) starts" : "\(new) starts on \(record.to.account)"
        let texts: [String]
        if move {
            texts = ["\(old) stops on \(record.from.account)", "The conversation goes to \(record.to.account)", starts]
        } else {
            texts = ["\(record.name) writes its task record", "\(old) stops", starts]
        }
        var steps: [Step] = []
        for (i, text) in texts.enumerated() {
            let n = i + 1
            let state: StepState = n < record.step ? .done : (n == record.step ? .now : .toDo)
            steps.append(Step(n: n, text: state == .now && !failed ? text + "…" : text, state: state))
        }
        let retry = Button(act: .retry, title: "Try \(move ? record.to.account : new) again")
        let terminal = Button(act: .terminal, title: "Open terminal")

        self.steps = steps
        self.failed = failed
        waits = !failed && record.step == 0
        err = record.err
        lines = record.lines
        noAgentRuns = failed && !agentRuns
        if !failed {
            title = "Handing off to \(HandoffWords.title(record.to.agent, record.to.account))"
            sign = nil
            says = nil
            inputLine = record.step == 0 ? nil : "\(new) starts…"
            if record.step == 0 {
                buttons = [Button(act: .drop, title: "Do not hand off")]
            } else if record.step == 1, !move {
                buttons = [Button(act: .now, title: "Hand off now")]
            } else {
                buttons = []
            }
        } else if !agentRuns {
            // The host reads no choices for a pane with no agent, so the card offers no pick again.
            title = "\(new) did not start"
            sign = "✗"
            says = move
                ? "\(record.name) runs no agent now. The conversation is kept."
                : "\(record.name) runs no agent now. The conversation and the task record are kept."
            inputLine = "No agent runs"
            buttons = [Button(act: .restart, title: "Start \(old) again"), terminal]
        } else if record.back {
            title = "\(new) did not start on \(record.to.account)"
            sign = "✗"
            says = "It went back to \(record.from.account)."
            inputLine = nil
            buttons = [retry, terminal]
        } else {
            title = "\(new) did not start"
            sign = "✗"
            says = "\(old) runs as before."
            inputLine = nil
            buttons = [retry, terminal]
        }
    }

    /// The line in the chat when the new agent is up: `Claude Code · work → Codex · work · 14:02`.
    public static func arrival(_ record: HandoffRecord, at: Date, zone: TimeZone = .current) -> String {
        let from = HandoffWords.title(record.from.agent, record.from.account)
        let to = HandoffWords.title(record.to.agent, record.to.account)
        return "\(from) → \(to) · \(IslandLook.clock(at, zone: zone))"
    }
}

/// The card before the limit: the running account's week ends before it resets. It shows once
/// for each week: "Not now" keeps the card's `hides`, and the card is nil until the week resets.
/// The forecast is no key: the host rounds it to the hour, and at 100% it is the reading's time.
public struct LimitCardModel: Equatable, Sendable {
    /// The button that opens the sheet.
    public static let otherChoices = "Other choices"
    /// The button that hides the card until the week resets.
    public static let notNow = "Not now"

    /// When the account runs out.
    public let out: Date
    /// What "Not now" keeps: the week's reset; the forecast for a week with no reset.
    public let hides: Date
    /// `!`.
    public let sign: String
    /// `work runs out Thu ~16:00`.
    public let title: String
    /// `The week on work is at 84%. personal has 89% left and keeps this conversation.`
    public let detail: String
    /// The choice with the most room that keeps the conversation; nil with none.
    public let most: ChatDestination?
    /// `Continue on personal`; nil with no such choice: the card offers `Other choices` only.
    public let button: String?

    /// `hidden`: the `hides` of the card the person hid with "Not now". Nil when the running
    /// account has no `out`, and when its week is the hidden one.
    public init?(_ destinations: ChatDestinations, hidden: Date? = nil, now: Date, zone: TimeZone = .current) {
        guard let running = destinations.now, let week = HandoffWords.week(running.meters), let out = week.out,
              (week.resets ?? out) != hidden else { return nil }
        let most = destinations.choices.first { $0.most && $0.no.isEmpty }
        var detail = "The week on \(running.account) is at \(Int(week.percent.rounded()))%."
        if let most {
            if let room = HandoffWords.week(most.meters) {
                detail += " \(most.account) has \(max(100 - Int(room.percent.rounded()), 0))% left and keeps this conversation."
            } else {
                detail += " \(most.account) keeps this conversation."
            }
        }
        self.out = out
        hides = week.resets ?? out
        sign = "!"
        title = "\(running.account) runs out \(IslandLook.when(out, now: now, zone: zone, approx: true))"
        self.detail = detail
        self.most = most
        button = most.map { "Continue on \($0.account)" }
    }
}
