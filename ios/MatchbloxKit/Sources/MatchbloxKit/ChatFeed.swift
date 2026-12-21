import Foundation
import Observation

/// What a chat feed asks of its host: send a line to the agent, and ask for an older page.
public struct ChatLink: Sendable {
    public var send: @Sendable (String) async throws -> Void
    public var older: @Sendable (_ stream: String, _ before: String, _ n: Int) async -> Void

    public init(
        send: @escaping @Sendable (String) async throws -> Void,
        older: @escaping @Sendable (_ stream: String, _ before: String, _ n: Int) async -> Void
    ) {
        self.send = send
        self.older = older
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
    }

    static let openWait: TimeInterval = 5
    static let confirmWait: TimeInterval = 60
    static let openFailed = "Can't open this chat. Open the terminal."
    static let notSent = "Not sent. Tap to retry."
    static let notConfirmed = "Not in the chat yet. Tap to retry."

    public private(set) var entries: [ChatEntry] = []
    public private(set) var sending: [Sending] = []
    public private(set) var more: Bool = false
    public private(set) var state: State = .loading
    /// The entry that was first before the last older page went in: the view keeps it in place.
    public private(set) var anchor: String? = nil
    /// The snapshot says the agent works, or a message sent from here waits for its turn to end.
    public var working: Bool { busy || waiting }

    private var busy: Bool = false
    private var waiting: Bool = false
    /// The snapshot said busy since the last send: a not-busy one now means the turn ended.
    private var sawBusy: Bool = false
    /// A window came: later frames add to it.
    private var hasWindow: Bool = false
    private var stream: String = ""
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
            hasWindow = true
        } else {
            entries = Self.unique(entries + frame.entries)
        }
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

    /// Shows the message at once as `.sending`, then sends it.
    @discardableResult
    public func send(_ text: String) -> Task<Void, Never> {
        let bubble = Sending(id: UUID(), text: text, at: now(), phase: .sending)
        sending.append(bubble)
        waiting = true
        sawBusy = false
        return deliver(bubble.id)
    }

    /// Sends a failed or unconfirmed message again.
    @discardableResult
    public func retry(_ id: UUID) -> Task<Void, Never> {
        if let i = sending.firstIndex(where: { $0.id == id }) {
            sending[i].phase = .sending
            sending[i].at = now()
            waiting = true
            sawBusy = false
        }
        return deliver(id)
    }

    /// Asks for the page before the first entry, when the host has older ones.
    public func older() async {
        guard more, !stream.isEmpty, let first = entries.first else { return }
        await link.older(stream, first.at, n)
    }

    /// Moves the waits on: an open with no frame fails, a send the transcript lacks says so.
    public func tick() {
        let at = now()
        if state == .loading, at.timeIntervalSince(opened) >= Self.openWait {
            state = .failed(Self.openFailed)
        }
        var lapsed = false
        for i in sending.indices where sending[i].phase == .sending && at.timeIntervalSince(sending[i].at) >= Self.confirmWait {
            sending[i].phase = .unconfirmed(Self.notConfirmed)
            lapsed = true
        }
        if lapsed || sawBusy { settle() }
    }

    /// Forgets every entry and message.
    public func close() {
        entries = []
        sending = []
        anchor = nil
        waiting = false
    }

    private func deliver(_ id: UUID) -> Task<Void, Never> {
        Task {
            guard let text = sending.first(where: { $0.id == id })?.text else { return }
            do {
                try await link.send(text)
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

    /// A new user entry with a message's words, inside a minute of its send, takes its place.
    private func confirm(_ users: [ChatEntry]) {
        let at = now()
        for entry in users {
            let words = entry.text.trimmingCharacters(in: .whitespacesAndNewlines)
            if let i = sending.firstIndex(where: {
                $0.text.trimmingCharacters(in: .whitespacesAndNewlines) == words && at.timeIntervalSince($0.at) <= Self.confirmWait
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
