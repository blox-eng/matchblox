import MatchbloxKit
import SwiftUI

/// The chat's one motion: a spring, and with Reduce Motion a cross-fade.
private func chatMotion(_ reduceMotion: Bool) -> Animation {
    reduceMotion ? .easeInOut(duration: 0.2) : .spring(response: 0.35, dampingFraction: 0.85)
}

/// The agent's todo list, pinned above the input. Its items tick off as the agent works, and a
/// tap folds it into one line: "3 of 7 done" and the item at work.
struct ChatTodoCard: View {
    let todo: ChatTodo

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var open = true

    /// Past this many items the list scrolls, and keeps the item at work in view.
    private static let rowsShown = 5

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Button { open.toggle() } label: { header }
                .buttonStyle(.plain)
                .accessibilityLabel(todo.summary)
                .accessibilityValue(open ? "Open" : "Folded")
                .accessibilityIdentifier("todo-summary")
            if open {
                list.transition(AnyTransition.opacity.combined(with: .scale(scale: reduceMotion ? 1 : 0.98, anchor: .bottom)))
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 4)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Theme.wash, in: RoundedRectangle(cornerRadius: 8))
        .animation(chatMotion(reduceMotion), value: todo)
        .animation(chatMotion(reduceMotion), value: open)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("todo-card")
        #if os(iOS)
        .sensoryFeedback(.impact(weight: .light), trigger: todo.done) { old, new in new > old }
        #endif
    }

    private var header: some View {
        HStack(spacing: 8) {
            Image(systemName: "checklist")
                .foregroundStyle(Theme.muted)
                .accessibilityHidden(true)
            Text(todo.summary)
                .font(.footnote.weight(.semibold))
                .monospacedDigit()
                .contentTransition(reduceMotion ? ContentTransition.opacity : ContentTransition.numericText())
            if !open, let current = todo.current {
                Text(verbatim: current.text)
                    .font(.footnote)
                    .foregroundStyle(Theme.muted)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .transition(.opacity)
            }
            Spacer(minLength: 0)
            Image(systemName: "chevron.down")
                .font(.caption2)
                .foregroundStyle(Theme.muted)
                .rotationEffect(.degrees(open || reduceMotion ? 0 : -90))
                .accessibilityHidden(true)
        }
        .frame(minHeight: 36)
        .contentShape(Rectangle())
    }

    @ViewBuilder private var list: some View {
        if todo.items.count > Self.rowsShown {
            ScrollViewReader { reader in
                ScrollView { rows }
                    .frame(maxHeight: 132)
                    .scrollBounceBehavior(.basedOnSize)
                    .onChange(of: todo.current?.id, initial: true) { _, id in
                        guard let id else { return }
                        withAnimation(chatMotion(reduceMotion)) { reader.scrollTo(id, anchor: .center) }
                    }
            }
        } else {
            rows
        }
    }

    private var rows: some View {
        VStack(alignment: .leading, spacing: 6) {
            ForEach(todo.items) { item in
                ChatTodoRow(item: item).id(item.id)
            }
        }
        .padding(.bottom, 8)
    }
}

/// One item of the list: a ring while it waits, half filled while the agent works on it, and a
/// check that pops in when it is done.
private struct ChatTodoRow: View {
    let item: ChatTodo.Item

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Image(systemName: symbol)
                .font(.footnote)
                .foregroundStyle(item.state == .pending ? Theme.faint : Theme.accent)
                .contentTransition(reduceMotion ? ContentTransition.opacity : ContentTransition.symbolEffect(.replace))
                .symbolEffect(.bounce, value: reduceMotion ? false : item.state == .done)
                .accessibilityHidden(true)
            Text(verbatim: item.text)
                .font(.footnote)
                .strikethrough(item.state == .done, color: Theme.faint)
                .foregroundStyle(item.state == .done ? Theme.faint : item.state == .working ? Theme.fg : Theme.muted)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: item.text))
        .accessibilityValue(word)
        .accessibilityIdentifier("todo-item")
    }

    private var symbol: String {
        switch item.state {
        case .pending: "circle"
        case .working: "circle.lefthalf.filled"
        case .done: "checkmark.circle.fill"
        }
    }

    private var word: String {
        switch item.state {
        case .pending: "To do"
        case .working: "Working"
        case .done: "Done"
        }
    }
}

/// The newest Progress line, pinned at the top: a slim bar that fills to its fraction, and the
/// step it names.
struct ChatProgressBar: View {
    let progress: ChatProgress

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 8) {
                if let step = progress.step {
                    Text(verbatim: step)
                        .lineLimit(1)
                        .truncationMode(.tail)
                        .id(step)
                        .transition(.opacity)
                }
                Spacer(minLength: 0)
                Text(progress.count)
                    .monospacedDigit()
                    .foregroundStyle(Theme.faint)
                    .contentTransition(reduceMotion ? ContentTransition.opacity : ContentTransition.numericText())
            }
            .font(.caption)
            .foregroundStyle(Theme.muted)
            ZStack(alignment: .leading) {
                Rectangle().fill(Theme.hair)
                Rectangle()
                    .fill(Theme.accent)
                    .scaleEffect(x: progress.fraction, y: 1, anchor: .leading)
            }
            .frame(height: 3)
            .clipShape(Capsule())
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 6)
        // The fill eases into its new length a little slower than an entry springs in, so the
        // eye reads it as progress, not as a jump.
        .animation(reduceMotion ? .easeInOut(duration: 0.2) : .spring(response: 0.5, dampingFraction: 0.9), value: progress)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Progress")
        .accessibilityValue(progress.step.map { progress.count + ", " + $0 } ?? progress.count)
        .accessibilityIdentifier("chat-progress")
    }
}

/// The plan the agent put up, as the transcript keeps it: a card with the plan in markdown.
/// While its prompt card asks to approve it, it folds to its first line, so the plan shows once.
struct ChatPlanCard: View {
    let text: String
    /// A plan prompt waits: the prompt card shows the plan.
    var waits = false

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    /// The person's own fold, which wins over the prompt's.
    @State private var folded: Bool?

    private var isFolded: Bool { folded ?? waits }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button { folded = !isFolded } label: {
                HStack(spacing: 6) {
                    Image(systemName: "list.bullet.clipboard").accessibilityHidden(true)
                    Text("Plan").font(.caption.weight(.semibold))
                    if isFolded, let firstLine {
                        Text(ChatText.markdown(firstLine))
                            .font(.caption)
                            .lineLimit(1)
                            .truncationMode(.tail)
                            .transition(.opacity)
                    }
                    Spacer(minLength: 0)
                    Image(systemName: "chevron.right")
                        .font(.caption2)
                        .rotationEffect(.degrees(!isFolded && !reduceMotion ? 90 : 0))
                        .accessibilityHidden(true)
                }
                .foregroundStyle(Theme.muted)
                .frame(minHeight: 32)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityValue(isFolded ? "Folded" : "Open")
            .accessibilityIdentifier("plan-card-fold")
            if !isFolded && !text.isEmpty {
                Text(ChatText.markdown(text))
                    .font(.callout)
                    .lineSpacing(3)
                    .textSelection(.enabled)
                    .padding(10)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(Theme.bg, in: RoundedRectangle(cornerRadius: 6))
                    .transition(AnyTransition.opacity.combined(with: .scale(scale: reduceMotion ? 1 : 0.98, anchor: .top)))
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Theme.wash, in: RoundedRectangle(cornerRadius: 8))
        .animation(chatMotion(reduceMotion), value: isFolded)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("plan-card")
    }

    /// The plan's first line, without its heading marks.
    private var firstLine: String? {
        guard let line = text.split(whereSeparator: \.isNewline).first else { return nil }
        let words = line.drop(while: { $0 == "#" || $0 == " " })
        return words.isEmpty ? nil : String(words)
    }
}
