import MatchbloxKit
import SwiftUI

/// The desk's one list, as the console shows it: its groups in its order, every machine or one.
/// ↑ and ↓ move the selection, and the selection is what the window opens.
struct MacListView: View {
    @Bindable var model: NeedsYouModel
    @Binding var selection: NeedsYouModel.Row.ID?

    var body: some View {
        VStack(spacing: 0) {
            chips
            List(selection: $selection) {
                ForEach(model.problems, id: \.self) { problem in
                    VStack(alignment: .leading, spacing: 6) {
                        Text(problem).foregroundStyle(Tokens.neg)
                        Button("Try again") { model.retry(problem) }
                    }
                }
                ForEach(model.reachLines, id: \.self) { line in
                    Text(line).foregroundStyle(Tokens.muted)
                }
                ForEach(model.unreachable) { machine in
                    Text(machine.why.isEmpty ? "\(machine.name) can't be reached" : "\(machine.name): \(machine.why)")
                        .foregroundStyle(Tokens.muted)
                }
                ForEach(model.sections) { section in
                    if !section.rows.isEmpty {
                        Section {
                            ForEach(section.rows) { row in
                                rowView(row).tag(row.id)
                                    .listRowBackground(selection == row.id ? Tokens.wash : Color.clear)
                            }
                        } header: {
                            header(section.name, count: section.count)
                        }
                    }
                }
            }
            .listStyle(.plain)
            .scrollContentBackground(.hidden)
            .animation(reduceMotion ? nil : .easeOut(duration: 0.18), value: model.sections.flatMap(\.rows).map(\.id))
            .overlay { loadingDots }
            .animation(.easeOut(duration: 0.35), value: model.loading)
        }
        .font(Self.mono)
        .foregroundStyle(Tokens.fg)
        .background(Tokens.bg)
        .tint(Tokens.wash)
    }

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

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

    /// A group's dot, name and count, as Pocket and the console draw them.
    private func header(_ name: String, count: Int) -> some View {
        HStack(spacing: 8) {
            if let dot = IslandLook.dot(ofGroup: name) {
                DotView(dot: dot, size: 7)
                    .accessibilityHidden(true)
            }
            Text("\(name) \(count)")
        }
        .font(Self.mono)
        .foregroundStyle(Tokens.faint)
    }

    /// The console's type: one monospaced size, weight for names only.
    static let mono = Font.system(size: 13, design: .monospaced)

    /// `all` and one chip per machine; shown only when there is more than one machine.
    @ViewBuilder private var chips: some View {
        if model.machines.count > 1 {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    chip("all", .all)
                    ForEach(model.machines) { machine in
                        chip(machine.label, .machine(machine.source))
                    }
                }
                .padding(.horizontal, 10)
                .padding(.vertical, 8)
            }
        }
    }

    private func chip(_ label: String, _ pick: NeedsYouModel.Pick) -> some View {
        Button(label) { model.chip = pick }
            .buttonStyle(.plain)
            .font(Self.mono)
            .foregroundStyle(model.chip == pick ? Tokens.accent : Tokens.muted)
    }

    private func rowView(_ row: NeedsYouModel.Row) -> some View {
        let s = row.session
        return HStack(alignment: .firstTextBaseline, spacing: 8) {
            // The harness's mark: accent when the session asks, faint otherwise, as on Pocket.
            RowText.mark(s.agent)
                .foregroundStyle(s.asks ? Tokens.accent : Tokens.faint)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                HStack {
                    Text(s.name).fontWeight(.semibold)
                    Spacer()
                    Text(RowText.place(s, now: model.now))
                        .foregroundStyle(Tokens.faint)
                }
                Text(RowText.line(s))
                    .foregroundStyle(Tokens.muted)
                    .lineLimit(2)
            }
        }
        .opacity(model.away(row) ? 0.55 : 1)
        .accessibilityElement(children: .combine)
    }
}
