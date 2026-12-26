import MatchbloxKit
import SwiftUI

/// The hand off of one session, as a sheet: what runs now with its limits, the accounts and the
/// agents that can carry the session on, what happens for the pick, and one button at the foot.
/// Nothing starts before that button. An older host names no login and no limits: the sheet
/// says so and shows its choices as plain rows.
struct HandoffSheet: View {
    @Binding var model: HandoffSheetModel
    /// The hand off is on its way to the host: the button waits.
    var busy = false
    let onStart: (HandoffSheetModel.Start) -> Void
    let onShowQuestion: () -> Void
    let onCancel: () -> Void

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private var motion: Animation {
        reduceMotion ? .easeInOut(duration: 0.2) : .spring(response: 0.3, dampingFraction: 0.85)
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 8) {
                Text(model.title)
                    .font(.headline)
                    .accessibilityAddTraits(.isHeader)
                    .accessibilityIdentifier("handoff-title")
                Spacer(minLength: 8)
                Button(action: onCancel) {
                    Text("Cancel")
                        .foregroundStyle(Theme.muted)
                        .padding(.horizontal, 6)
                        .frame(minHeight: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .keyboardShortcut(.cancelAction)
                .accessibilityIdentifier("handoff-cancel")
            }
            .padding(.leading, 16)
            .padding(.trailing, 10)
            .padding(.top, 10)
            ScrollView {
                VStack(alignment: .leading, spacing: 8) {
                    if let line = model.updateLine {
                        Text(line)
                            .font(.footnote)
                            .foregroundStyle(Theme.muted)
                            .accessibilityIdentifier("handoff-update")
                    }
                    if let row = model.nowRow {
                        now(row)
                    }
                    if model.asksWhen {
                        whenChoice
                    }
                    if model.showsQuestion {
                        asks
                    }
                    if model.isOldHost {
                        ForEach(model.choices) { row in
                            choice(row)
                        }
                    } else {
                        ForEach(model.groups) { group in
                            Text("\(Text(group.title).fontWeight(.semibold))\(Text(" · " + group.detail).foregroundStyle(Theme.muted))")
                                .font(.footnote)
                                .padding(.top, 4)
                                .accessibilityLabel(group.line)
                                .accessibilityAddTraits(.isHeader)
                            ForEach(group.rows) { row in
                                choice(row)
                            }
                        }
                    }
                    if model.choices.isEmpty {
                        Text("No other agents are available on this host.")
                            .font(.subheadline)
                            .foregroundStyle(Theme.muted)
                    }
                    happens
                    note
                }
                .padding(.horizontal, 16)
                .padding(.bottom, 8)
                .frame(maxWidth: .infinity, alignment: .leading)
                .animation(motion, value: model.picked)
                .animation(motion, value: model.when)
            }
            .scrollBounceBehavior(.basedOnSize)
            confirm
        }
        .foregroundStyle(Theme.fg)
        .background(Theme.bg)
        .presentationBackground(Theme.bg)
        #if os(iOS)
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.visible)
        #else
        .frame(width: 460, height: 600)
        #endif
    }

    // MARK: What runs now

    private func now(_ row: HandoffSheetModel.Row) -> some View {
        HStack(spacing: 12) {
            mark(row.destination.agent)
            VStack(alignment: .leading, spacing: 2) {
                Text("\(Text("Now · ").foregroundStyle(Theme.muted))\(Text(row.title))")
                    .font(.subheadline)
                Text(row.limits)
                    .font(.footnote)
                    .monospacedDigit()
                    .foregroundStyle(Theme.muted)
                if let out = model.runsOut {
                    Text(out)
                        .font(.footnote)
                        .monospacedDigit()
                        .foregroundStyle(Theme.warn)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(.horizontal, 12)
        .padding(.bottom, 4)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel((["Now", row.title, row.limits] + [model.runsOut].compactMap { $0 }).joined(separator: ", "))
        .accessibilityIdentifier("handoff-now")
    }

    /// While the session works: after this turn, or now.
    private var whenChoice: some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: 10) {
                HandoffSign(glyph: "✦", color: Theme.flame, word: HandoffSheetModel.worksLine)
                Spacer(minLength: 8)
                whenButtons
            }
            VStack(alignment: .leading, spacing: 6) {
                HandoffSign(glyph: "✦", color: Theme.flame, word: HandoffSheetModel.worksLine)
                whenButtons
            }
        }
        .padding(.leading, 12)
        .padding(.trailing, 6)
        .padding(.vertical, 6)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Theme.wash, in: RoundedRectangle(cornerRadius: 10))
    }

    private var whenButtons: some View {
        HStack(spacing: 2) {
            whenButton(ChatHandoff.after)
            whenButton(ChatHandoff.now)
        }
        .padding(2)
        .background(Theme.bg, in: RoundedRectangle(cornerRadius: 8))
        .accessibilityElement(children: .contain)
        .accessibilityLabel("When to hand off")
    }

    private func whenButton(_ value: String) -> some View {
        let selected = model.when == value
        return Button {
            model.when = value
        } label: {
            Text(HandoffSheetModel.whenTitle(value))
                .font(.subheadline.weight(.medium))
                .lineLimit(1)
                .foregroundStyle(selected ? Theme.fg : Theme.muted)
                .padding(.horizontal, 12)
                .frame(minHeight: 44)
                .background(selected ? Theme.hair : Color.clear, in: RoundedRectangle(cornerRadius: 6))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(selected ? .isSelected : [])
        .accessibilityIdentifier("handoff-when-" + value)
    }

    /// While the session asks: no hand off starts, and the button shows the question.
    @ViewBuilder private var asks: some View {
        if let word = model.asksLines.first {
            HandoffSign(glyph: "╿", color: Theme.matchHead, word: word, rest: model.asksLines.dropFirst().joined(separator: " "))
                .padding(.horizontal, 12)
                .padding(.vertical, 10)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Theme.wash, in: RoundedRectangle(cornerRadius: 10))
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("handoff-asks")
        }
    }

    // MARK: The choices

    @ViewBuilder
    private func choice(_ row: HandoffSheetModel.Row) -> some View {
        let id = "handoff-row-\(row.destination.agent)-\(row.destination.account)"
        if row.canPick {
            let selected = model.picked == row.destination
            Button {
                model.pick(row)
            } label: {
                HStack(spacing: 12) {
                    mark(row.destination.agent)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(row.title).font(.subheadline)
                        if !model.isOldHost {
                            Text(detail(row))
                                .font(.footnote)
                                .monospacedDigit()
                                .foregroundStyle(Theme.muted)
                            if let percent = row.percent {
                                meter(percent).padding(.top, 4)
                            }
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    radio(selected)
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .frame(minHeight: 44)
                .background(selected ? Theme.wash : Color.clear, in: RoundedRectangle(cornerRadius: 10))
                .overlay {
                    RoundedRectangle(cornerRadius: 10).strokeBorder(selected ? Theme.fg : Theme.hair).allowsHitTesting(false)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(label(row))
            .accessibilityAddTraits(selected ? .isSelected : [])
            .accessibilityIdentifier(id)
        } else {
            HStack(spacing: 12) {
                mark(row.destination.agent)
                VStack(alignment: .leading, spacing: 2) {
                    Text(row.title).font(.subheadline)
                    if let reason = row.reason {
                        Text(reason).font(.footnote)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .foregroundStyle(Theme.muted)
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            .frame(minHeight: 44)
            .overlay {
                RoundedRectangle(cornerRadius: 10)
                    .strokeBorder(Theme.hair, style: StrokeStyle(lineWidth: 1, dash: [4, 3]))
                    .allowsHitTesting(false)
            }
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(label(row))
            .accessibilityIdentifier(id)
        }
    }

    /// `alice@work.example · 5h 25% · week 84%`; the limits alone with no login.
    private func detail(_ row: HandoffSheetModel.Row) -> String {
        ([row.login].compactMap { $0 } + [row.limits]).joined(separator: " · ")
    }

    /// What VoiceOver reads for a row: its title, its login, its limits and why it cannot help.
    private func label(_ row: HandoffSheetModel.Row) -> String {
        var parts = [row.title]
        if let login = row.login { parts.append(login) }
        if row.canPick, !model.isOldHost { parts.append(row.limits) }
        if let reason = row.reason { parts.append(reason) }
        return parts.joined(separator: ", ")
    }

    private func mark(_ agent: String) -> some View {
        ChatAgentMark(agent: agent)
            .frame(width: 30, height: 30)
            .background(Theme.wash, in: RoundedRectangle(cornerRadius: 8))
            .accessibilityHidden(true)
    }

    /// The row's one thin meter: the share of the week that is used.
    private func meter(_ percent: Double) -> some View {
        ZStack(alignment: .leading) {
            Rectangle().fill(Theme.hair)
            Rectangle()
                .fill(Theme.muted)
                .scaleEffect(x: min(max(percent / 100, 0), 1), y: 1, anchor: .leading)
        }
        .frame(height: 3)
        .clipShape(Capsule())
        .accessibilityHidden(true)
    }

    private func radio(_ selected: Bool) -> some View {
        Circle()
            .strokeBorder(selected ? Theme.fg : Theme.muted, lineWidth: 1.5)
            .frame(width: 22, height: 22)
            .overlay {
                if selected {
                    Circle().fill(Theme.fg).frame(width: 10, height: 10)
                }
            }
            .accessibilityHidden(true)
    }

    // MARK: What happens, the note and the button

    /// The room of the pick's week, then the three lines of what happens.
    @ViewBuilder private var happens: some View {
        if model.room != nil || !model.steps.isEmpty {
            VStack(alignment: .leading, spacing: 3) {
                if let room = model.room {
                    Text(room)
                        .monospacedDigit()
                        .foregroundStyle(Theme.fg)
                        .accessibilityIdentifier("handoff-room")
                }
                ForEach(Array(model.steps.enumerated()), id: \.offset) { index, line in
                    HStack(alignment: .firstTextBaseline, spacing: 10) {
                        Text(verbatim: String(index + 1))
                            .monospacedDigit()
                            .frame(minWidth: 14, alignment: .leading)
                        Text(line)
                    }
                    .accessibilityElement(children: .combine)
                    .accessibilityIdentifier("handoff-happens-\(index + 1)")
                }
            }
            .font(.footnote)
            .foregroundStyle(Theme.muted)
            .padding(.top, 6)
        }
    }

    /// One optional line for another agent, with the characters it can still take.
    @ViewBuilder private var note: some View {
        if let label = model.noteLabel {
            VStack(alignment: .leading, spacing: 5) {
                Text(label)
                    .font(.footnote)
                    .foregroundStyle(Theme.muted)
                TextField(HandoffSheetModel.notePlaceholder, text: $model.note)
                    .textFieldStyle(.roundedBorder)
                    .frame(minHeight: 44)
                    .accessibilityLabel(label)
                    .accessibilityIdentifier("handoff-note")
                Text(verbatim: noteCount)
                    .font(.caption)
                    .monospacedDigit()
                    .foregroundStyle(model.noteFits ? Theme.muted : Theme.neg)
                    .frame(maxWidth: .infinity, alignment: .trailing)
                    .accessibilityIdentifier("handoff-note-left")
            }
            .padding(.top, 4)
        }
    }

    private var noteCount: String {
        if model.noteLeft < 0 { return "\(-model.noteLeft) too many" }
        if !model.noteFits { return "One line only" }
        return "\(model.noteLeft) left"
    }

    private var canConfirm: Bool {
        !busy && (model.showsQuestion || model.start != nil)
    }

    private var confirm: some View {
        Button {
            if model.showsQuestion {
                onShowQuestion()
            } else if let start = model.start {
                onStart(start)
            }
        } label: {
            Text(model.button ?? "Hand off")
                .font(.headline)
                .multilineTextAlignment(.center)
                .frame(maxWidth: .infinity, minHeight: 34)
        }
        .buttonStyle(.borderedProminent)
        .tint(Theme.accent)
        .disabled(!canConfirm)
        .keyboardShortcut(.defaultAction)
        .accessibilityIdentifier("chat-confirm-handoff")
        .padding(.horizontal, 16)
        .padding(.vertical, 8)
    }
}
