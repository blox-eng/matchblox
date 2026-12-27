import MatchbloxKit
import SwiftUI
import WidgetKit

/// Session state leads. The next request and account usage follow it.
struct SessionsLock: View {
    let m: IslandModel
    init(_ m: IslandModel) { self.m = m }

    var body: some View {
        FitsUnder(limit: IslandLook.lockHeight) {
            face(lean: false)
            face(lean: true)
        }
    }

    private func face(lean: Bool) -> some View {
        VStack(alignment: .leading, spacing: 7) {
            SessionDots(state: m.state, small: false, rows: lean ? 1 : 2)
            SessionSummary(state: m.state, small: false)
            if let line = IslandLook.lockLines(m.state, names: m.names).first,
               !m.state.needs.isEmpty || IslandLook.stopped(m.state) || m.state.wait > 0 {
                LineView(line: line, stacked: false)
            }
            AccountFooter(m: m, small: false, oneRow: lean)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
    }
}

struct SessionsExpanded: View {
    let m: IslandModel
    init(_ m: IslandModel) { self.m = m }

    var body: some View {
        FitsUnder(limit: IslandLook.expandedHeight) {
            face(lean: false)
            face(lean: true)
        }
    }

    private func face(lean: Bool) -> some View {
        let line = IslandLook.next(m.state, names: m.names)
        let row = IslandLook.accountRow(m.state)
        return VStack(alignment: .leading, spacing: 8) {
            SessionDots(state: m.state, small: false, rows: lean ? 1 : 2)
            if lean {
                AccountGrid(accounts: row.accounts, more: row.more, names: m.names,
                            columns: IslandLook.lockAccountColumns, showWindow: false)
            } else {
                AccountGrid(accounts: Array(m.state.accounts.prefix(2)),
                            more: m.state.moreAccounts + max(0, m.state.accounts.count - 2), names: m.names, columns: 2)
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

/// The Watch Smart Stack and CarPlay: session dots and every account's percentage. What does
/// not fit the screen goes in this order: the second rows, then the accounts.
struct SessionsSmall: View {
    let m: IslandModel
    init(_ m: IslandModel) { self.m = m }

    var body: some View {
        FitsUnder(limit: IslandLook.smallHeight) {
            VStack(alignment: .leading, spacing: 4) {
                SessionDots(state: m.state, small: true)
                SessionSummary(state: m.state, small: true)
                AccountFooter(m: m, small: true)
            }
            .padding(8)
            lean(accounts: true)
            lean(accounts: false)
        }
    }

    private func lean(accounts: Bool) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            SessionDots(state: m.state, small: true, rows: 1)
            SessionSummary(state: m.state, small: true, oneLine: true)
            if accounts { AccountFooter(m: m, small: true, oneRow: true) }
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 5)
    }
}

struct SessionSummary: View {
    let state: IslandState
    let small: Bool
    var oneLine = false

    var body: some View {
        let summary = IslandLook.sessionSummary(state)
        let headline = Text(summary.headline).font(.system(size: small ? 13 : 15, weight: .semibold))
            .foregroundStyle(Tokens.fg)
        let detail = Text(summary.detail).font(.system(size: small ? 11 : 13))
            .foregroundStyle(Tokens.muted)
        if small && !oneLine {
            VStack(alignment: .leading, spacing: 1) {
                headline
                if !summary.detail.isEmpty { detail.lineLimit(1).minimumScaleFactor(0.8) }
            }
        } else {
            HStack {
                headline.layoutPriority(1)
                Spacer(minLength: 4)
                detail.lineLimit(1).minimumScaleFactor(0.8)
            }
        }
    }
}

struct AccountFooter: View {
    let m: IslandModel
    let small: Bool
    var oneRow = false

    var body: some View {
        if oneRow {
            let columns = small ? IslandLook.smallAccountColumns : IslandLook.lockAccountColumns
            let row = IslandLook.accountRow(m.state, columns: columns)
            AccountGrid(accounts: row.accounts, more: row.more, names: m.names,
                        columns: columns, size: small ? 10 : 11, showWindow: false)
        } else if !m.state.accounts.isEmpty || m.state.moreAccounts > 0 {
            Rectangle().fill(Tokens.hair).frame(height: 1)
            AccountGrid(accounts: m.state.accounts, more: m.state.moreAccounts, names: m.names,
                        columns: small ? (m.state.accounts.count > 4 ? 3 : 2) : IslandLook.lockAccountColumns,
                        size: small ? 10 : 11, showWindow: false)
        }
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

struct SessionDots: View {
    let state: IslandState
    let small: Bool
    var rows = 2

    private var size: CGFloat { CGFloat(IslandLook.dotMetrics(small: small).size) }
    private var gap: CGFloat { CGFloat(IslandLook.dotMetrics(small: small).gap) }

    var body: some View {
        let shown = IslandLook.dotsShown(state, max: IslandLook.glanceDots)
        ViewThatFits(in: .horizontal) {
            if shown.more == 0 {
                row(shown.dots).fixedSize()
            }
            GeometryReader { geo in
                let dots = IslandLook.dotRows(state, width: Double(geo.size.width), small: small, rows: rows)
                VStack(alignment: .leading, spacing: gap) {
                    row(dots.first, more: rows == 1 ? dots.more : 0)
                    if rows > 1 { row(dots.second, more: dots.more) }
                }
            }
            .frame(height: rows > 1 ? size + gap + 15 : 15) // 15: a `+N`
        }
        .accessibilityHidden(true)
    }

    private func row(_ dots: [IslandLook.Dot], more: Int = 0) -> some View {
        HStack(spacing: gap) {
            ForEach(Array(dots.enumerated()), id: \.offset) { _, dot in
                DotView(dot: dot, size: size)
            }
            if let label = IslandLook.moreText(more) {
                Text(label).font(IslandFont.monoSmall).foregroundStyle(Tokens.muted).fixedSize()
            }
        }
    }
}

/// A compact usage grid. One cell per account keeps separate plans visible even
/// when they use the same provider.
struct AccountGrid: View {
    let accounts: [AccountUse]
    let more: Int
    let names: IslandNames
    let columns: Int
    var size: CGFloat = 11
    var allWindows = false
    var showWindow = true

    var body: some View {
        if !accounts.isEmpty || more > 0 {
            LazyVGrid(columns: Array(repeating: GridItem(.flexible(), spacing: 4, alignment: .leading), count: columns), spacing: 4) {
                ForEach(Array(accounts.enumerated()), id: \.offset) { index, account in
                    let windows = allWindows ? account.windows : IslandLook.glanceWindow(account).map { [$0] } ?? []
                    if !windows.isEmpty {
                        HStack(alignment: .top, spacing: 3) {
                            HStack(alignment: .top, spacing: 0) {
                                AccountMark(agent: names.accountAgent(account.n), size: size)
                                if let number = names.accountOrdinal(at: index, in: accounts) {
                                    Text(String(number)).font(.system(size: 8)).foregroundStyle(Tokens.muted)
                                }
                            }
                            VStack(alignment: .leading, spacing: 1) {
                                ForEach(Array(windows.enumerated()), id: \.offset) { _, window in
                                    let pct = window.spent ? 100 : min(max(window.pct, 0), 100)
                                    let label = "\(window.name) \(pct)%"
                                    Text(showWindow ? label : "\(pct)%")
                                        .foregroundStyle(showWindow && pct >= 90 ? IslandLook.Dot.waits.colour : (showWindow ? Tokens.fg : Tokens.muted))
                                        .lineLimit(1)
                                        .minimumScaleFactor(0.75)
                                        .accessibilityLabel(label)
                                }
                            }
                        }
                        .accessibilityElement(children: .combine)
                    }
                }
                if let label = IslandLook.moreText(more) {
                    Text(label).foregroundStyle(Tokens.muted)
                        .accessibilityLabel("\(more) more accounts")
                }
            }
            .font(.system(size: size, weight: .medium, design: .monospaced))
            .layoutPriority(1)
        }
    }
}

struct AccountMark: View {
    let agent: String?
    let size: CGFloat

    var body: some View {
        let mark = agent.flatMap(AgentMark.asset)
        Group {
            if let mark {
                Image(mark).renderingMode(.template).resizable().scaledToFit()
            } else {
                Image(systemName: "gauge").resizable().scaledToFit()
            }
        }
        .foregroundStyle(Tokens.fg)
        .frame(width: size, height: size)
        .accessibilityLabel(agent.flatMap(AgentMark.name) ?? "Account limit")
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
