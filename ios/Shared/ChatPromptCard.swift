import MatchbloxKit
import SwiftUI

/// What the agent asks now, as a card in the chat: a permission, its questions, its plan, the
/// folder trust prompt or another menu, with its options in its own words. A tap answers at once,
/// and the card turns into the one line of the answer; an option that lets the agent run without
/// asking asks "Runs without asking. Send?" first, as the mode chip does. The text is the agent's:
/// it shows as text, and only the plan reads as markdown, whose web links open after a confirm.
struct ChatPromptCard: View {
    let prompt: PhonePrompt
    let phase: ChatFeed.PromptCard.Phase
    /// A menu's option, with the line the person typed for a typed option, and their confirm of
    /// an option that widens.
    var onChoose: (PhonePromptOption, String, _ confirmed: Bool) -> Void
    /// Every question's answer, at once.
    var onPick: ([PhoneChoice]) -> Void

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Namespace private var morph
    @FocusState private var focused: Bool
    /// A typed option waits for its line.
    @State private var typing: PhonePromptOption?
    /// A widening option waits for the person's confirm.
    @State private var widening: PhonePromptOption?
    @State private var line = ""
    /// The question on the card, its picks, and the questions whose "Other" line is open.
    @State private var step = 0
    @State private var picks: [Int: [Int]] = [:]
    @State private var others: [Int: String] = [:]
    @State private var taps = 0
    @State private var refusals = 0

    var body: some View {
        Group {
            if case .answering(let words) = phase {
                ChatChoiceRow(text: words, settled: false)
                    .matchedGeometryEffect(id: reduceMotion ? "row" : "morph", in: morph)
                    .transition(.opacity)
            } else {
                card
                    .matchedGeometryEffect(id: reduceMotion ? "card" : "morph", in: morph)
                    .transition(.opacity)
            }
        }
        .animation(motion, value: phase)
        .onChange(of: phase) { _, next in
            if case .failed = next { refusals += 1 }
        }
        #if os(iOS)
        .sensoryFeedback(.impact(weight: .light), trigger: taps)
        .sensoryFeedback(.error, trigger: refusals)
        #endif
    }

    /// The chat's one motion: a spring, and with Reduce Motion a cross-fade.
    private var motion: Animation {
        reduceMotion ? .easeInOut(duration: 0.2) : .spring(response: 0.35, dampingFraction: 0.85)
    }

    /// The next step comes in from the trailing edge; with Reduce Motion it fades in.
    private var forward: AnyTransition {
        reduceMotion ? .opacity : .asymmetric(
            insertion: .move(edge: .trailing).combined(with: .opacity),
            removal: .move(edge: .leading).combined(with: .opacity)
        )
    }

    private var failure: String? {
        if case .failed(let words) = phase { return words }
        return nil
    }

    private var card: some View {
        VStack(alignment: .leading, spacing: 10) {
            header
            if prompt.kind == "question" {
                questionBody
            } else {
                menuBody
            }
            if let failure {
                Text(failure)
                    .font(.footnote)
                    .foregroundStyle(Theme.neg)
                    .accessibilityIdentifier("prompt-failed")
            }
            if !prompt.answerable {
                Text("Answer this in the terminal.")
                    .font(.footnote)
                    .foregroundStyle(Theme.muted)
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Theme.wash, in: RoundedRectangle(cornerRadius: 8))
        .overlay {
            if failure != nil {
                RoundedRectangle(cornerRadius: 8).strokeBorder(Theme.neg, lineWidth: 1).allowsHitTesting(false)
            }
        }
        .keyframeAnimator(initialValue: CGFloat.zero, trigger: refusals) { content, x in
            content.offset(x: x)
        } keyframes: { _ in
            // A refused answer shakes the card twice, firmly, and it comes to rest where it was.
            KeyframeTrack {
                CubicKeyframe(reduceMotion ? 0 : 6, duration: 0.08)
                CubicKeyframe(reduceMotion ? 0 : -5, duration: 0.09)
                CubicKeyframe(reduceMotion ? 0 : 3, duration: 0.09)
                CubicKeyframe(0, duration: 0.1)
            }
        }
        .disabled(!prompt.answerable)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("prompt-card")
    }

    private var header: some View {
        HStack(spacing: 6) {
            Image(systemName: symbol).accessibilityHidden(true)
            Text(heading)
        }
        .font(.caption.weight(.semibold))
        .foregroundStyle(Theme.muted)
    }

    private var heading: String {
        switch prompt.kind {
        case "permission": prompt.tool.isEmpty ? "Permission" : "Permission · " + prompt.tool
        case "question": prompt.questions.count > 1 ? "Question \(step + 1) of \(prompt.questions.count)" : "Question"
        case "plan": "Plan"
        case "trust": "Trust this folder"
        default: "Choose"
        }
    }

    private var symbol: String {
        switch prompt.kind {
        case "permission": "hand.raised"
        case "question": "questionmark.bubble"
        case "plan": "list.bullet.clipboard"
        case "trust": "folder.badge.questionmark"
        default: "list.bullet"
        }
    }

    // MARK: A menu: a permission, the plan, the trust prompt or another

    @ViewBuilder private var menuBody: some View {
        if prompt.kind == "plan", !prompt.plan.isEmpty {
            Text(ChatText.markdown(prompt.plan))
                .font(.callout)
                .lineSpacing(3)
                .textSelection(.enabled)
                .padding(10)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Theme.bg, in: RoundedRectangle(cornerRadius: 6))
        }
        if !prompt.detail.isEmpty {
            Text(prompt.detail)
                .font(.footnote.monospaced())
                .textSelection(.enabled)
                .padding(8)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Theme.bg, in: RoundedRectangle(cornerRadius: 6))
        }
        if !prompt.title.isEmpty {
            Text(prompt.title).font(.headline)
        }
        if let typing {
            typedLine(typing)
                .transition(forward)
        } else {
            VStack(spacing: 6) {
                ForEach(prompt.options, id: \.n) { option in
                    optionButton(option.text, typed: option.typed, id: "prompt-option-\(option.n)") {
                        if option.typed {
                            withAnimation(motion) { typing = option }
                        } else if option.widens {
                            widening = option
                        } else {
                            taps += 1
                            onChoose(option, "", false)
                        }
                    }
                }
            }
            .transition(.opacity)
            .confirmationDialog(PhonePromptOption.widenQuestion, isPresented: Binding {
                widening != nil
            } set: { shown in
                if !shown { widening = nil }
            }, titleVisibility: .visible, presenting: widening) { option in
                Button("Send") {
                    taps += 1
                    onChoose(option, "", true)
                }
                Button("Cancel", role: .cancel) {}
            } message: { option in
                Text(option.text)
            }
        }
    }

    private func typedLine(_ option: PhonePromptOption) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(option.text)
                .font(.footnote)
                .foregroundStyle(Theme.muted)
            TextField("What should it do instead?", text: $line, axis: .vertical)
                .textFieldStyle(.roundedBorder)
                .lineLimit(1...4)
                .focused($focused)
                .accessibilityIdentifier("prompt-typed")
            HStack {
                Button("Back") {
                    withAnimation(motion) { typing = nil }
                    line = ""
                }
                .frame(minHeight: 44)
                Spacer()
                Button("Send") {
                    taps += 1
                    onChoose(option, line, false)
                }
                .buttonStyle(.borderedProminent)
                .tint(Theme.accent)
                .disabled(line.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                .accessibilityIdentifier("prompt-send")
            }
        }
        .onAppear { focused = true }
    }

    // MARK: Questions, one at a time, sent at once

    @ViewBuilder private var questionBody: some View {
        if prompt.questions.indices.contains(step) {
            let question = prompt.questions[step]
            VStack(alignment: .leading, spacing: 8) {
                Text(question.question).font(.headline)
                if question.multiSelect {
                    Text("Choose any").font(.caption).foregroundStyle(Theme.muted)
                }
                VStack(spacing: 6) {
                    ForEach(Array(question.options.enumerated()), id: \.offset) { index, option in
                        let n = index + 1
                        let picked = picks[step]?.contains(n) == true
                        optionButton(option.label, detail: option.description, selected: question.multiSelect ? picked : nil,
                                     id: "prompt-option-\(n)") {
                            toggle(n, multi: question.multiSelect)
                        }
                    }
                    if prompt.typed {
                        optionButton("Other", typed: true, selected: question.multiSelect ? others[step] != nil : nil, id: "prompt-other") {
                            toggleOther(multi: question.multiSelect)
                        }
                    }
                }
                if others[step] != nil {
                    TextField("Your answer", text: Binding {
                        others[step] ?? ""
                    } set: {
                        others[step] = $0
                    }, axis: .vertical)
                    .textFieldStyle(.roundedBorder)
                    .lineLimit(1...4)
                    .focused($focused)
                    .onAppear { focused = true }
                    .accessibilityIdentifier("prompt-other-text")
                }
                HStack {
                    if step > 0 {
                        Button("Back") { withAnimation(motion) { step -= 1 } }
                            .frame(minHeight: 44)
                    }
                    Spacer()
                    if question.multiSelect || others[step] != nil {
                        Button(step == prompt.questions.count - 1 ? "Send answer" : "Next") { advance() }
                            .buttonStyle(.borderedProminent)
                            .tint(Theme.accent)
                            .disabled(!answered(step))
                            .accessibilityIdentifier("prompt-next")
                    }
                }
            }
            .id(step)
            .transition(forward)
        }
    }

    /// A single choice answers its question and moves on; on the last question it sends.
    private func toggle(_ n: Int, multi: Bool) {
        if multi {
            let now = picks[step] ?? []
            picks[step] = now.contains(n) ? now.filter { $0 != n } : (now + [n]).sorted()
            taps += 1
        } else {
            picks[step] = [n]
            others[step] = nil
            advance()
        }
    }

    /// "Other" opens a line; in a single choice it takes the place of the pick.
    private func toggleOther(multi: Bool) {
        if others[step] == nil {
            others[step] = ""
            if !multi { picks[step] = [] }
        } else {
            others[step] = nil
        }
        taps += 1
    }

    private func typedAnswer(_ index: Int) -> String? {
        let text = others[index]?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        return text.isEmpty ? nil : text
    }

    private func answered(_ index: Int) -> Bool {
        let question = prompt.questions[index]
        let count = (picks[index]?.count ?? 0) + (typedAnswer(index) == nil ? 0 : 1)
        return question.multiSelect ? count >= 1 : count == 1
    }

    private func advance() {
        taps += 1
        if step < prompt.questions.count - 1 {
            withAnimation(motion) { step += 1 }
            return
        }
        onPick(prompt.questions.indices.map { PhoneChoice(picks: picks[$0] ?? [], text: typedAnswer($0)) })
    }

    private func optionButton(
        _ text: String, detail: String? = nil, typed: Bool = false, selected: Bool? = nil, id: String,
        action: @escaping () -> Void
    ) -> some View {
        Button(action: action) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                if let selected {
                    Image(systemName: selected ? "checkmark.square.fill" : "square")
                        .foregroundStyle(selected ? Theme.accent : Theme.muted)
                        .contentTransition(.symbolEffect(.replace))
                        .accessibilityHidden(true)
                }
                VStack(alignment: .leading, spacing: 2) {
                    Text(text)
                    if let detail, !detail.isEmpty {
                        Text(detail).font(.footnote).foregroundStyle(Theme.muted)
                    }
                }
                Spacer(minLength: 0)
                if typed {
                    Image(systemName: "square.and.pencil")
                        .foregroundStyle(Theme.muted)
                        .accessibilityHidden(true)
                }
            }
            .multilineTextAlignment(.leading)
            .padding(.horizontal, 12)
            .padding(.vertical, 10)
            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(ChatOptionStyle(still: reduceMotion))
        .accessibilityAddTraits(selected == true ? .isSelected : [])
        .accessibilityIdentifier(id)
    }
}

/// An option of a prompt: it gives under the finger at once, before any reply.
private struct ChatOptionStyle: ButtonStyle {
    let still: Bool

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .foregroundStyle(Theme.fg)
            .background(configuration.isPressed ? Theme.hair : Theme.bg, in: RoundedRectangle(cornerRadius: 6))
            .overlay { RoundedRectangle(cornerRadius: 6).strokeBorder(Theme.hair).allowsHitTesting(false) }
            .scaleEffect(configuration.isPressed && !still ? 0.98 : 1)
            .animation(.easeOut(duration: 0.1), value: configuration.isPressed)
    }
}

/// An answer to a prompt, in one line on the person's side: a clock until the agent's screen
/// takes it, then a tick.
struct ChatChoiceRow: View {
    let text: String
    let settled: Bool

    var body: some View {
        HStack(spacing: 6) {
            Image(systemName: settled ? "checkmark.circle.fill" : "clock")
                .foregroundStyle(settled ? Theme.accent : Theme.muted)
                .accessibilityHidden(true)
            Text(verbatim: "You chose " + text)
                .lineLimit(1)
                .truncationMode(.tail)
        }
        .font(.footnote)
        .frame(maxWidth: .infinity, alignment: .trailing)
    }
}
