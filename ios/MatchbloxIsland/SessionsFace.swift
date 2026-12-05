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
                LimitMatchView(state: m.state, thickness: 6)
                    .frame(width: 140, height: 36)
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
                LimitMatchView(state: m.state, thickness: 5)
                    .frame(width: 112, height: 30)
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
                LimitMatchView(state: m.state, thickness: 4)
                    .frame(width: 68, height: 24)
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

/// The match lying down for the 5 h limit, drawn as the old match (`MatchView`): the burnt
/// head on the left, the charred wood up to the front, and the fresh wood after it, as long as
/// the window has left. While any agent works the front burns with the old flame; while
/// something waits and none works the ember smoulders under smoke; when all is quiet a fresh
/// stick waits, its red head ready to strike; when a limit stopped the agents the stick is grey
/// and its head cold blue. In the app the flame flickers and the smoke rises; a Live Activity
/// draws the still frame and the system cross-fades between them; Reduce Motion stills it.
struct LimitMatchView: View {
    let state: IslandState
    let thickness: CGFloat
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        let burn = IslandLook.limitBurn(state)
        let front = 1 - IslandLook.limitMatch(state).left
        switch burn {
        case .flame, .smoulders:
            let match = IslandLook.Match(state: burn == .flame ? .burns : .waits, front: front)
            let smokes = IslandLook.limitSmokes(state)
            TimelineView(.animation(minimumInterval: 1.0 / 24, paused: IslandLook.limitMotion(burn, reduceMotion: reduceMotion) == .still)) { tick in
                MatchView(match: match, thickness: thickness, smokes: smokes,
                          phase: IslandLook.limitMotion(burn, reduceMotion: reduceMotion) == .still ? nil : tick.date.timeIntervalSinceReferenceDate)
            }
        case .unlit, .cold:
            GeometryReader { geo in
                let g = MatchGeometry(size: geo.size, th: thickness, front: front)
                let cold = burn == .cold
                ZStack(alignment: .topLeading) {
                    if g.front < g.end {
                        g.stick(from: g.front).fill(cold ? IslandLook.Dot.idle.colour : Tokens.markStick)
                    }
                    Path(ellipseIn: CGRect(x: g.front - g.headW * 0.6, y: g.y - thickness * 0.78, width: g.headW, height: thickness * 1.56))
                        .fill(cold ? Tokens.night : Tokens.matchHead)
                }
            }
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
