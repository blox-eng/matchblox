import MatchbloxKit
import SwiftUI

/// The words a row shows.
enum RowText {
    /// The agent's mark, its maker's, in the row's colour; a dot for an agent with none.
    static func mark(_ agent: String) -> Text {
        guard let asset = AgentMark.asset(agent) else { return Text("●") }
        return Text(Image(asset))
    }

    static func source(_ s: PhoneSession) -> String {
        [s.repo, s.host].filter { !$0.isEmpty }.joined(separator: " · ").uppercased()
    }

    /// What a session that asks wants: its question; else `Asks you to approve a tool` for a
    /// permission; else the last line it said.
    static func askLine(_ s: PhoneSession) -> String {
        if let q = s.ask?.questions.first?.question, !q.isEmpty { return q }
        if s.permits { return "Asks you to approve a tool" }
        return s.said.last ?? s.word
    }

    /// The question it asks, else the last line it said.
    static func line(_ s: PhoneSession) -> String {
        if s.headless { return "Runs without a pane" }
        if s.asks { return askLine(s) }
        if let q = s.ask?.questions.first?.question, !q.isEmpty { return q }
        if let until = s.heldUntil { return "Held until \(until.formatted(date: .omitted, time: .shortened))" }
        return s.said.last ?? s.word
    }

    /// `build-box · 4 min`.
    static func place(_ s: PhoneSession, now: Date) -> String {
        [s.host, age(s.statusAt, now: now)].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    /// `Waits for your review · 3 files · +40 −2`, and `· drops 2 commits` for a rewrite.
    static func review(_ card: ReviewCard) -> String {
        let state = card.state == "pushed-unreviewed" ? "Pushed with no review" : "Waits for your review"
        let files = card.files == 1 ? "1 file" : "\(card.files) files"
        let drops = card.drops == 0 ? "" : card.drops == 1 ? " · drops 1 commit" : " · drops \(card.drops) commits"
        return "\(state) · \(files) · +\(card.added) −\(card.removed)" + drops
    }

    /// `5h 42% · week 18%`.
    static func limits(_ meters: [PhoneMeter]) -> String {
        meters.map { meter in
            let window = meter.window == "wk" ? "week" : meter.window
            return "\(window) \(Int(meter.percent.rounded()))%"
        }.joined(separator: " · ")
    }

    /// `4 min ago`, or `just now`.
    static func ago(_ at: Date, now: Date) -> String {
        let age = age(at, now: now)
        return age == "now" ? "just now" : age + " ago"
    }

    /// `≋ hearth · step 1 of 3 · 2`: a chain block's head line.
    static func chainHead(_ c: PhoneChain) -> String {
        let step = c.steps > 0 ? " · step \(c.step) of \(c.steps)" : ""
        return "≋ \(c.name)\(step) · \(c.count)"
    }

    /// `≋ hearth`: the chain of a row drawn outside its block (a held or a lone member).
    static func chainTag(_ s: PhoneSession) -> String? {
        guard !s.inBlock, !s.chainID.isEmpty, let name = s.chain, !name.isEmpty else { return nil }
        return "≋ " + name
    }

    /// `Held until 23:30 · below`, or `Held · below`: a held member's muted line in its chain.
    static func heldLine(until: Date?) -> String {
        guard let until else { return "Held · below" }
        return "Held until \(until.formatted(date: .omitted, time: .shortened)) · below"
    }

    /// `3 quiet`, `1 ended`.
    static func fold(_ kind: Fold, count: Int) -> String {
        "\(count) \(kind.rawValue)"
    }

    static func age(_ at: Date?, now: Date) -> String {
        guard let at else { return "" }
        let minutes = Int(now.timeIntervalSince(at) / 60)
        switch minutes {
        case ..<1: return "now"
        case ..<60: return "\(minutes) min"
        case ..<1440: return "\(minutes / 60) h"
        default: return "\(minutes / 1440) d"
        }
    }
}
