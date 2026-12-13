import Foundation

/// One line of Pocket's list, as the desk's rows lay out in a group.
public enum ListLine: Equatable, Sendable {
    /// A session drawn on its own: a card, a line, or a row tagged with its chain.
    case row(PhoneSession)
    /// A chain block's head line: its name, step and count. `head` is the chain's head row, its
    /// stoker's agent, when the desk lists one: a tap on the line opens it.
    case chainHead(PhoneChain, head: PhoneSession?)
    /// A member drawn in its block: `├`, or `└` when it is the block's last line.
    case member(PhoneSession, last: Bool)
    /// A held member of the chain above, muted: it is listed in HELD.
    case heldLine(PhoneSession, last: Bool)
    /// A closed group of quiet rows: one line that opens on a tap.
    case fold(kind: Fold, count: Int)
}

/// The two folds of QUIET: sessions that rest, and sessions whose turn ended.
public enum Fold: String, Sendable {
    case quiet, ended
}

public enum ListLines {
    /// The lines of one group. `rows` are the group's rows in the desk's order; `chains` are
    /// the desk's blocks; `held` are the desk's HELD rows, so a block or a lone member can draw
    /// the muted line of a member that sits in HELD. `open` names the folds that are open.
    public static func lines(group: String, rows: [PhoneSession], chains: [PhoneChain],
                             held: [PhoneSession], open: Set<Fold>) -> [ListLine] {
        guard group == "QUIET" else { return laid(rows, chains: chains, held: held) }
        let ended = rows.filter { $0.dot == "d" && !$0.inBlock }
        let quiet = rows.filter { !($0.dot == "d" && !$0.inBlock) }
        var out: [ListLine] = []
        for (kind, part) in [(Fold.quiet, quiet), (.ended, ended)] where !part.isEmpty {
            out.append(.fold(kind: kind, count: part.count))
            if open.contains(kind) { out += laid(part, chains: chains, held: held) }
        }
        return out
    }

    private struct ChainKey: Hashable {
        let host, id: String
    }

    private static func laid(_ rows: [PhoneSession], chains: [PhoneChain], held: [PhoneSession]) -> [ListLine] {
        var out: [ListLine] = []
        var drawn = Set<ChainKey>()
        for row in rows {
            let key = ChainKey(host: row.host, id: row.chainID)
            if row.inBlock, let chain = chains.first(where: { $0.host == row.host && $0.id == row.chainID }) {
                guard drawn.insert(key).inserted else { continue }
                let block = rows.filter { $0.inBlock && $0.host == row.host && $0.chainID == row.chainID }
                let members = block.filter { !$0.head }
                let off = heldOf(key, held, besides: rows)
                out.append(.chainHead(chain, head: block.first { $0.head }))
                for (i, m) in members.enumerated() {
                    out.append(.member(m, last: off.isEmpty && i == members.count - 1))
                }
                out += heldLines(off)
            } else {
                out.append(.row(row))
                if !row.chainID.isEmpty, !row.head, row.group != "HELD", drawn.insert(key).inserted {
                    out += heldLines(heldOf(key, held, besides: rows))
                }
            }
        }
        return out
    }

    /// The HELD rows of chain `key`, but none drawn in this group already.
    private static func heldOf(_ key: ChainKey, _ held: [PhoneSession], besides rows: [PhoneSession]) -> [PhoneSession] {
        held.filter { h in
            h.host == key.host && h.chainID == key.id && !h.inBlock
                && !rows.contains { $0.linkKey == h.linkKey }
        }
    }

    private static func heldLines(_ held: [PhoneSession]) -> [ListLine] {
        held.enumerated().map { i, h in .heldLine(h, last: i == held.count - 1) }
    }
}
