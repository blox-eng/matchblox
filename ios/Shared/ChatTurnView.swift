import MatchbloxKit
import SwiftUI

/// One turn of the chat: what opened it, one line for its work, what is never folded, the
/// answer, and the files it changed. Its rows are rows of the chat's own stack, so a long turn
/// stays lazy.
struct ChatTurnView<After: View>: View {
    let turn: ChatTurn
    let agent: String?
    let editLabel: String
    let planWaits: Bool
    /// Opens the review of the session's change. Nil: the app does not review it here.
    let onChanged: (() -> Void)?
    /// What the chat draws after a row: an answered prompt, the line of an arrival.
    let after: (ChatRow) -> After

    /// The person's own choice for the fold. Nil: open while the turn runs, closed after.
    @State private var opened: Bool?
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    init(
        turn: ChatTurn, agent: String?, editLabel: String = "Changed", planWaits: Bool = false,
        onChanged: (() -> Void)? = nil, @ViewBuilder after: @escaping (ChatRow) -> After
    ) {
        self.turn = turn
        self.agent = agent
        self.editLabel = editLabel
        self.planWaits = planWaits
        self.onChanged = onChanged
        self.after = after
    }

    private var isOpen: Bool { opened ?? turn.running }

    var body: some View {
        ForEach(ChatRow.rows(turn.opener)) { row in
            entry(row)
        }
        if !turn.work.isEmpty {
            let steps = ChatRow.rows(turn.work)
            workLine
            if isOpen {
                ForEach(Array(steps.enumerated()), id: \.element.id) { index, row in
                    step(row, clock: Self.clock(steps, index))
                }
            } else {
                // What follows a folded row is not folded with it.
                ForEach(steps) { row in
                    after(row)
                }
            }
        }
        ForEach(ChatRow.rows(turn.tail)) { row in
            entry(row)
        }
        if let line = turn.changedLine {
            changed(line)
        }
    }

    @ViewBuilder private func entry(_ row: ChatRow) -> some View {
        ChatEntryRow(row: row, agent: agent, editLabel: editLabel, planWaits: planWaits)
            .id(row.id)
        after(row)
    }

    /// A step of the open fold, under the minute it ran in when that changes.
    @ViewBuilder private func step(_ row: ChatRow, clock: String?) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            if let clock {
                Text(clock)
                    .font(.caption2)
                    .monospacedDigit()
                    .foregroundStyle(Theme.muted)
            }
            ChatEntryRow(row: row, agent: agent, editLabel: editLabel, planWaits: planWaits)
        }
        .padding(.leading, 14)
        .overlay(alignment: .leading) { Rectangle().fill(Theme.hair).frame(width: 1) }
        .id(row.id)
        after(row)
    }

    /// `10:02`, when the step is the first of its minute in the fold.
    private static func clock(_ rows: [ChatRow], _ index: Int) -> String? {
        guard let time = rows[index].entry.time else { return nil }
        let label = time.formatted(date: .omitted, time: .shortened)
        if let before = rows[..<index].last(where: { $0.entry.time != nil })?.entry.time,
           before.formatted(date: .omitted, time: .shortened) == label {
            return nil
        }
        return label
    }

    private var workLine: some View {
        Button {
            withAnimation(reduceMotion ? nil : .easeOut(duration: 0.18)) { opened = !isOpen }
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                if turn.running {
                    Text("✦").accessibilityHidden(true)
                } else if turn.failed > 0 {
                    Text("✗").foregroundStyle(Theme.neg).accessibilityHidden(true)
                }
                if turn.running {
                    TimelineView(.periodic(from: .now, by: 1)) { context in
                        Text(turn.line(now: context.date) ?? "")
                    }
                } else {
                    Text(turn.line(now: .now) ?? "")
                }
                Image(systemName: "chevron.right")
                    .imageScale(.small)
                    .rotationEffect(.degrees(isOpen ? 90 : 0))
                    .accessibilityHidden(true)
            }
            .font(.footnote)
            .monospacedDigit()
            .foregroundStyle(Theme.muted)
            .frame(minHeight: 44, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityValue(isOpen ? "Steps shown" : "Steps hidden")
        .accessibilityIdentifier("chat-work-line")
        .id(ChatTurnAnchor.workLine(turn.id))
    }

    @ViewBuilder private func changed(_ line: String) -> some View {
        if let onChanged {
            Button(action: onChanged) {
                HStack(spacing: 6) {
                    Text(line)
                    Image(systemName: "chevron.right").imageScale(.small).accessibilityHidden(true)
                }
                .font(.footnote)
                .frame(minHeight: 44, alignment: .leading)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityHint("Opens the review of the session's change")
            .accessibilityIdentifier("chat-changed-files")
        } else {
            Text(line)
                .font(.footnote)
                .foregroundStyle(Theme.muted)
                .accessibilityIdentifier("chat-changed-files")
        }
    }
}

extension ChatTurnView where After == EmptyView {
    init(
        turn: ChatTurn, agent: String?, editLabel: String = "Changed", planWaits: Bool = false,
        onChanged: (() -> Void)? = nil
    ) {
        self.init(turn: turn, agent: agent, editLabel: editLabel, planWaits: planWaits, onChanged: onChanged) { _ in
            EmptyView()
        }
    }
}

/// Where the chat scrolls to for an entry a fold hides: its turn's work line.
enum ChatTurnAnchor {
    static func workLine(_ turn: String) -> String { "work|" + turn }
}

/// `New since you looked · 2 turns · 41 min`, between the turn the person saw last and the
/// first new one.
struct ChatNewLineRow: View {
    let text: String

    var body: some View {
        HStack(spacing: 10) {
            Rectangle().fill(Theme.hair).frame(height: 1)
            Text(text)
                .font(.caption)
                .monospacedDigit()
                .foregroundStyle(Theme.muted)
                .layoutPriority(1)
            Rectangle().fill(Theme.hair).frame(height: 1)
        }
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("chat-new-line")
    }
}
