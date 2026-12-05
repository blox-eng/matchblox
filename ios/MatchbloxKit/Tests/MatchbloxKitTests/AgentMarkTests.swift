import XCTest
import MatchbloxKit

/// Each agent shows its maker's mark and its name; Cursor shows as Grok Build, under its old ids.
final class AgentMarkTests: XCTestCase {
    func testEachAgentHasItsOwnMark() {
        let marks = ["claude", "codex", "opencode", "cursor"].map(AgentMark.asset)
        XCTAssertEqual(marks, ["agent-claude", "agent-codex", "agent-opencode", "agent-grok"])
        XCTAssertEqual(Set(marks.compactMap { $0 }).count, 4)
        XCTAssertNil(AgentMark.asset(""))
        XCTAssertNil(AgentMark.asset("aider"))
    }

    func testCursorShowsAsGrokBuildUnderItsOldIds() {
        XCTAssertEqual(AgentMark.name("cursor"), "Grok Build")
        XCTAssertEqual(AgentMark.name("cursor-agent"), "Grok Build")
        XCTAssertEqual(AgentMark.asset("cursor-agent"), "agent-grok")
        XCTAssertEqual(KeyCatalog.agentNames["cursor"], "Grok Build")
        XCTAssertFalse(KeyCatalog.agentNames.values.contains("Cursor"))
    }

    func testTheCommandTableNamesAgentsAsTheMarksDo() {
        for (agent, name) in KeyCatalog.agentNames {
            XCTAssertEqual(AgentMark.name(agent), name, agent)
            XCTAssertNotNil(AgentMark.asset(agent), agent)
        }
    }
}
