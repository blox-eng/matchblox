import MatchbloxKit
import SwiftUI
import WidgetKit

// The Sessions face (owner, 2026-12-05; approach B, 2026-12-10): two things only. One dot per
// session in the desk's order, red and yellow glowing, one line across the full width (#701); and one named bar
// per subscription for its 5 h limit. The expanded island and the lock screen add who needs the
// owner next, with its machine; the Smart Stack and CarPlay add one line.

struct SessionsLock: View {
    let m: IslandModel
    init(_ m: IslandModel) { self.m = m }

    var body: some View {
        let shown = IslandLook.dotsShown(m.state, max: IslandLook.glanceDots)
        let bars = IslandLook.limitBars(m.state)
        VStack(alignment: .leading, spacing: 10) {
            DotLine(dots: shown.dots, more: shown.more, size: 9)
            LimitBars(bars: bars, more: 0, names: m.names, now: m.now, perLine: IslandLook.barsExpanded)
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
        let shown = IslandLook.dotsShown(m.state, max: IslandLook.glanceDots)
        let bars = IslandLook.barsShown(m.state, max: IslandLook.barsExpanded)
        let line = IslandLook.next(m.state, names: m.names)
        VStack(alignment: .leading, spacing: 8) {
            DotLine(dots: shown.dots, more: shown.more, size: 9)
            LimitBars(bars: bars.bars, more: bars.more, names: m.names, now: m.now, perLine: IslandLook.barsExpanded)
            HStack(alignment: .center) {
                LineView(line: line, stacked: true, size: 14)
                Spacer(minLength: 10)
                if let title = line.button, let link = m.link { IslandButton(title: title, link: link) }
            }
        }
        .padding(.horizontal, 6)
    }
}

/// The Watch Smart Stack and CarPlay: the dots, one bar and one line; no buttons.
struct SessionsSmall: View {
    let m: IslandModel
    init(_ m: IslandModel) { self.m = m }

    var body: some View {
        let shown = IslandLook.dotsShown(m.state, max: IslandLook.glanceDots)
        let bars = IslandLook.barsShown(m.state, max: IslandLook.barsSmall)
        VStack(alignment: .leading, spacing: 6) {
            DotLine(dots: shown.dots, more: shown.more, size: 7)
            LimitBars(bars: bars.bars, more: bars.more, names: m.names, now: m.now, perLine: 1, size: 11)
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

/// One line of dots, edge to edge: the ones that fit the width, then `+N` (#701).
struct DotLine: View {
    let dots: [IslandLook.Dot]
    let more: Int
    let size: CGFloat

    var body: some View {
        let gap = size * 0.45
        GeometryReader { geo in
            let n = IslandLook.lineFit(count: dots.count, left: more, width: Double(geo.size.width),
                                       size: Double(size), gap: Double(gap), charWidth: 7.2)
            HStack(spacing: gap) {
                ForEach(Array(dots.prefix(n).enumerated()), id: \.offset) { _, dot in DotView(dot: dot, size: size) }
                if let more = IslandLook.moreText(more + dots.count - n) {
                    Text(more).font(IslandFont.monoSmall).foregroundStyle(Tokens.muted).lineLimit(1).fixedSize()
                }
            }
            .frame(maxHeight: .infinity, alignment: .leading)
        }
        .frame(height: max(size, 14))
    }
}

/// One bar per subscription for its 5 h window: `work 72% · 17:40` over a 3 pt bar of the share
/// used, red from 90 %; `perLine` side by side, then `+N` muted. No bars draw nothing.
struct LimitBars: View {
    let bars: [IslandLook.LimitBar]
    let more: Int
    let names: IslandNames
    let now: Date
    let perLine: Int
    var size: CGFloat = 12

    var body: some View {
        if !bars.isEmpty {
            VStack(alignment: .leading, spacing: 6) {
                ForEach(Array(stride(from: 0, to: bars.count, by: perLine)), id: \.self) { start in
                    HStack(alignment: .bottom, spacing: 12) {
                        ForEach(bars[start..<min(start + perLine, bars.count)], id: \.account) { bar in
                            BarView(bar: bar, text: IslandLook.barText(bar, names: names, now: now), size: size)
                        }
                        if start + perLine >= bars.count, let more = IslandLook.moreText(more) {
                            Text(more).font(IslandFont.monoSmall).foregroundStyle(Tokens.muted).lineLimit(1)
                        }
                    }
                }
            }
        }
    }
}

/// One subscription's bar: its line, then the track filled to the share used.
struct BarView: View {
    let bar: IslandLook.LimitBar
    let text: String
    let size: CGFloat

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(text)
                .font(.system(size: size, weight: .medium, design: .monospaced))
                .foregroundStyle(bar.hot ? IslandLook.Dot.waits.colour : Tokens.muted)
                .lineLimit(1)
            GeometryReader { geo in
                ZStack(alignment: .leading) {
                    Capsule().fill(Tokens.hair)
                    Capsule()
                        .fill(bar.hot ? IslandLook.Dot.waits.colour : Tokens.muted)
                        .frame(width: geo.size.width * CGFloat(bar.pct) / 100)
                }
            }
            .frame(height: 3)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(text)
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
