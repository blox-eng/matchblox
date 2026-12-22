import XCTest
import MatchbloxKit

/// The pinned parts of the chat: the agent's todo list as it stands, and its newest Progress line.
@MainActor
final class ChatPinnedTests: XCTestCase {
    private func todo(_ id: String, _ items: String, task: String? = nil, call: String? = nil) -> ChatEntry {
        var extra = ["items": items, "name": "TodoWrite"]
        if let task { extra["task"] = task }
        if let call { extra["call"] = call }
        return ChatEntry(id: id, at: "0:\(id)", kind: "todo", text: "", extra: extra, segment: 0)
    }

    private func result(_ id: String, _ text: String, call: String) -> ChatEntry {
        ChatEntry(id: id, at: "0:\(id)", kind: "result", text: text, extra: ["call": call], segment: 0)
    }

    private func reply(_ id: String, _ text: String, progress: String? = nil) -> ChatEntry {
        ChatEntry(id: id, at: "0:\(id)", kind: "assistant", text: text, extra: progress.map { ["progress": $0] } ?? [:], segment: 0)
    }

    /// TodoWrite and Codex's update_plan write the whole list: the newest one is the list.
    func testTheNewestWholeListIsTheList() {
        let entries = [
            todo("a#0", #"[{"text":"Read the code","state":"in_progress"},{"text":"Fix it","state":"pending"}]"#),
            reply("b#0", "Reading."),
            todo("c#0", #"[{"text":"Read the code","state":"completed"},{"text":"Fix it","state":"in_progress"},{"text":"Ship","state":"pending"}]"#),
        ]
        let list = ChatTodo.current(entries)
        XCTAssertEqual(list?.items.map(\.text), ["Read the code", "Fix it", "Ship"])
        XCTAssertEqual(list?.items.map(\.state), [.done, .working, .pending])
        XCTAssertEqual(list?.summary, "1 of 3 done")
        XCTAssertEqual(list?.current?.text, "Fix it")
    }

    /// An item keeps its identity from one whole list to the next, so its tick animates in
    /// place; the same words twice are two items.
    func testAnItemKeepsItsIdentityAcrossLists() {
        let first = ChatTodo.current([todo("a#0", #"[{"text":"Fix it","state":"pending"},{"text":"Fix it","state":"pending"}]"#)])
        let second = ChatTodo.current([
            todo("b#0", #"[{"text":"Read","state":"completed"},{"text":"Fix it","state":"completed"},{"text":"Fix it","state":"pending"}]"#),
        ])
        XCTAssertEqual(Set(first?.items.map(\.id) ?? []).count, 2)
        XCTAssertEqual(Array(second?.items.map(\.id).suffix(2) ?? []), first?.items.map(\.id))
    }

    /// Claude Code's task tools: a create adds one item, whose number comes in its result
    /// ("Task #1 created"); an update names that number.
    func testTheTaskToolsBuildTheListByTheirResults() {
        let entries = [
            todo("t1#0", #"[{"text":"Write the tests","state":"pending"}]"#, task: "create", call: "t1"),
            result("r1#0", "Task #1 created successfully: Write the tests", call: "t1"),
            todo("t2#0", #"[{"text":"Fix the sign","state":"pending"}]"#, task: "create", call: "t2"),
            result("r2#0", "Task #2 created successfully: Fix the sign", call: "t2"),
            todo("t3#0", #"[{"text":"Drop the flag","state":"pending"}]"#, task: "create", call: "t3"),
            result("r3#0", "Task #3 created successfully: Drop the flag", call: "t3"),
            todo("u1#0", #"[{"id":"1","state":"completed"}]"#, task: "update", call: "u1"),
            todo("u2#0", #"[{"id":"2","text":"Fix the sign in parse","state":"in_progress"}]"#, task: "update", call: "u2"),
            todo("u3#0", #"[{"id":"3","state":"deleted"}]"#, task: "update", call: "u3"),
        ]
        let list = ChatTodo.current(entries)
        XCTAssertEqual(list?.items.map(\.text), ["Write the tests", "Fix the sign in parse"])
        XCTAssertEqual(list?.items.map(\.state), [.done, .working])
        XCTAssertEqual(list?.items.map(\.id), ["t1", "t2"], "an item is known by its call, before and after its result")
        XCTAssertEqual(list?.summary, "1 of 2 done")
    }

    /// An update of a task whose create has no result, or of a task this window never made,
    /// changes nothing; an update with no state keeps the item's.
    func testAnUpdateOfAnUnknownTaskChangesNothing() {
        let entries = [
            todo("t1#0", #"[{"text":"Write the tests","state":"pending"}]"#, task: "create", call: "t1"),
            todo("t2#0", #"[{"text":"Fix the sign","state":"pending"}]"#, task: "create", call: "t2"),
            result("r2#0", "Task #2 created successfully: Fix the sign", call: "t2"),
            todo("u1#0", #"[{"id":"1","state":"completed"}]"#, task: "update", call: "u1"),
            todo("u9#0", #"[{"id":"9","state":"completed"}]"#, task: "update", call: "u9"),
            todo("u2#0", #"[{"id":"2","text":"Fix the sign in parse","state":""}]"#, task: "update", call: "u2"),
        ]
        let list = ChatTodo.current(entries)
        XCTAssertEqual(list?.items.map(\.text), ["Write the tests", "Fix the sign in parse"])
        XCTAssertEqual(list?.items.map(\.state), [.pending, .pending])
    }

    /// A whole list after the task tools takes their place.
    func testAWholeListReplacesTheTasks() {
        let entries = [
            todo("t1#0", #"[{"text":"Write the tests","state":"pending"}]"#, task: "create", call: "t1"),
            result("r1#0", "Task #1 created successfully: Write the tests", call: "t1"),
            todo("w#0", #"[{"text":"Ship","state":"pending"}]"#),
            todo("u1#0", #"[{"id":"1","state":"completed"}]"#, task: "update", call: "u1"),
        ]
        XCTAssertEqual(ChatTodo.current(entries)?.items.map(\.text), ["Ship"])
        XCTAssertEqual(ChatTodo.current(entries)?.items.map(\.state), [.pending])
    }

    /// No todo entry, an emptied list, or items that do not read give no card.
    func testNoListGivesNoCard() {
        XCTAssertNil(ChatTodo.current([]))
        XCTAssertNil(ChatTodo.current([reply("a#0", "Hello.")]))
        XCTAssertNil(ChatTodo.current([todo("a#0", #"[{"text":"Fix it","state":"pending"}]"#), todo("b#0", "[]")]))
        XCTAssertNil(ChatTodo.current([todo("a#0", "not json")]))
    }

    /// The newest reply that ends on a Progress line is the bar: its fraction and its step.
    func testTheNewestProgressLineIsTheBar() {
        let entries = [
            reply("a#0", "Started.\nProgress [█░░░░] Read the code", progress: #"{"done":1,"total":5,"step":"Read the code"}"#),
            reply("b#0", "Tests pass.\nProgress [███░░] Write the docs", progress: #"{"done":3,"total":5,"step":"Write the docs"}"#),
            reply("c#0", "One more thing."),
        ]
        let bar = ChatProgress.latest(entries)
        XCTAssertEqual(bar, ChatProgress(done: 3, total: 5, step: "Write the docs"))
        XCTAssertEqual(bar?.fraction ?? 0, 0.6, accuracy: 0.0001)
        XCTAssertEqual(bar?.count, "3 of 5")
    }

    /// A line with no step has none; a bar that does not read is passed over for an older one.
    func testAProgressLineWithNoStepOrThatDoesNotRead() {
        XCTAssertEqual(ChatProgress.latest([reply("a#0", "Progress [░░░░]", progress: #"{"done":0,"total":4}"#)]),
                       ChatProgress(done: 0, total: 4))
        XCTAssertEqual(ChatProgress.latest([reply("a#0", "", progress: #"{"done":2,"total":2,"step":"  "}"#)])?.step, nil)
        let entries = [
            reply("a#0", "", progress: #"{"done":1,"total":2,"step":"Ship"}"#),
            reply("b#0", "", progress: #"{"done":3,"total":2}"#),
            reply("c#0", "", progress: #"{"done":0,"total":0}"#),
            reply("d#0", "", progress: "{"),
        ]
        XCTAssertEqual(ChatProgress.latest(entries), ChatProgress(done: 1, total: 2, step: "Ship"))
        XCTAssertNil(ChatProgress.latest([reply("a#0", "No bar here.")]))
    }

    /// The feed pins what its window holds, and changes as the stream brings more.
    func testTheFeedPinsTheNewestListAndBar() {
        let feed = ChatFeed(n: 40, link: ChatLink(send: { _ in }, older: { _, _, _ in }))
        XCTAssertNil(feed.todo)
        XCTAssertNil(feed.progress)
        feed.receive(ChatEntries(stream: "s1", entries: [
            todo("a#0", #"[{"text":"Fix it","state":"in_progress"},{"text":"Ship","state":"pending"}]"#),
            reply("b#0", "Fixing.\nProgress [█░] Fix it", progress: #"{"done":1,"total":2,"step":"Fix it"}"#),
        ]))
        XCTAssertEqual(feed.todo?.summary, "0 of 2 done")
        XCTAssertEqual(feed.progress?.step, "Fix it")
        feed.receive(ChatEntries(stream: "s1", entries: [
            todo("c#0", #"[{"text":"Fix it","state":"completed"},{"text":"Ship","state":"in_progress"}]"#),
            reply("d#0", "Fixed.\nProgress [██] Ship", progress: #"{"done":2,"total":2,"step":"Ship"}"#),
        ]))
        XCTAssertEqual(feed.todo?.summary, "1 of 2 done")
        XCTAssertEqual(feed.progress?.fraction, 1)
    }

    /// The demo's agent works through its list: each tick finishes one item, starts the next,
    /// and fills the bar.
    func testTheDemosListTicksOffWithItsBar() {
        var chat = ChatDemo()
        XCTAssertNil(chat.todo)
        XCTAssertNil(chat.progress)
        chat.startTodo()
        XCTAssertEqual(chat.todo?.summary, "0 of \(ChatDemo.todoSteps.count) done")
        XCTAssertEqual(chat.todo?.current?.text, ChatDemo.todoSteps[0])
        XCTAssertEqual(chat.progress, ChatProgress(done: 0, total: ChatDemo.todoSteps.count, step: ChatDemo.todoSteps[0]))
        XCTAssertTrue(chat.tickTodo())
        XCTAssertEqual(chat.todo?.summary, "1 of \(ChatDemo.todoSteps.count) done")
        XCTAssertEqual(chat.todo?.current?.text, ChatDemo.todoSteps[1])
        XCTAssertEqual(chat.progress?.done, 1)
        while chat.tickTodo() {}
        XCTAssertEqual(chat.todo?.done, ChatDemo.todoSteps.count)
        XCTAssertNil(chat.todo?.current)
        XCTAssertEqual(chat.progress?.fraction, 1)
        XCTAssertNil(chat.progress?.step)
        XCTAssertFalse(chat.tickTodo(), "a finished list has nothing to tick")
    }

    /// The demo's plan goes into the chat as its own entry, before the card that asks to approve it.
    func testTheDemosPlanIsInTheChatBeforeItsCard() {
        var chat = ChatDemo()
        let plan = ChatDemo.prompts.first { $0.kind == "plan" }!
        chat.ask(plan)
        XCTAssertEqual(chat.entries.last, .plan(plan.plan))
        XCTAssertEqual(chat.prompt, plan)
    }
}
