/// Each agent as a person sees it: its maker's mark and its name. Cursor is Grok Build since
/// 2026-11-30; its ids stay `cursor` (the command table) and `cursor-agent` (a session), so data
/// from before still reads.
public enum AgentMark {
    /// The asset of the agent's mark, a one-colour vector the theme tints; nil for an agent with
    /// none.
    public static func asset(_ agent: String) -> String? {
        switch agent {
        case "claude": "agent-claude"
        case "codex": "agent-codex"
        case "opencode": "agent-opencode"
        case "cursor", "cursor-agent": "agent-grok"
        default: nil
        }
    }

    /// The agent's name; nil for an agent the app does not know.
    public static func name(_ agent: String) -> String? {
        switch agent {
        case "claude": "Claude Code"
        case "codex": "Codex"
        case "opencode": "OpenCode"
        case "cursor", "cursor-agent": "Grok Build"
        default: nil
        }
    }
}
