import MatchbloxKit
import SwiftUI

/// The half-height sheet of a row that asks: its header, the question or said line, the last
/// lines of output and Open session. A question's options take two taps on the same option to
/// send.
struct AnswerSheet: View {
    let row: NeedsYouModel.Row
    let model: NeedsYouModel
    let onOpenSession: () -> Void

    @State private var mark: PickMark
    @State private var message: String?
    @State private var sending = false
    /// Counts the marks, for a light tick each.
    @State private var marks = 0

    init(row: NeedsYouModel.Row, model: NeedsYouModel, onOpenSession: @escaping () -> Void) {
        self.row = row
        self.model = model
        self.onOpenSession = onOpenSession
        _mark = State(initialValue: PickMark(session: row.session))
    }

    /// The session as the latest state has it; the row's own when it is gone.
    private var session: PhoneSession { model.session(of: row) ?? row.session }

    /// A question the sheet can show; else an approval or a menu, answered in the session.
    private var asksQuestion: Bool { row.session.ask?.questions.first != nil }

    /// What the sheet says of an approval or a menu, and the word beside its name.
    private var inSession: (line: String, word: String) {
        row.session.permits
            ? ("Approvals are answered in the session, where the full command shows.", "Allow?")
            : ("Menus are picked in the session, where every option shows.", "Pick?")
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                header
                if asksQuestion {
                    question
                } else {
                    Text(inSession.line)
                        .foregroundStyle(Theme.fg)
                    output
                }
                if let message {
                    Text(message)
                        .foregroundStyle(Theme.neg)
                        .accessibilityIdentifier("sheet-message")
                }
                Button(action: onOpenSession) {
                    Text("Open session ▸")
                        .font(.body.weight(.semibold))
                        .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                        .contentShape(Rectangle())
                }
                .foregroundStyle(Theme.accent)
                .accessibilityLabel("Open session")
            }
            .padding(20)
        }
        .scrollBounceBehavior(.basedOnSize)
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.visible)
        .presentationBackground(Theme.bg)
        .sensoryFeedback(.impact(weight: .light), trigger: marks)
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                Text(RowText.mark(row.session.agent))
                    .foregroundStyle(Theme.accent)
                    .accessibilityHidden(true)
                Text(RowText.source(row.session))
                    .font(.caption2)
                    .foregroundStyle(Theme.muted)
                Spacer(minLength: 8)
                Text(RowText.age(row.session.statusAt, now: model.now))
                    .font(.caption2)
                    .foregroundStyle(Theme.faint)
            }
            HStack(alignment: .firstTextBaseline) {
                Text(row.session.name)
                    .font(.title3.weight(.semibold))
                    .foregroundStyle(Theme.fg)
                    .accessibilityIdentifier("sheet-name")
                Spacer(minLength: 8)
                Text(asksQuestion ? "Asks" : inSession.word)
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(Theme.muted)
            }
        }
    }

    @ViewBuilder
    private var question: some View {
        if let ask = row.session.ask, let q = ask.questions.first {
            Text(q.question)
                .foregroundStyle(Theme.fg)
            if PickMark.answerable(ask) {
                VStack(alignment: .leading, spacing: 8) {
                    ForEach(Array(q.options.enumerated()), id: \.offset) { i, option in
                        optionButton(i + 1, option)
                    }
                }
            } else {
                Text("This question has more than one choice to make. Answer it in the session.")
                    .foregroundStyle(Theme.muted)
            }
        }
        output
    }

    private func optionButton(_ n: Int, _ option: PhoneOption) -> some View {
        let marked = mark.marked == n
        return VStack(alignment: .leading, spacing: 4) {
            Button { tap(n) } label: {
                VStack(alignment: .leading, spacing: 2) {
                    Text("\(n). \(option.label)")
                        .foregroundStyle(Theme.fg)
                    if let description = option.description, !description.isEmpty {
                        Text(description)
                            .font(.footnote)
                            .foregroundStyle(Theme.muted)
                    }
                }
                .padding(12)
                .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                .background(marked ? Theme.wash : Color.clear, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                .overlay(
                    RoundedRectangle(cornerRadius: 12, style: .continuous)
                        .strokeBorder(marked ? Theme.accent : Theme.hair, lineWidth: marked ? 2 : 1)
                )
                .contentShape(Rectangle())
            }
            .disabled(sending)
            .accessibilityLabel("\(n). \(option.label)")
            .accessibilityValue(marked ? "marked" : "")
            .accessibilityIdentifier("option-\(n)")
            if marked {
                Text("tap again to send")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Theme.accent)
                    .padding(.leading, 12)
            }
        }
    }

    /// The said lines: the last lines of output the host sends.
    @ViewBuilder
    private var output: some View {
        let said = session.said
        if !said.isEmpty {
            VStack(alignment: .leading, spacing: 4) {
                ForEach(Array(said.enumerated()), id: \.offset) { _, line in
                    Text(line)
                        .font(.footnote)
                        .foregroundStyle(Theme.muted)
                }
            }
            .padding(12)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Theme.wash, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
        }
    }

    private func tap(_ n: Int) {
        let now = session
        switch mark.tap(option: n, session: now) {
        case .marked:
            message = nil
            marks += 1
        case .send(let act):
            sending = true
            message = nil
            Task {
                let outcome = await model.send(act, for: row)
                sending = false
                switch outcome {
                case .sent:
                    model.sheet = nil
                case .gone:
                    message = mark.notTyped(option: n, session: session)
                case .refused(let why):
                    // The mark stays, so a tap again sends again.
                    _ = mark.tap(option: n, session: session)
                    message = why
                }
            }
        case .gone(let text):
            message = text
        case .ignored:
            break
        }
    }
}
