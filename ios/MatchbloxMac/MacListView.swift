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
                        Text(problem).foregroundStyle(Theme.neg)
                        Button("Try again") { model.retry(problem) }
                    }
                }
                ForEach(model.reachLines, id: \.self) { line in
                    Text(line).foregroundStyle(.secondary)
                }
                ForEach(model.unreachable) { machine in
                    Text(machine.why.isEmpty ? "\(machine.name) can't be reached" : "\(machine.name): \(machine.why)")
                        .foregroundStyle(.secondary)
                }
                ForEach(model.sections) { section in
                    if !section.rows.isEmpty {
                        Section("\(section.name) \(section.count)") {
                            ForEach(section.rows) { row in
                                rowView(row).tag(row.id)
                            }
                        }
                    }
                }
            }
            .listStyle(.sidebar)
        }
    }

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
            .buttonStyle(.bordered)
            .tint(model.chip == pick ? Theme.accent : nil)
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
                    Text(s.name).fontWeight(.medium)
                    Spacer()
                    Text(RowText.place(s, now: model.now))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                Text(RowText.line(s))
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .lineLimit(2)
            }
        }
        .opacity(model.away(row) ? 0.55 : 1)
        .accessibilityElement(children: .combine)
    }

    /// The island's colours: red waits for you, amber works, grey is quiet.
    private static func colour(dot: String) -> Color {
        switch dot {
        case "w": Theme.accent
        case "b": .yellow
        default: .secondary
        }
    }
}
