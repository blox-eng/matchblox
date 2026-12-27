import MatchbloxKit
import SwiftUI

/// The review's four screens: the files, one hunk, a comment, Finish. Flat and calm, as the
/// console draws a review: the diff in the lit tokens, everything else in the console's.
struct ReviewScreens: View {
    let model: ReviewModel
    @Environment(\.colorScheme) private var scheme

    init(model: ReviewModel) {
        self.model = model
    }

    private var lit: LitColours { scheme == .light ? .light : .dark }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ReviewTopBar(model: model)
            switch model.phase {
            case .reading:
                ReviewNote(text: "reading \(model.card.name) on \(model.host.name)…", color: Theme.muted)
            case .failed(let why):
                ReviewNote(text: why, color: Theme.neg)
            case .ready:
                switch model.nav.screen {
                case .files: ReviewFilesView(model: model, lit: lit)
                case .hunks: ReviewHunkView(model: model, lit: lit)
                case .finish: ReviewFinishView(model: model, lit: lit)
                }
            }
            if let line = model.line {
                Text(line)
                    .font(.footnote)
                    .foregroundStyle(Theme.muted)
                    .padding(.horizontal, 16)
                    .padding(.vertical, 8)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(Theme.wash)
                    .accessibilityIdentifier("review-line")
            }
        }
        .background(Theme.bg.ignoresSafeArea())
    }
}

private struct ReviewTopBar: View {
    let model: ReviewModel

    var body: some View {
        HStack(spacing: 10) {
            Button { model.press(.back) } label: {
                Image(systemName: "chevron.left")
                    .font(.body.weight(.semibold))
                    .frame(width: 44, height: 44)
                    .contentShape(Rectangle())
            }
            .foregroundStyle(Theme.accent)
            .accessibilityLabel("Back")
            VStack(alignment: .leading, spacing: 2) {
                Text(model.card.name)
                    .font(.headline)
                    .foregroundStyle(Theme.fg)
                Text("\(title) · \(model.host.name)")
                    .font(.caption2)
                    .foregroundStyle(Theme.muted)
            }
            Spacer(minLength: 8)
        }
        .padding(.trailing, 16)
        .frame(minHeight: 52)
        .overlay(alignment: .bottom) { Theme.hair.frame(height: 1) }
    }

    private var title: String {
        switch model.nav.screen {
        case .files: return "review"
        case .hunks:
            guard let place = model.nav.cursor?.place else { return "review" }
            return "hunk \(place.index) of \(place.count)"
        case .finish: return "finish"
        }
    }
}

private struct ReviewNote: View {
    let text: String
    let color: Color

    var body: some View {
        Text(text)
            .foregroundStyle(color)
            .padding(20)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            .accessibilityIdentifier("review-note")
    }
}

/// `+212 −38` and five cells: ember for added lines, ash for removed ones.
private struct ReviewStat: View {
    let added: Int
    let removed: Int
    let cells: (added: Int, removed: Int)
    let lit: LitColours

    var body: some View {
        HStack(spacing: 6) {
            Text("+\(added)").foregroundStyle(Color(hex: lit.emberSign))
            Text("−\(removed)").foregroundStyle(Color(hex: lit.ashSign))
            HStack(spacing: 2) {
                ForEach(0..<5, id: \.self) { i in
                    RoundedRectangle(cornerRadius: 1.5)
                        .fill(fill(i))
                        .frame(width: 7, height: 7)
                }
            }
        }
        .font(.caption.monospacedDigit())
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("\(added) added, \(removed) removed")
    }

    private func fill(_ i: Int) -> Color {
        if i < cells.added { return Color(hex: lit.emberSign) }
        if i < cells.added + cells.removed { return Color(hex: lit.ashSign) }
        return Theme.hair
    }
}

// MARK: Files

private struct ReviewFilesView: View {
    let model: ReviewModel
    let lit: LitColours

    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 0) {
                if let shown = model.shown {
                    summary(shown)
                    ForEach(Array(shown.review.files.enumerated()), id: \.offset) { i, file in
                        row(file, at: i)
                    }
                }
            }
        }
        .scrollBounceBehavior(.basedOnSize)
    }

    private func summary(_ shown: ReviewBody) -> some View {
        let card = model.card
        let added = shown.review.files.reduce(0) { $0 + $1.added }
        let removed = shown.review.files.reduce(0) { $0 + $1.removed }
        return VStack(alignment: .leading, spacing: 6) {
            Text("\(plural(shown.review.commits.count, "commit")) · \(plural(shown.review.files.count, "file")) · against \(shown.against)")
                .foregroundStyle(Theme.fg)
            if !card.range.isEmpty {
                Text(card.range)
                    .font(.caption.monospaced())
                    .foregroundStyle(Theme.faint)
                    .accessibilityLabel("the change from \(card.base.prefix(7)) to \(card.head.prefix(7))")
                    .accessibilityIdentifier("review-range")
            }
            ReviewStat(added: added, removed: removed,
                       cells: ReviewFile(new: "", added: added, removed: removed).statCells(), lit: lit)
            if !card.why.isEmpty {
                Text("waits for  \(card.why.joined(separator: " · "))")
                    .font(.caption)
                    .foregroundStyle(Theme.warn)
            }
            if !shown.review.note.isEmpty {
                Text(shown.review.note)
                    .font(.caption)
                    .foregroundStyle(Theme.muted)
            }
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(alignment: .bottom) { Theme.hair.frame(height: 1) }
    }

    private func row(_ file: ReviewFile, at i: Int) -> some View {
        Button { model.open(file: i) } label: {
            VStack(alignment: .leading, spacing: 4) {
                Text(file.name)
                    .font(.callout.monospaced())
                    .foregroundStyle(file.hunks.isEmpty ? Theme.muted : Theme.fg)
                    .lineLimit(2)
                    .truncationMode(.head)
                HStack(spacing: 10) {
                    if let why = file.cannotDraw {
                        Text(why).foregroundStyle(Theme.faint)
                    } else {
                        ReviewStat(added: file.added, removed: file.removed, cells: file.statCells(), lit: lit)
                        Text(plural(file.hunks.count, "hunk")).foregroundStyle(Theme.faint)
                    }
                    if let comments = ReviewNav.commentWords(model.nav.commentCount(file: i)) {
                        Text(comments).foregroundStyle(Theme.accent)
                    }
                    if file.status != "modified" {
                        Text(file.status).foregroundStyle(Theme.faint)
                    }
                }
                .font(.caption)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
            .frame(maxWidth: .infinity, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(file.hunks.isEmpty)
        .overlay(alignment: .bottom) { Theme.hair.frame(height: 1) }
    }
}

private func plural(_ n: Int, _ word: String) -> String {
    n == 1 ? "1 \(word)" : "\(n) \(word)s"
}

// MARK: One hunk

private struct ReviewHunkView: View {
    let model: ReviewModel
    let lit: LitColours

    var body: some View {
        if let cursor = model.nav.cursor, let shown = cursor.current {
            ScrollViewReader { scroll in
                ScrollView {
                    VStack(alignment: .leading, spacing: 0) {
                        HStack {
                            Text(shown.file.name)
                                .font(.footnote.monospaced())
                                .foregroundStyle(Theme.fg)
                                .lineLimit(1)
                                .truncationMode(.head)
                            Spacer(minLength: 8)
                        }
                        .padding(.horizontal, 12)
                        .padding(.vertical, 8)
                        .contentShape(Rectangle())
                        .onTapGesture { model.dismiss() }
                        .id("top")
                        Text("⋯ line \(shown.hunk.newStart)\(shown.hunk.function.isEmpty ? "" : " · " + shown.hunk.function)")
                            .font(.caption.monospaced())
                            .foregroundStyle(Color(hex: lit.hunk))
                            .lineLimit(1)
                            .padding(.horizontal, 12)
                            .padding(.vertical, 6)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .background(Color(hex: lit.hunkRow))
                            .onTapGesture { model.dismiss() }
                        ForEach(Array(shown.hunk.lines.enumerated()), id: \.offset) { i, line in
                            let editing = model.nav.editing?.line == i
                            ReviewLineRow(line: line, chosen: cursor.span?.contains(i) == true, lit: lit,
                                          comments: model.nav.comments(under: i),
                                          marked: model.nav.isMarked(line: i))
                                .onTapGesture { model.tap(line: i) }
                            if editing {
                                ReviewCommentField(model: model, lit: lit)
                            }
                        }
                        // A tap off the lines closes the field unsaved. The field itself takes
                        // no tap gesture, so typing in it never closes it.
                        Color.clear
                            .frame(height: 160)
                            .contentShape(Rectangle())
                            .onTapGesture { model.dismiss() }
                    }
                }
                .onChange(of: cursor.place.index) { scroll.scrollTo("top", anchor: .top) }
            }
            .accessibilityAction(named: "Comment on the chosen line") { model.press(.comment) }
        }
    }
}

/// One line: two gutters, the sign, the code with its changed words lit; the chosen line has an
/// accent edge, a commented line a dot in its gutter, and its comment under it, as a pull
/// request shows one.
private struct ReviewLineRow: View {
    let line: ReviewLine
    let chosen: Bool
    let lit: LitColours
    /// The comments drawn under the line, but the one whose field is open.
    let comments: [ReviewComment]
    let marked: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .firstTextBaseline, spacing: 0) {
                Text(number(line.old))
                    .frame(width: 34, alignment: .trailing)
                Text(number(line.new))
                    .frame(width: 34, alignment: .trailing)
                Text(sign)
                    .foregroundStyle(signColor)
                    .frame(width: 18)
                code
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.trailing, 8)
            }
            .font(.system(size: 12.5, design: .monospaced))
            .foregroundStyle(numColor)
            .padding(.vertical, 2)
            .background(alignment: .leading) {
                HStack(spacing: 0) {
                    gutter.frame(width: 68)
                    row
                }
            }
            .overlay(alignment: .leading) {
                if chosen { Theme.accent.frame(width: 3) }
            }
            .overlay(alignment: .leading) {
                if marked {
                    Circle()
                        .fill(Theme.accent)
                        .frame(width: 5, height: 5)
                        .offset(x: 6)
                        .accessibilityHidden(true)
                }
            }
            ForEach(Array(comments.enumerated()), id: \.offset) { _, comment in
                Text(comment.end > comment.line ? comment.lines + " · " + comment.text : comment.text)
                    .font(.footnote)
                    .foregroundStyle(Color(hex: lit.syntaxComment))
                    .padding(.vertical, 6)
                    .padding(.leading, 70)
                    .padding(.trailing, 12)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(Color(hex: lit.hunkRow))
                    .overlay(alignment: .leading) {
                        Color(hex: lit.hunk).frame(width: 2).padding(.leading, 62)
                    }
            }
        }
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(chosen ? .isSelected : [])
        .accessibilityValue(marked ? "has a comment" : "")
    }

    private var sign: String {
        switch line.kind {
        case "add": "+"
        case "del": "−"
        default: " "
        }
    }

    private var row: Color {
        switch line.kind {
        case "add": Color(hex: lit.emberRow)
        case "del": Color(hex: lit.ashRow)
        default: .clear
        }
    }

    private var gutter: Color {
        switch line.kind {
        case "add": Color(hex: lit.emberGutter)
        case "del": Color(hex: lit.ashGutter)
        default: .clear
        }
    }

    private var numColor: Color {
        switch line.kind {
        case "add": Color(hex: lit.emberNum)
        case "del": Color(hex: lit.ashNum)
        default: Theme.faint
        }
    }

    private var signColor: Color {
        line.kind == "del" ? Color(hex: lit.ashSign) : Color(hex: lit.emberSign)
    }

    /// New code in the console's text, old code in ash; a changed word washed, bold in new code
    /// and struck in old code.
    private var code: Text {
        let old = line.kind == "del"
        var out = AttributedString()
        for piece in line.pieces {
            var part = AttributedString(piece.text.replacingOccurrences(of: "\t", with: "    "))
            part.foregroundColor = old ? Color(hex: lit.ashText) : Theme.fg
            if piece.marked && line.isChange {
                part.backgroundColor = Color(hex: old ? lit.ashWash : lit.emberWash)
                part.foregroundColor = Color(hex: old ? lit.ashWord : lit.emberWord)
                if old {
                    part.strikethroughStyle = .single
                } else {
                    part.inlinePresentationIntent = .stronglyEmphasized
                }
            }
            out += part
        }
        return Text(out)
    }

    private func number(_ n: Int) -> String { n > 0 ? String(n) : "" }
}

/// The comment field, in place under its line, the code still above it. ⏎ or Done saves; an
/// emptied comment is taken away; ✕, back or a tap off the lines closes it unsaved.
private struct ReviewCommentField: View {
    @Bindable var model: ReviewModel
    let lit: LitColours
    @FocusState private var focused: Bool

    private var isNew: Bool { model.nav.editing?.isNew ?? true }

    /// The lines the comment goes on, and while a second tap makes a range, that it does.
    private var place: String {
        guard let comment = model.nav.editing?.comment else { return "" }
        let lines = (comment.end > comment.line ? "Lines " : "Line ") + comment.lines
        return isNew && model.nav.ranges && model.draft.isEmpty ? lines + " · tap another line for a range" : lines
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(place)
                .font(.caption)
                .foregroundStyle(Theme.muted)
                .accessibilityIdentifier("review-comment-place")
            field
        }
        .padding(.leading, 70)
        .padding(.trailing, 8)
        .padding(.vertical, 6)
        .background(Color(hex: lit.hunkRow))
        .overlay(alignment: .top) { Theme.accent.frame(height: 1) }
        .disabled(model.busy)
        .onAppear { focused = true }
    }

    private var field: some View {
        HStack(spacing: 8) {
            TextField(isNew ? "Say it or type it" : "Empty takes it away", text: $model.draft)
                .focused($focused)
                .submitLabel(.done)
                .onSubmit { Task { await model.keep() } }
                .font(.footnote)
                .foregroundStyle(Theme.fg)
                .accessibilityIdentifier("review-comment")
            Button("Done") { Task { await model.keep() } }
                .font(.footnote.weight(.semibold))
                .foregroundStyle(Theme.accent)
                .accessibilityIdentifier("review-comment-done")
            Button { model.dismiss() } label: {
                Image(systemName: "xmark")
                    .font(.footnote)
                    .frame(width: 32, height: 32)
                    .contentShape(Rectangle())
            }
            .foregroundStyle(Theme.muted)
            .accessibilityLabel("Close without saving")
        }
    }
}

// MARK: Finish

private struct ReviewFinishView: View {
    @Bindable var model: ReviewModel
    let lit: LitColours

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                if let finish = model.finish {
                    if finish.comments.isEmpty {
                        Text("No comments kept at this head.")
                            .foregroundStyle(Theme.muted)
                    }
                    ForEach(Array(finish.comments.enumerated()), id: \.offset) { _, comment in
                        VStack(alignment: .leading, spacing: 4) {
                            Text(comment.place)
                                .font(.footnote.monospaced())
                                .foregroundStyle(Theme.accent)
                            Text(comment.code.trimmingCharacters(in: .whitespaces))
                                .font(.system(size: 12.5, design: .monospaced))
                                .foregroundStyle(Theme.muted)
                                .lineLimit(2)
                            Text(comment.text)
                                .foregroundStyle(Theme.fg)
                        }
                        .accessibilityElement(children: .combine)
                    }
                    if !finish.comments.isEmpty {
                        action(finish.sendLabel, color: Theme.accent) { Task { await model.send() } }
                            .accessibilityIdentifier("review-send")
                    }
                    Theme.hair.frame(height: 1)
                    if finish.asksConfirm {
                        TextField("type yes to discard them", text: $model.typed)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                            .padding(10)
                            .background(Theme.wash)
                            .overlay(RoundedRectangle(cornerRadius: 6).stroke(Theme.hair))
                            .foregroundStyle(Theme.fg)
                            .accessibilityIdentifier("review-yes")
                    }
                    action(finish.okLabel, color: finish.asksConfirm ? Theme.warn : Theme.fg) { Task { await model.ok() } }
                        .accessibilityIdentifier("review-ok")
                    Text(finish.okNote)
                        .font(.caption)
                        .foregroundStyle(Theme.faint)
                    if finish.canDismiss {
                        Button { Task { await model.dismissCard() } } label: {
                            Text("dismiss this card · the push still waits on \(model.host.name)")
                                .font(.footnote)
                                .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                                .contentShape(Rectangle())
                        }
                        .foregroundStyle(Theme.muted)
                        .accessibilityIdentifier("review-dismiss")
                    }
                } else {
                    Text("reading the comments…")
                        .foregroundStyle(Theme.muted)
                }
            }
            .padding(16)
        }
        .scrollBounceBehavior(.basedOnSize)
        .disabled(model.busy)
    }

    private func action(_ title: String, color: Color, run: @escaping () -> Void) -> some View {
        Button(action: run) {
            Text(title)
                .font(.body.weight(.semibold))
                .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                .padding(.horizontal, 12)
                .contentShape(Rectangle())
        }
        .foregroundStyle(color)
        .overlay(RoundedRectangle(cornerRadius: 6).stroke(Theme.hair))
    }
}
