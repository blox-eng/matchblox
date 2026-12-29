import MatchbloxKit
import SwiftUI

/// The desk's one list, as the console shows it: its groups in its order, every machine or one.
/// ↑ and ↓ move the selection, and the selection is what the window opens. ⌘F searches it, and a
/// right click holds, snoozes or kills a session, as Pocket's swipes do. It sits in the Mac's own
/// sidebar, in the system font; mono is for the terminal (the owner's ruling on #645).
struct MacListView: View {
    @Bindable var model: NeedsYouModel
    @Binding var selection: NeedsYouModel.Row.ID?

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Binding var query: String
    @FocusState private var searching: Bool
    /// The row the Kill dialog asks about, as it was when the dialog opened.
    @State private var killing: NeedsYouModel.Row?
    /// What the last act came to, at the foot of the list.
    @State private var note: Note?

    var body: some View {
        List(selection: $selection) {
            if model.machines.count > 1 {
                chips.listRowSeparator(.hidden)
            }
            ForEach(model.problems, id: \.self) { problem in
                VStack(alignment: .leading, spacing: 6) {
                    Text(problem).foregroundStyle(Tokens.neg)
                    Button("Try again") { model.retry(problem) }
                }
                .font(MacType.small)
            }
            ForEach(model.reachLines, id: \.self) { line in
                Text(line).font(MacType.small).foregroundStyle(Tokens.muted)
            }
            ForEach(model.unreachable) { machine in
                Text(machine.why.isEmpty ? "\(machine.name) can't be reached" : "\(machine.name): \(machine.why)")
                    .font(MacType.small)
                    .foregroundStyle(Tokens.muted)
            }
            ForEach(model.sections) { section in
                let rows = section.rows.filter { SessionSearch.matches($0.session, query: query) }
                if !rows.isEmpty {
                    Section {
                        if query.isEmpty {
                            ForEach(model.shown(section)) { shown in
                                line(shown)
                                    .moveDisabled(!NeedsYouModel.movable(shown))
                            }
                            .onMove { from, to in
                                Task { if let why = await model.move(section, from: from, to: to) { note = Note(text: why, bad: true) } }
                            }
                        } else {
                            ForEach(rows) { row in
                                sessionRow(row)
                            }
                        }
                    } header: {
                        header(section.name, count: query.isEmpty ? section.count : rows.count)
                    }
                }
            }
            if noMatch {
                Text("No session matches “\(query.trimmingCharacters(in: .whitespaces))”")
                    .font(MacType.small)
                    .foregroundStyle(Tokens.faint)
            }
        }
        .listStyle(.sidebar)
        // The pointer over the list, or a move of the selection, holds its rows in place.
        .onHover { model.pointer(over: $0) }
        .onChange(of: selection) { model.touched() }
        .animation(.snappy, value: model.holdReleases)
        .searchable(text: $query, placement: .sidebar, prompt: "Search sessions")
        .searchFocused($searching)
        .background {
            Button("Search sessions") { searching = true }
                .keyboardShortcut("f")
                .opacity(0)
                .accessibilityHidden(true)
        }
        .safeAreaInset(edge: .bottom) { noteLine }
        .confirmationDialog(
            killing.map { "Kill \($0.session.name) on \($0.session.host)?" } ?? "",
            isPresented: Binding { killing != nil } set: { if !$0 { killing = nil } },
            titleVisibility: .visible, presenting: killing
        ) { asked in
            Button("Kill", role: .destructive) { send(.kill(asked.session), asked, what: "kill", done: nil) }
            Button("Cancel", role: .cancel) {}
        }
        .animation(reduceMotion ? nil : .spring(duration: 0.3, bounce: 0.12), value: model.sections.flatMap(\.rows).map(\.id))
        .overlay { loadingDots }
        .animation(.easeOut(duration: 0.35), value: model.loading)
    }

    private func sessionRow(_ row: NeedsYouModel.Row, branch: String = "") -> some View {
        HStack(spacing: 6) {
            if !branch.isEmpty {
                Text(branch).foregroundStyle(Tokens.faint).accessibilityHidden(true)
            }
            MacRow(row: row, model: model)
        }
        .tag(row.id)
        .contextMenu { menu(row) }
    }

    /// One drawn line of a section, as Pocket draws it (`NeedsYouModel.shown`).
    @ViewBuilder private func line(_ shown: NeedsYouModel.Shown) -> some View {
        switch shown {
        case .review, .ready:
            EmptyView()
        case .line(let link, .row(let s)):
            sessionRow(NeedsYouModel.Row(link: link, session: s))
        case .line(let link, .member(let s, let last)):
            sessionRow(NeedsYouModel.Row(link: link, session: s), branch: last ? "└" : "├")
        case .line(let link, .chainHead(let c, let head)):
            Text(RowText.chainHead(c))
                .font(MacType.small.weight(.semibold))
                .foregroundStyle(Tokens.muted)
                .tag(head.map { NeedsYouModel.Row(link: link, session: $0).id })
                .selectionDisabled(head == nil)
                .accessibilityIdentifier("chain-\(c.host)-\(c.id)")
        case .line(_, .heldLine(let s, let last)):
            Text("\(last ? "└" : "├") \(s.name) · \(RowText.heldLine(until: s.heldUntil))")
                .font(MacType.small)
                .foregroundStyle(Tokens.faint)
                .selectionDisabled()
                .accessibilityIdentifier("held-line-\(s.name)")
        case .line(let link, .fold(let kind, let count)):
            Button { model.toggle(kind, link: link) } label: {
                Label(RowText.fold(kind, count: count),
                      systemImage: model.isOpen(kind, link: link) ? "chevron.down" : "chevron.right")
            }
            .buttonStyle(.plain)
            .font(MacType.small)
            .foregroundStyle(Tokens.muted)
            .selectionDisabled()
            .accessibilityIdentifier("fold-\(kind.rawValue)")
        }
    }

    private var noMatch: Bool {
        !query.trimmingCharacters(in: .whitespaces).isEmpty && !model.sections.contains { section in
            section.rows.contains { SessionSearch.matches($0.session, query: query) }
        }
    }

    /// A row's acts, as Pocket's swipes: Hold or Let go, Snooze, and Kill, which asks first. A
    /// held row drops to Held at the foot of the list, quietly.
    @ViewBuilder private func menu(_ row: NeedsYouModel.Row) -> some View {
        let s = row.session
        if !s.headless && !s.pane.isEmpty {
            if Self.held(s) {
                Button("Let go") { send(.park(s, on: false), row, what: "let go", done: "Let go") }
            } else {
                Button("Hold") { send(.park(s, on: true), row, what: "hold", done: "Held", undo: true) }
            }
            Menu("Snooze") {
                ForEach(Snooze.allCases, id: \.self) { end in
                    Button(end.label) {
                        send(.snooze(s, end), row, what: "snooze",
                             done: end == .asks ? "Snoozed until it asks" : "Snoozed \(end.label)")
                    }
                }
            }
            Divider()
            Button("Kill…", role: .destructive) { killing = row }
        }
    }

    static func held(_ s: PhoneSession) -> Bool { s.group == "HELD" || s.word == "held" }

    /// Sends a row's act through its machine's desk; the foot of the list says what came of it.
    private func send(_ act: PhoneAct, _ row: NeedsYouModel.Row, what: String, done: String?, undo: Bool = false) {
        Task { @MainActor in
            switch await model.send(act, for: row, what: what) {
            case .sent:
                if let done { note = Note(text: "\(done): \(row.session.name)", undo: undo ? row : nil) }
            case .gone:
                note = Note(text: "That session ended", bad: true)
            case .refused(let why):
                note = Note(text: why, bad: true)
            }
        }
    }

    struct Note: Equatable {
        let id = UUID()
        var text: String
        var undo: NeedsYouModel.Row?
        var bad = false

        static func == (a: Note, b: Note) -> Bool { a.id == b.id }
    }

    /// The last act's line, with Undo after a hold; it goes by itself after a few seconds.
    @ViewBuilder private var noteLine: some View {
        if let note {
            HStack(spacing: 8) {
                Text(note.text)
                    .foregroundStyle(note.bad ? Tokens.neg : Tokens.muted)
                    .lineLimit(2)
                Spacer(minLength: 4)
                if let row = note.undo {
                    Button("Undo") {
                        send(.park(row.session, on: false), row, what: "let go", done: nil)
                        self.note = nil
                    }
                    .buttonStyle(.plain)
                    .foregroundStyle(Tokens.accent)
                }
            }
            .font(MacType.small)
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            .background(.bar)
            .transition(.opacity)
            .task(id: note.id) {
                try? await Task.sleep(for: .seconds(5))
                if !Task.isCancelled, self.note?.id == note.id { self.note = nil }
            }
        }
    }

    /// The island's dots while the first list comes, as on Pocket; the list fades in under them.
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

    /// A group's dot, name and count: "Needs you 3", with the island's red dot.
    private func header(_ name: String, count: Int) -> some View {
        HStack(spacing: 7) {
            if let dot = IslandLook.dot(ofGroup: name) {
                DotView(dot: dot, size: 7)
                    .accessibilityHidden(true)
            }
            Text(name.prefix(1) + name.dropFirst().lowercased())
            Text("\(count)").foregroundStyle(Tokens.faint)
        }
        .font(MacType.small.weight(.semibold))
        .foregroundStyle(Tokens.muted)
    }

    /// `All` and one pill per machine.
    private var chips: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 6) {
                chip("All", .all)
                ForEach(model.machines) { machine in
                    chip(machine.label, .machine(machine.source))
                }
            }
        }
    }

    private func chip(_ label: String, _ pick: NeedsYouModel.Pick) -> some View {
        let on = model.chip == pick
        return Button(label) { model.chip = pick }
            .buttonStyle(.plain)
            .font(MacType.small)
            .padding(.horizontal, 10)
            .padding(.vertical, 4)
            .foregroundStyle(on ? Tokens.fg : Tokens.muted)
            .background(on ? Tokens.wash : .clear, in: Capsule())
            .overlay(Capsule().strokeBorder(Tokens.hair, lineWidth: on ? 0 : 1))
    }
}

/// One session: its harness's mark, name, age and last line. The row lights a little under the
/// pointer, as the Mac's sidebars do.
private struct MacRow: View {
    let row: NeedsYouModel.Row
    let model: NeedsYouModel
    @State private var hovering = false

    var body: some View {
        let s = row.session
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            if let turn = RowText.turn(s) {
                Text("\(turn.n)")
                    .font(MacType.small.monospacedDigit().bold())
                    .foregroundStyle(Tokens.fg)
                    .accessibilityLabel("\(turn.n) in SHIP")
            }
            // The harness's mark: accent when the session asks, faint otherwise, as on Pocket.
            RowText.mark(s.agent)
                .foregroundStyle(s.asks ? Tokens.accent : Tokens.faint)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                HStack(alignment: .firstTextBaseline) {
                    Text(s.name)
                        .font(MacType.body.weight(.medium))
                        .foregroundStyle(Tokens.fg)
                        .lineLimit(1)
                    Spacer(minLength: 6)
                    Text(RowText.place(s, now: model.now))
                        .font(MacType.small)
                        .foregroundStyle(Tokens.faint)
                        .lineLimit(1)
                }
                Text(RowText.line(s))
                    .font(MacType.small)
                    .foregroundStyle(Tokens.muted)
                    .lineLimit(2)
            }
        }
        .padding(.vertical, 3)
        .background(
            RoundedRectangle(cornerRadius: 6)
                .fill(Tokens.fg.opacity(hovering ? 0.04 : 0))
                .padding(.horizontal, -6)
        )
        .onHover { hovering = $0 }
        .animation(.easeOut(duration: 0.12), value: hovering)
        .opacity(model.away(row) ? 0.55 : 1)
        .accessibilityElement(children: .combine)
    }
}

/// The window's type, in the system font: 13 for what is read, 11 for what is glanced at. Mono
/// is for the terminal and for code only.
enum MacType {
    static let body = Font.system(size: 13)
    static let small = Font.system(size: 11)
    static let mono = Font.system(size: 12, design: .monospaced)
}
