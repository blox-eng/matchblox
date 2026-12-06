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
                            Text("\(section.name) \(section.count)")
                                .font(Self.mono)
                                .foregroundStyle(Tokens.faint)
                        }
                    }
                }
            }
            .listStyle(.plain)
            .scrollContentBackground(.hidden)
        }
        .font(Self.mono)
        .foregroundStyle(Tokens.fg)
        .background(Tokens.bg)
        .tint(Tokens.wash)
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
            Circle()
                .fill(Self.colour(dot: s.dot))
                .frame(width: 8, height: 8)
            RowText.mark(s.agent)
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

    /// The island's colours: red waits for you, amber works, grey is quiet.
    private static func colour(dot: String) -> Color {
        switch dot {
        case "w": Tokens.matchHead
        case "b": Tokens.flameAmber
        default: Tokens.faint
        }
    }
}
