import MatchbloxKit
import SwiftUI
import WidgetKit

// The Sessions face (owner, 2026-12-05): two things only. One dot per session in the desk's
// order, and one match lying down for the 5 h limit. The expanded island and the lock screen
// add who needs the owner next, with its machine; the Smart Stack and CarPlay add one line.

struct SessionsLock: View {
    let m: IslandModel
    init(_ m: IslandModel) { self.m = m }

    var body: some View {
        let shown = IslandLook.dotsShown(m.state, max: IslandLook.wideDots)
        VStack(alignment: .leading, spacing: 10) {
            HStack(alignment: .center, spacing: 12) {
                DotRows(dots: shown.dots, more: shown.more, size: 9)
                Spacer(minLength: 8)
                LimitMatchView(match: IslandLook.limitMatch(m.state), thickness: 6)
                    .frame(width: 120, height: 26)
            }
            ForEach(Array(IslandLook.lockLines(m.state, names: m.names).enumerated()), id: \.offset) { _, line in
                LineView(line: line, stacked: false)
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 14)
    }
}

struct SessionsExpanded: View {
    let m: IslandModel
    init(_ m: IslandModel) { self.m = m }

    var body: some View {
        let shown = IslandLook.dotsShown(m.state, max: IslandLook.wideDots)
        let line = IslandLook.next(m.state, names: m.names)
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .center, spacing: 12) {
                DotRows(dots: shown.dots, more: shown.more, size: 9)
                Spacer(minLength: 8)
                LimitMatchView(match: IslandLook.limitMatch(m.state), thickness: 5)
                    .frame(width: 96, height: 22)
            }
            HStack(alignment: .center) {
                LineView(line: line, stacked: true, size: 14)
                Spacer(minLength: 10)
                if let title = line.button, let link = m.link { IslandButton(title: title, link: link) }
            }
        }
        .padding(.horizontal, 6)
    }
}

/// The Watch Smart Stack and CarPlay: the dots, the match and one line; no buttons.
struct SessionsSmall: View {
    let m: IslandModel
    init(_ m: IslandModel) { self.m = m }

    var body: some View {
        let shown = IslandLook.dotsShown(m.state, max: IslandLook.dotsPerRow)
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .center, spacing: 8) {
                DotRows(dots: shown.dots, more: shown.more, size: 7, perRow: 6)
                Spacer(minLength: 4)
                LimitMatchView(match: IslandLook.limitMatch(m.state), thickness: 4)
                    .frame(width: 60, height: 18)
            }
            LineView(line: IslandLook.smallLine(m.state, names: m.names), stacked: false, size: 13)
        }
        .padding(10)
    }
}

/// The dots in two rows beside the camera, the first nearest it; `+N` on the outer side.
/// With no session, the host mark.
struct SessionsCompactLeading: View {
    let m: IslandModel
    init(_ m: IslandModel) { self.m = m }

    var body: some View {
        let shown = IslandLook.dotsShown(m.state, max: IslandLook.compactDots)
        if shown.dots.isEmpty {
            Text("▰").font(IslandFont.mono).foregroundStyle(Tokens.accent)
        } else {
            HStack(spacing: 4) {
                if let more = IslandLook.moreText(shown.more) {
                    Text(more).font(IslandFont.compact).foregroundStyle(Tokens.muted).lineLimit(1)
                }
                CompactDots(dots: shown.dots)
            }
        }
    }
}

/// `╿ N` while anything waits, else `✦ N` while work runs, else the time a limit lets go.
struct SessionsCompactTrailing: View {
    let m: IslandModel
    init(_ m: IslandModel) { self.m = m }

    var body: some View {
        if let beside = IslandLook.beside(m.state) {
            Text(beside.text)
                .font(IslandFont.compact)
                .foregroundStyle(colour(beside))
                .lineLimit(1)
        }
    }

    private func colour(_ b: IslandLook.Beside) -> Color {
        switch b {
        case .waits: Tokens.accent
        case .works: Tokens.flameAmber
        case .back: Tokens.night
        }
    }
}

/// One dot: the first wait, else the first session; grey with none.
struct SessionsMinimal: View {
    let m: IslandModel
    init(_ m: IslandModel) { self.m = m }

    var body: some View {
        DotView(dot: IslandLook.dotsShown(m.state, max: 1).dots.first ?? .idle, size: 9)
    }
}

// MARK: pieces

extension IslandLook.Dot {
    var colour: Color {
        switch self {
        case .waits: Color(hex: 0xE2603D)
        case .works: Color(hex: 0xFFD58A)
        case .idle: Color(hex: 0x6D665B)
        case .done: Color(hex: 0x2E2A25)
        case .out: Tokens.night
        }
    }

    var glows: Bool { self == .waits || self == .works }
}

struct DotView: View {
    let dot: IslandLook.Dot
    let size: CGFloat

    var body: some View {
        Circle()
            .fill(dot.colour)
            .overlay {
                if dot == .done { Circle().strokeBorder(Tokens.muted.opacity(0.35), lineWidth: 1) }
            }
            .frame(width: size, height: size)
            .shadow(color: dot.glows ? dot.colour.opacity(0.7) : .clear, radius: dot.glows ? size * 0.5 : 0)
    }
}

/// The compact island's dots: 6 pt, 4 pt apart, two a column from the camera outward.
struct CompactDots: View {
    let dots: [IslandLook.Dot]
    static let size: CGFloat = 6
    static let gap: CGFloat = 4

    var body: some View {
        let columns = (dots.count + 1) / 2
        let pitch = Self.size + Self.gap
        ZStack(alignment: .topLeading) {
            ForEach(Array(dots.enumerated()), id: \.offset) { i, dot in
                let slot = IslandLook.compactSlot(i)
                DotView(dot: dot, size: Self.size)
                    .offset(x: CGFloat(columns - 1 - slot.column) * pitch, y: CGFloat(slot.row) * pitch)
            }
        }
        .frame(width: CGFloat(columns) * pitch - Self.gap, height: 2 * Self.size + Self.gap, alignment: .topLeading)
    }
}

/// The dots in reading order, a row of `perRow` at a time, then `+N`.
struct DotRows: View {
    let dots: [IslandLook.Dot]
    let more: Int
    let size: CGFloat
    var perRow = IslandLook.dotsPerRow

    var body: some View {
        let gap = size * 0.45
        HStack(alignment: .bottom, spacing: gap * 1.5) {
            VStack(alignment: .leading, spacing: gap) {
                ForEach(Array(IslandLook.dotRows(dots, perRow: perRow).enumerated()), id: \.offset) { _, row in
                    HStack(spacing: gap) {
                        ForEach(Array(row.enumerated()), id: \.offset) { _, dot in DotView(dot: dot, size: size) }
                    }
                }
            }
            if let more = IslandLook.moreText(more) {
                Text(more).font(IslandFont.monoSmall).foregroundStyle(Tokens.muted).lineLimit(1)
            }
        }
    }
}

/// The match lying down for the 5 h limit, in the tray match's colours: its wood is what is left
/// of the window and burns from the right, where the head sits. The head burns with a small flame
/// while any agent works, is a red head not struck when all is quiet, and is blue on grey wood
/// when a limit stopped the agents.
struct LimitMatchView: View {
    let match: IslandLook.LimitMatch
    let thickness: CGFloat

    var body: some View {
        GeometryReader { geo in
            let th = thickness
            let headW = th * 2.1
            let y = geo.size.height * 0.68
            let x0 = th * 0.3
            // Room on the right for the head and its flame at a full window.
            let full = max(0, geo.size.width - x0 - headW - th)
            let head = x0 + full * CGFloat(min(max(match.left, 0), 1))
            ZStack(alignment: .topLeading) {
                Path(roundedRect: CGRect(x: x0, y: y - th / 2, width: head - x0 + headW * 0.4, height: th), cornerRadius: th * 0.25)
                    .fill(match.head == .stopped ? IslandLook.Dot.idle.colour : Tokens.markStick)
                if match.head == .lit {
                    // The charred end and its ember, before the burning head.
                    let start = max(x0, head - th * 2)
                    Path(roundedRect: CGRect(x: start, y: y - th * 0.39, width: head - start + headW * 0.4, height: th * 0.78), cornerRadius: th * 0.2)
                        .fill(LinearGradient(colors: [Tokens.markLeft.opacity(0), Tokens.matchEmber], startPoint: .leading, endPoint: .trailing))
                }
                Path(ellipseIn: CGRect(x: head, y: y - th * 0.78, width: headW, height: th * 1.56))
                    .fill(headColour)
                if match.head == .lit {
                    FlameView(x: head + headW * 0.5, y: y - th * 0.4, size: th * 2.4, glow: 0.28)
                }
            }
        }
    }

    private var headColour: Color {
        switch match.head {
        case .lit: Tokens.markRight
        case .unlit: Tokens.matchHead
        case .stopped: Tokens.night
        }
    }
}

/// A session and its machine, then what it asks, muted: below it on the expanded island, beside
/// it elsewhere. Or one line that says the state of all of them.
struct LineView: View {
    let line: IslandLook.Line
    let stacked: Bool
    var size: CGFloat = 15

    var body: some View {
        if stacked {
            VStack(alignment: .leading, spacing: 2) {
                head
                if let detail = line.detail { muted(detail) }
            }
        } else {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                head
                if let detail = line.detail { muted(detail) }
            }
        }
    }

    private var head: some View {
        HStack(alignment: .firstTextBaseline, spacing: 6) {
            Text(line.name)
                .font(.system(size: size, weight: .semibold))
                .foregroundStyle(Tokens.fg)
                .lineLimit(1)
            if let machine = line.machine { MachineTag(name: machine, size: size - 4) }
        }
        .layoutPriority(1)
    }

    private func muted(_ text: String) -> some View {
        Text(text)
            .font(.system(size: size - 2))
            .foregroundStyle(Tokens.muted)
            .lineLimit(1)
            .truncationMode(.tail)
    }
}

/// The machine a session runs on, when it is not the desk's own.
struct MachineTag: View {
    let name: String
    let size: CGFloat

    var body: some View {
        Text(name)
            .font(.system(size: size, weight: .medium, design: .monospaced))
            .foregroundStyle(Tokens.muted)
            .lineLimit(1)
            .padding(.horizontal, 5)
            .padding(.vertical, 1)
            .overlay(RoundedRectangle(cornerRadius: 4).strokeBorder(Tokens.hair, lineWidth: 1))
    }
}

/// `Answer` or `Open`: a link to the top session, in the accent.
struct IslandButton: View {
    let title: String
    let link: URL

    var body: some View {
        Link(destination: link) {
            Text(title)
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(Tokens.bg)
                .padding(.horizontal, 14)
                .padding(.vertical, 8)
                .background(Tokens.accent, in: RoundedRectangle(cornerRadius: 14))
        }
    }
}
