import Foundation

/// The agent's todo list as it stands: the newest whole list (Claude Code's TodoWrite, Codex's
/// update_plan), or the items Claude Code's task tools made and changed since.
public struct ChatTodo: Equatable, Sendable {
    public struct Item: Identifiable, Equatable, Sendable {
        public enum State: Equatable, Sendable {
            case pending, working, done
        }

        /// Stays the same while the item changes: its words in a whole list, its call for a task.
        public let id: String
        public var text: String
        public var state: State

        public init(id: String, text: String, state: State) {
            self.id = id
            self.text = text
            self.state = state
        }
    }

    public var items: [Item]

    public init(items: [Item]) {
        self.items = items
    }

    public var done: Int { items.filter { $0.state == .done }.count }
    /// The folded card's words: "3 of 7 done".
    public var summary: String { "\(done) of \(items.count) done" }
    /// The item the agent works on now.
    public var current: Item? { items.first { $0.state == .working } }

    /// The list that the window's todo entries leave, nil when they leave none.
    public static func current(_ entries: [ChatEntry]) -> ChatTodo? {
        var numbers: [String: String] = [:]
        for entry in entries where entry.kind == "result" {
            if let call = entry.extra["call"], let number = taskNumber(entry.text) { numbers[call] = number }
        }
        var items: [Item] = []
        /// A task's number, as its update names it, to its item's id.
        var tasks: [String: String] = [:]
        for entry in entries where entry.kind == "todo" {
            let listed = wire(entry.extra["items"])
            let call = entry.extra["call"] ?? entry.id
            switch entry.extra["task"] {
            case "create":
                for (index, item) in listed.enumerated() {
                    let id = index == 0 ? call : "\(call)#\(index)"
                    items.append(Item(id: id, text: item.text ?? "", state: state(item.state) ?? .pending))
                    if index == 0, let number = numbers[call] { tasks[number] = id }
                }
            case "update":
                for item in listed {
                    guard let number = item.id, let id = tasks[number],
                          let at = items.firstIndex(where: { $0.id == id }) else { continue }
                    if item.state == "deleted" {
                        items.remove(at: at)
                        continue
                    }
                    if let next = state(item.state) { items[at].state = next }
                    if let text = item.text, !text.isEmpty { items[at].text = text }
                }
            default:
                var seen: [String: Int] = [:]
                items = listed.map { item in
                    let text = item.text ?? ""
                    let repeats = seen[text, default: 0]
                    seen[text] = repeats + 1
                    return Item(id: repeats == 0 ? text : "\(text)#\(repeats)", text: text, state: state(item.state) ?? .pending)
                }
                tasks = [:]
            }
        }
        return items.isEmpty ? nil : ChatTodo(items: items)
    }

    /// `chat.todoItem`: Extra["items"]'s JSON.
    private struct Wire: Decodable {
        var id: String?
        var text: String?
        var state: String?
    }

    private static func wire(_ json: String?) -> [Wire] {
        guard let json else { return [] }
        return (try? JSONDecoder().decode([Wire].self, from: Data(json.utf8))) ?? []
    }

    /// The agent's word for an item's state; nil for none, or a word this app does not know.
    private static func state(_ word: String?) -> Item.State? {
        switch word ?? "" {
        case "pending": .pending
        case "in_progress": .working
        case "completed": .done
        default: nil
        }
    }

    /// The task's number in a create's result, "Task #1 created successfully: …".
    private static func taskNumber(_ text: String) -> String? {
        guard let mark = text.range(of: "Task #") else { return nil }
        let rest = text[mark.upperBound...]
        let digits = rest.prefix(while: { $0.isASCII && $0.isNumber })
        guard !digits.isEmpty, rest.dropFirst(digits.count).hasPrefix(" created") else { return nil }
        return String(digits)
    }
}

/// The newest Progress line matchblox asks each reply to end on, "Progress [███░░] the step", as
/// its decoder gives it: `Extra["progress"]`, `{"done":3,"total":5,"step":"…"}`.
public struct ChatProgress: Equatable, Sendable {
    public var done: Int
    public var total: Int
    public var step: String?

    public init(done: Int, total: Int, step: String? = nil) {
        self.done = done
        self.total = total
        self.step = step
    }

    /// Nil for a bar that does not read: no total, or more done than its total.
    public init?(json: String) {
        guard let bar = try? JSONDecoder().decode(Wire.self, from: Data(json.utf8)),
              bar.total > 0, bar.done >= 0, bar.done <= bar.total else { return nil }
        let step = bar.step?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        self.init(done: bar.done, total: bar.total, step: step.isEmpty ? nil : step)
    }

    public var fraction: Double { Double(done) / Double(max(total, 1)) }
    /// "3 of 5".
    public var count: String { "\(done) of \(total)" }

    /// The newest entry's bar that reads, nil when none does.
    public static func latest(_ entries: [ChatEntry]) -> ChatProgress? {
        for entry in entries.reversed() {
            if let json = entry.extra["progress"], let bar = ChatProgress(json: json) { return bar }
        }
        return nil
    }

    private struct Wire: Decodable {
        var done: Int
        var total: Int
        var step: String?
    }
}
