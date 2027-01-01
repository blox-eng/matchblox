import MatchbloxKit
import SwiftUI

/// Pocket's home: one list, the desk's own, with a chip per machine, the chosen machine's
/// limits, and the desk's groups in its order. A tap answers a row that asks and opens any
/// other; a long press always opens the session.
struct NeedsYouView: View {
    @Bindable var model: NeedsYouModel
    /// A computer's console, from the line of a computer too old for the list: nil unless
    /// `Raw console` is on.
    let onConsole: ((Host) -> Void)?
    /// One session's pane. With the sheet up, the app closes it first (`NeedsYouModel.opening`).
    let onSession: (SessionTarget) -> Void
    /// ⚙: Pocket's settings, pairing and the raw console.
    let onSettings: () -> Void

    @AppStorage(StokerDock.visibilityKey) private var showStoker = false
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    /// The review over home.
    @State private var review: NeedsYouModel.Review?
    /// The chat a review opens, once its cover is gone.
    @State private var chat: SessionTarget?
    /// One line at the bottom for a moment, such as a head with no pane.
    @State private var notice: String?
    /// `Held · Undo` at the bottom for 5 s after a hold or a snooze.
    @State private var undo: Undo?
    /// The row a Snooze or Kill dialog asks about.
    @State private var asks = RowAsks()
    /// The search field stands where the limits do.
    @State private var searches = false
    @State private var query = ""
    @FocusState private var typing: Bool

    struct Undo: Equatable {
        let line: String
        let row: NeedsYouModel.Row
    }

    var body: some View {
        VStack(spacing: 0) {
            topBar
            if searches { searchField } else { limits }
            Rectangle()
                .fill(Theme.hair)
                .frame(height: 1)
            list
                .overlay { loadingDots }
                .animation(.easeOut(duration: 0.35), value: model.loading)
                .safeAreaInset(edge: .bottom, spacing: 0) {
                    if showStoker, !searches { StokerDock(model: model) }
                }
        }
        .background(Theme.bg.ignoresSafeArea())
        .overlay(alignment: .top) { bannerView }
        .overlay(alignment: .bottom) { noticeView }
        .overlay(alignment: .bottom) { undoView }
        #if DEBUG
        .overlay(alignment: .bottomLeading) { demoActs }
        #endif
        .animation(move, value: model.banner?.id)
        .animation(move, value: notice)
        .animation(move, value: undo)
        // A refusal or any other line replaces Undo for good: it never comes back after it.
        .onChange(of: notice) { _, now in
            if now != nil { undo = nil }
        }
        .sensoryFeedback(.selection, trigger: model.chip)
        .sensoryFeedback(.impact(weight: .light), trigger: model.sheet?.id) { _, new in new != nil }
        .sensoryFeedback(.impact(weight: .heavy), trigger: model.sends)
        .sensoryFeedback(.impact(weight: .light), trigger: model.rowActs)
        .sensoryFeedback(.impact(weight: .heavy), trigger: model.banner?.id) { _, new in new != nil }
        .sheet(item: $model.sheet, onDismiss: {
            guard let target = model.opening else { return }
            model.opening = nil
            onSession(target)
        }) { row in
            AnswerSheet(row: row, model: model) { open(row) }
        }
        .fullScreenCover(item: $review, onDismiss: {
            guard let target = chat else { return }
            chat = nil
            onSession(target)
        }) { review in
            reviewEntry(review)
        }
    }

    // MARK: Top

    /// The machine chips, then `All`, and ⚙.
    private var topBar: some View {
        HStack(spacing: 0) {
            ScrollView(.horizontal) {
                HStack(spacing: 8) {
                    ForEach(model.machines) { machine in
                        chip(machine.label, reach: machine.reachable, id: "chip-\(machine.label)", to: .machine(machine.source))
                    }
                    chip("All", reach: nil, id: "chip-all", to: .all)
                }
                .padding(.leading, 16)
                .padding(.trailing, 8)
            }
            .scrollIndicators(.hidden)
            Button { searches ? endSearch() : startSearch() } label: {
                Image(systemName: "magnifyingglass")
                    .font(.body)
                    .foregroundStyle(searches ? Theme.accent : Theme.muted)
                    .frame(minWidth: 44, minHeight: 44)
                    .contentShape(Rectangle())
            }
            .keyboardShortcut("f")
            .accessibilityLabel("Search sessions")
            .accessibilityAddTraits(searches ? .isSelected : [])
            .accessibilityIdentifier("search")
            Button(action: onSettings) {
                Image(systemName: "gearshape")
                    .font(.body)
                    .foregroundStyle(Theme.muted)
                    .frame(minWidth: 44, minHeight: 44)
                    .contentShape(Rectangle())
            }
            .accessibilityLabel("Settings")
            .accessibilityIdentifier("settings")
            .padding(.trailing, 8)
        }
        .padding(.top, 4)
    }

    /// A chip: a machine with its reach dot, or `All`. The chosen one stands out.
    private func chip(_ name: String, reach: Bool?, id: String, to chip: NeedsYouModel.Pick) -> some View {
        let on = model.chip == chip
        return Button {
            withAnimation(move) { model.chip = chip }
        } label: {
            HStack(spacing: 6) {
                if let reach {
                    Circle()
                        .fill(reach ? Theme.accent : Theme.faint)
                        .frame(width: 7, height: 7)
                }
                Text(name)
                    .font(.subheadline)
                    .lineLimit(1)
            }
            .foregroundStyle(on ? Theme.fg : Theme.muted)
            .padding(.horizontal, 12)
            .frame(minHeight: 32)
            .background(on ? Theme.wash : Color.clear, in: Capsule())
            .overlay(Capsule().strokeBorder(on ? Theme.accent.opacity(0.6) : Theme.hair, lineWidth: 1))
            .frame(minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(name)
        .accessibilityValue(reach.map { $0 ? "reachable" : "not reachable" } ?? "")
        .accessibilityHint(reach == nil ? "Shows every machine" : "Shows only \(name)")
        .accessibilityAddTraits(on ? .isSelected : [])
        .accessibilityIdentifier(id)
    }

    /// The chosen machine's limits, or under `All` the paired machine's. The line keeps its
    /// height with none, so the list does not jump between chips.
    private var limits: some View {
        let line = RowText.limits(model.meters)
        return Text(line.isEmpty ? " " : line)
            .font(.footnote.monospacedDigit())
            .foregroundStyle(Theme.muted)
            .lineLimit(1)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, 16)
            .padding(.bottom, 8)
            .accessibilityLabel(line.isEmpty ? "" : "Limits: " + line)
            .accessibilityHidden(line.isEmpty)
            .accessibilityIdentifier("limits")
    }

    // MARK: Search

    private var searchField: some View {
        HStack(spacing: 12) {
            TextField("Name, repo, agent or #PR", text: $query)
                .focused($typing)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .submitLabel(.search)
                .foregroundStyle(Theme.fg)
                .padding(.horizontal, 12)
                .frame(minHeight: 44)
                .background(Theme.wash, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                .accessibilityLabel("Search sessions")
                .accessibilityIdentifier("search-field")
            Button("Cancel", action: endSearch)
                .foregroundStyle(Theme.accent)
                .frame(minHeight: 44)
                .accessibilityIdentifier("search-cancel")
        }
        .padding(.horizontal, 16)
        .padding(.bottom, 8)
        .onAppear { typing = true }
    }

    private var asked: String { query.trimmingCharacters(in: .whitespaces) }

    private func startSearch() {
        withAnimation(move) { searches = true }
    }

    private func endSearch() {
        typing = false
        query = ""
        withAnimation(move) { searches = false }
    }

    /// No row matches. Under one machine's chip, the way on is every machine.
    @ViewBuilder private var noMatch: some View {
        let machine = model.machines.first { model.chip == .machine($0.source) }
        VStack(alignment: .leading, spacing: 4) {
            Text("No session matches “\(asked)”" + (machine.map { " on \($0.label)" } ?? ""))
                .foregroundStyle(Theme.muted)
                .accessibilityIdentifier("no-match")
            if machine != nil {
                Button("Search every machine") { withAnimation(move) { model.chip = .all } }
                    .buttonStyle(.plain)
                    .foregroundStyle(Theme.accent)
                    .frame(minHeight: 44)
                    .accessibilityIdentifier("search-all")
            }
        }
        .plainRow()
    }

    // MARK: The list

    /// The island's dots while the first list comes; the list fades in once they took its states.
    @ViewBuilder private var loadingDots: some View {
        switch model.loading {
        case .waiting where !model.links.isEmpty:
            LoadingDots(line: model.reachLines.first ?? "Loading sessions…", arrived: nil)
                .transition(.opacity)
                .allowsHitTesting(false)
        case .arrived(let dots):
            LoadingDots(line: LoadingDots.counts(dots), arrived: dots)
                .transition(.opacity)
                .allowsHitTesting(false)
        case .waiting, .done:
            EmptyView()
        }
    }

    /// A section with the lines home draws of it: all of them, or those the search finds.
    private struct Drawn: Identifiable {
        let section: NeedsYouModel.Section
        let lines: [NeedsYouModel.Shown]

        var id: String { section.id }
    }

    private var list: some View {
        let sections = model.sections
        let groups = asked.isEmpty
            ? sections.map { Drawn(section: $0, lines: model.shown($0)) }
            : sections.map { Drawn(section: $0, lines: model.found($0, query: asked)) }.filter { !$0.lines.isEmpty }
        return List {
            notices
            ForEach(groups) { group in
                Section {
                    // No drag in Pocket: a hold opens the session (the owner, 2026-12-13: drag on
                    // the Mac only). The order the Mac sets shows here too.
                    ForEach(group.lines) { shown in
                        lineView(shown)
                    }
                } header: {
                    if !group.section.name.isEmpty {
                        header(group.section.name, count: asked.isEmpty ? group.section.count : group.lines.count)
                    }
                }
            }
            let listed = model.links.contains { $0.state != nil }
            if groups.isEmpty, !asked.isEmpty, listed { noMatch }
            if sections.isEmpty, asked.isEmpty, model.reachLines.isEmpty, model.unreachable.isEmpty, listed {
                Text("No sessions")
                    .foregroundStyle(Theme.muted)
                    .plainRow()
                    .accessibilityIdentifier("empty")
            }
        }
        .listStyle(.plain)
        .scrollContentBackground(.hidden)
        .scrollDismissesKeyboard(.immediately)
        .background(Theme.bg)
        .environment(\.defaultMinListRowHeight, 44)
        // A finger on the list holds its rows in place; they slide to the desk's order 5 s
        // after it lifts. The scroll phase hears the finger without taking a touch from the
        // swipe buttons, and without the session that opens over the list.
        .onScrollPhaseChange { _, phase in model.pointer(over: phase != .idle) }
        .animation(.snappy, value: model.holdReleases)
        .animation(.snappy, value: model.openFolds)
        .refreshable { await model.refresh() }
        .rowAskDialogs(asks, model: model, onResult: swiped)
    }

    /// A group's dot, name and count. An empty group is never sent, so it draws nothing.
    private func header(_ name: String, count: Int) -> some View {
        HStack(spacing: 8) {
            if let dot = IslandLook.dot(ofGroup: name) {
                DotView(dot: dot, size: 8)
                    .accessibilityHidden(true)
            }
            Text(name)
                .font(.caption.weight(.semibold))
                .tracking(0.8)
                .foregroundStyle(Theme.muted)
            Text("\(count)")
                .font(.caption.monospacedDigit())
                .foregroundStyle(Theme.faint)
            Spacer(minLength: 0)
        }
        .padding(.top, 14)
        .padding(.bottom, 4)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Theme.bg)
        .listRowInsets(EdgeInsets(top: 0, leading: 16, bottom: 0, trailing: 16))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("\(name), \(count)")
        .accessibilityAddTraits(.isHeader)
        .accessibilityIdentifier("group-\(name)")
    }

    /// A session: its name and machine, and what it says or asks. Its words are drawn again only
    /// when they change: a state or a clock tick that leaves them as they were must not lay the
    /// row out again while a swipe holds it open, or it twitches up and down. The tap, the hold,
    /// VoiceOver's acts and the swipes sit on the list row itself, outside the words, as when
    /// the swipes worked on a phone (0.9.13): inside the words, a swipe went nowhere on a phone.
    /// One drawn line: a session, a chain's head, a held member's muted line, a fold, a review.
    @ViewBuilder private func lineView(_ shown: NeedsYouModel.Shown) -> some View {
        switch shown {
        case .review(let review):
            reviewRow(review)
        case .ready(let review):
            reviewRow(review, quiet: true)
        case .line(let link, .row(let s)):
            rowView(NeedsYouModel.Row(link: link, session: s))
        case .line(let link, .member(let s, let last)):
            rowView(NeedsYouModel.Row(link: link, session: s), branch: last ? "└" : "├")
        case .line(let link, .chainHead(let c, let head?)):
            // The head row is the block's head: its line names the chain, and it opens, swipes
            // and holds as the stoker's row always has.
            rowView(NeedsYouModel.Row(link: link, session: head), chain: c)
        case .line(_, .chainHead(let c, nil)):
            Text(RowText.chainHead(c))
                .font(.footnote.weight(.semibold))
                .foregroundStyle(Theme.muted)
                .lineLimit(1)
                .frame(maxWidth: .infinity, alignment: .leading)
                .plainRow()
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(RowText.chainHead(c))
                .accessibilityIdentifier("chain-\(c.host)-\(c.id)")
        case .line(_, .heldLine(let s, let last)):
            HStack(spacing: 10) {
                Text(last ? "└" : "├").foregroundStyle(Theme.faint)
                Text("\(s.name) · \(RowText.heldLine(until: s.heldUntil))")
                    .foregroundStyle(Theme.faint)
                    .lineLimit(1)
            }
            .font(.footnote)
            .plainRow()
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("held-line-\(s.name)")
        case .line(let link, .fold(let kind, let count)):
            Button { model.toggle(kind, link: link) } label: {
                HStack(spacing: 8) {
                    Image(systemName: model.isOpen(kind, link: link) ? "chevron.down" : "chevron.right")
                        .font(.caption2)
                    Text(RowText.fold(kind, count: count))
                    Spacer(minLength: 0)
                }
                .foregroundStyle(Theme.muted)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .plainRow()
            .accessibilityValue(model.isOpen(kind, link: link) ? "open" : "closed")
            .accessibilityIdentifier("fold-\(kind.rawValue)")
        }
    }

    private func rowView(_ row: NeedsYouModel.Row, branch: String = "", chain: PhoneChain? = nil) -> some View {
        let s = row.session
        let line = RowText.spoken(s)
        return SessionRow(row: row, place: RowText.place(s, now: model.now), away: model.away(row), branch: branch,
                          chain: chain)
            .equatable()
            .contentShape(Rectangle())
            .onTapGesture { tap(row) }
            .onLongPressGesture(minimumDuration: 0.5) { open(row) }
            .plainRow()
            .accessibilityElement(children: .ignore)
            .accessibilityLabel("\(chain.map(RowText.chainHead) ?? s.name), \(s.host), \(line)")
            .accessibilityHint(s.headless ? "Runs without a pane" : (s.asks ? "Opens the answer" : "Opens the session"))
            .accessibilityAddTraits(.isButton)
            .accessibilityAction { tap(row) }
            .accessibilityAction(named: "Open session") { open(row) }
            .accessibilityIdentifier("row-\(s.host)-\(s.name)")
            .rowSwipes(row, model: model, asks: asks, onResult: swiped)
    }

    private func swiped(_ result: SwipeResult) {
        switch result {
        case .undo(let line, let row): undo = Undo(line: line, row: row)
        case .refused(let why): notice = why
        }
    }

    /// A change that waits for the owner's review, or a branch ready for review drawn quietly:
    /// no accent, muted words. A tap opens the review.
    private func reviewRow(_ review: NeedsYouModel.Review, quiet: Bool = false) -> some View {
        let card = review.card
        let line = card.line
        return HStack(alignment: .firstTextBaseline, spacing: 10) {
            Text("±")
                .font(.footnote)
                .foregroundStyle(quiet ? Theme.faint : Theme.accent)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 3) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(card.name)
                        .foregroundStyle(quiet ? Theme.muted : Theme.fg)
                        .lineLimit(1)
                    Spacer(minLength: 8)
                    Text(card.branch)
                        .font(.caption)
                        .foregroundStyle(Theme.faint)
                        .lineLimit(1)
                }
                Text(line)
                    .font(.subheadline)
                    .foregroundStyle(Theme.muted)
                    .lineLimit(1)
            }
        }
        .padding(.vertical, 6)
        .contentShape(Rectangle())
        .onTapGesture { self.review = review }
        .plainRow()
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("\(card.name), \(line)")
        .accessibilityHint("Opens the review")
        .accessibilityAddTraits(.isButton)
        .accessibilityAction { self.review = review }
        .accessibilityIdentifier(quiet ? "ready-\(card.name)-\(card.branch)" : "review-\(card.name)")
    }

    @ViewBuilder
    private func reviewEntry(_ review: NeedsYouModel.Review) -> some View {
        if let found = model.reviewHost(review) {
            ReviewEntry(
                review: review.card,
                host: found.core,
                onChat: { id in
                    chat = SessionTarget(host: found.host, id: id, name: review.card.name)
                    self.review = nil
                },
                onClose: { self.review = nil }
            )
        } else {
            Theme.bg
                .ignoresSafeArea()
                .onAppear { self.review = nil }
        }
    }

    /// A desk too old for the list, a machine the desk cannot reach, a computer that needs an
    /// update, a feed that stopped, a computer not reached yet: one line each, over the list.
    @ViewBuilder
    private var notices: some View {
        ForEach(model.outdatedDesks, id: \.self) { desk in
            Text("Update matchblox on \(desk) to see every machine")
                .foregroundStyle(Theme.warn)
                .plainRow()
        }
        ForEach(model.unreachable) { machine in
            VStack(alignment: .leading, spacing: 2) {
                Text("\(machine.name): not reachable — \(machine.via) tries again")
                    .foregroundStyle(Theme.muted)
                if model.chip == .machine(machine.source), !machine.why.isEmpty {
                    Text(machine.why)
                        .font(.footnote)
                        .foregroundStyle(Theme.faint)
                }
            }
            .plainRow()
        }
        ForEach(model.links.filter { !model.pairing.hidden.contains(.own($0.id)) }) { link in
            if case .outdated(let outdated) = link.phase {
                let line = Text(Opening.fallbackLine(host: link.label, update: outdated))
                    .foregroundStyle(Theme.warn)
                    .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                Group {
                    if let onConsole {
                        Button { onConsole(link.host) } label: { line.contentShape(Rectangle()) }
                            .accessibilityHint("Opens the console of \(link.label)")
                    } else {
                        line
                    }
                }
                .plainRow()
            }
        }
        ForEach(model.problems, id: \.self) { problem in
            HStack(spacing: 12) {
                Text(problem)
                    .foregroundStyle(Theme.neg)
                Button("Try again") { model.retry(problem) }
                    .buttonStyle(.plain)
                    .foregroundStyle(Theme.accent)
                    .frame(minHeight: 44)
            }
            .plainRow()
        }
        ForEach(model.reachLines, id: \.self) { line in
            Text(line)
                .foregroundStyle(Theme.muted)
                .plainRow()
        }
    }

    // MARK: Overlays

    @ViewBuilder
    private var bannerView: some View {
        if let row = model.banner {
            Button { model.sheet = row } label: {
                HStack(alignment: .firstTextBaseline, spacing: 10) {
                    RowText.mark(row.session.agent)
                        .foregroundStyle(Theme.accent)
                        .accessibilityHidden(true)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(row.session.name)
                            .font(.headline)
                            .foregroundStyle(Theme.fg)
                        Text(RowText.line(row.session))
                            .font(.subheadline)
                            .foregroundStyle(Theme.muted)
                            .lineLimit(2)
                    }
                    Spacer(minLength: 8)
                    Text(row.session.host)
                        .font(.caption)
                        .foregroundStyle(Theme.faint)
                }
                .padding(14)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Theme.wash, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
                .overlay(RoundedRectangle(cornerRadius: 16, style: .continuous).strokeBorder(Theme.hair, lineWidth: 1))
            }
            .buttonStyle(.plain)
            .padding(.horizontal, 12)
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(.isButton)
            .accessibilityIdentifier("banner")
            .transition(reduceMotion ? .opacity : .move(edge: .top).combined(with: .opacity))
        }
    }

    private var overlayPadding: CGFloat { 24 + (showStoker ? StokerDock.restSide : 0) }

    @ViewBuilder
    private var noticeView: some View {
        if let notice {
            Text(notice)
                .font(.subheadline)
                .foregroundStyle(Theme.fg)
                .padding(.horizontal, 16)
                .padding(.vertical, 10)
                .background(Theme.wash, in: Capsule())
                .overlay(Capsule().strokeBorder(Theme.hair, lineWidth: 1))
                .padding(.bottom, overlayPadding)
                .transition(.opacity)
                .onTapGesture { self.notice = nil }
                .task(id: notice) {
                    try? await Task.sleep(for: .seconds(3))
                    guard !Task.isCancelled else { return }
                    self.notice = nil
                }
        }
    }

    /// The line after a hold or a snooze, and Undo, which lets the row go. A notice replaces it.
    @ViewBuilder
    private var undoView: some View {
        if let undo {
            HStack(spacing: 16) {
                Text(undo.line)
                    .font(.subheadline)
                    .foregroundStyle(Theme.fg)
                    .accessibilityIdentifier("undo-line")
                Button("Undo") {
                    self.undo = nil
                    let row = undo.row
                    Task {
                        if case .refused(let why) = await model.send(.park(row.session, on: false), for: row, what: "undo") {
                            notice = why
                        }
                    }
                }
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(Theme.accent)
                .frame(minHeight: 44)
                .accessibilityIdentifier("undo")
            }
            .padding(.horizontal, 16)
            .background(Theme.wash, in: Capsule())
            .overlay(Capsule().strokeBorder(Theme.hair, lineWidth: 1))
            .padding(.bottom, overlayPadding)
            .transition(.opacity)
            .task(id: undo) {
                try? await Task.sleep(for: .seconds(5))
                guard !Task.isCancelled else { return }
                self.undo = nil
            }
        }
    }

    #if DEBUG
    /// The UI tests' count of the acts the demo received, and the last one with its machine.
    @ViewBuilder
    private var demoActs: some View {
        if ProcessInfo.processInfo.arguments.contains("-demoActLog") {
            let sent = DemoActs.shared.sent
            VStack(alignment: .leading, spacing: 0) {
                Text("\(sent.count) acts sent")
                    .accessibilityIdentifier("demo-acts")
                    .accessibilityValue(sent.last.map { $0.recID + " " + $0.host } ?? "")
                // Every field of the last act, as the desk reads it.
                Text(" ")
                    .accessibilityIdentifier("demo-act-last")
                    .accessibilityValue(sent.last.map {
                        "\($0.recID) host=\($0.host) text=\($0.text) confirm=\($0.confirm) id=\($0.id)"
                    } ?? "")
            }
            .font(.caption2)
            .foregroundStyle(Theme.faint)
            .padding(.leading, 16)
        }
    }
    #endif

    // MARK: Taps

    /// A row that asks opens its answer; a head with no pane says so; any other row opens.
    private func tap(_ row: NeedsYouModel.Row) {
        if row.session.headless {
            notice = "This chain runs without a pane"
        } else if row.session.asks {
            model.sheet = row
        } else {
            open(row)
        }
    }

    private func open(_ row: NeedsYouModel.Row) {
        guard !row.session.headless else {
            notice = "This chain runs without a pane"
            return
        }
        guard let target = model.target(of: row) else { return }
        onSession(target)
    }

    private var move: Animation {
        reduceMotion ? .easeInOut(duration: 0.2) : .spring(response: 0.45, dampingFraction: 0.9)
    }
}

private extension View {
    /// A list row on the console's ground: no row colour, a hairline between rows.
    func plainRow() -> some View {
        frame(maxWidth: .infinity, alignment: .leading)
            .listRowBackground(Theme.bg)
            .listRowSeparatorTint(Theme.hair)
            .listRowInsets(EdgeInsets(top: 4, leading: 16, bottom: 4, trailing: 16))
    }
}

/// The words of one session row of home. Equal words draw nothing new.
struct SessionRow: View, Equatable {
    let row: NeedsYouModel.Row
    let place: String
    let away: Bool
    /// `├` or `└` for a member drawn in its chain's block; empty for a row on its own.
    var branch = ""
    /// The chain this row heads: its line names the chain, its step and count.
    var chain: PhoneChain?

    nonisolated static func == (a: SessionRow, b: SessionRow) -> Bool {
        a.row == b.row && a.place == b.place && a.away == b.away && a.branch == b.branch && a.chain == b.chain
    }

    var body: some View {
        let s = row.session
        let line = RowText.line(s)
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            if !branch.isEmpty {
                Text(branch)
                    .font(.footnote)
                    .foregroundStyle(Theme.faint)
                    .accessibilityHidden(true)
            }
            if let turn = RowText.turn(s) {
                Text("\(turn.n)")
                    .font(.footnote.monospacedDigit().bold())
                    .foregroundStyle(Theme.fg)
                    .accessibilityHidden(true)
            }
            RowText.mark(s.agent)
                .font(.footnote)
                .foregroundStyle(s.asks ? Theme.accent : Theme.faint)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 3) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(chain.map(RowText.chainHead) ?? s.name)
                        .foregroundStyle(chain == nil ? Theme.fg : Theme.muted)
                        .fontWeight(chain == nil ? nil : .semibold)
                        .lineLimit(1)
                    if chain == nil, let tag = RowText.chainTag(s) {
                        Text(tag)
                            .font(.caption)
                            .foregroundStyle(Theme.faint)
                            .lineLimit(1)
                    }
                    Spacer(minLength: 8)
                    Text(place)
                        .font(.caption)
                        .foregroundStyle(Theme.faint)
                        .lineLimit(1)
                }
                Text(line)
                    .font(.subheadline)
                    .foregroundStyle(s.asks ? Theme.fg : Theme.muted)
                    .lineLimit(1)
            }
        }
        .padding(.vertical, 6)
        .opacity(away ? 0.55 : 1)
    }
}
