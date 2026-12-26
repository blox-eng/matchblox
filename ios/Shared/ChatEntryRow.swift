import Foundation
import MatchbloxKit
import SwiftUI

/// One row of the chat: an entry, with its tool call's result folded in.
struct ChatRow: Identifiable {
    let entry: ChatEntry
    var result: ChatEntry?
    /// The first reply of a turn shows the agent's mark.
    var startsTurn = false

    var id: String { entry.id }

    /// The rows of a window: a result whose call is in the window folds into the call's row. A
    /// todo entry has no row: the pinned list shows where the list stands.
    static func rows(_ entries: [ChatEntry]) -> [ChatRow] {
        let calls = Set(entries.filter(\.isCall).compactMap { $0.extra["call"] })
        var results: [String: ChatEntry] = [:]
        for entry in entries where entry.kind == "result" {
            if let call = entry.extra["call"], calls.contains(call) { results[call] = entry }
        }
        var rows: [ChatRow] = []
        var previous: String?
        for entry in entries {
            if entry.kind == "todo" { continue }
            if entry.kind == "result", let call = entry.extra["call"], calls.contains(call) { continue }
            let result = entry.isCall ? entry.extra["call"].flatMap { results[$0] } : nil
            let startsTurn = entry.kind == "assistant" && (previous == nil || previous == "user" || previous == "message" || previous == "review" || previous == "divider")
            rows.append(ChatRow(entry: entry, result: result, startsTurn: startsTurn))
            previous = entry.kind
        }
        return rows
    }
}

private extension ChatEntry {
    var isCall: Bool { ["tool", "diff", "todo", "plan"].contains(kind) && extra["call"] != nil }
}

/// An entry as the chat draws it, by its kind.
struct ChatEntryRow: View {
    let row: ChatRow
    let agent: String?
    /// The word on an edit's row: "Applied" while the agent accepts edits.
    var editLabel = "Changed"
    /// A plan prompt waits, and its card shows the plan.
    var planWaits = false

    private var entry: ChatEntry { row.entry }

    var body: some View {
        switch entry.kind {
        case "user":
            ChatUserBubble(text: entry.text)
        case "message", "review":
            ChatMessageCard(entry: entry)
        case "assistant":
            VStack(alignment: .leading, spacing: 6) {
                if row.startsTurn, let agent {
                    ChatAgentMark(agent: agent)
                        .foregroundStyle(Theme.muted)
                        .accessibilityRepresentation { Text(AgentMark.name(agent) ?? agent) }
                }
                Text(ChatText.markdown(entry.text))
                    .font(.body)
                    .lineSpacing(3)
                    .textSelection(.enabled)
                cutLine
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        case "thinking":
            ChatFold(detail: entry.text) {
                Text("Thinking").font(.footnote)
            }
        case "tool", "diff":
            ChatFold(detail: entry.kind == "diff" ? entry.text : row.result?.text ?? "", error: failed) {
                HStack(spacing: 6) {
                    Text(entry.extra["name"] ?? "Tool").font(.footnote.weight(.semibold))
                    if let place = entry.extra["path"] ?? summary {
                        Text(place)
                            .font(.footnote.monospaced())
                            .lineLimit(1)
                            .truncationMode(.middle)
                    }
                    if entry.kind == "diff" {
                        Text(editLabel).font(.caption).foregroundStyle(Theme.faint)
                    }
                    if failed {
                        Image(systemName: "xmark.circle").font(.caption).accessibilityLabel("Failed")
                    }
                }
            }
        case "result":
            ChatFold(detail: entry.text, error: entry.extra["error"] == "true") {
                Text("Result").font(.footnote)
            }
        case "question":
            VStack(alignment: .leading, spacing: 6) {
                Text("Question").font(.caption.weight(.semibold)).foregroundStyle(Theme.muted)
                Text(entry.text).textSelection(.enabled)
            }
            .padding(12)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Theme.wash, in: RoundedRectangle(cornerRadius: 8))
        case "divider":
            HStack(spacing: 10) {
                Rectangle().fill(Theme.hair).frame(height: 1)
                Text(entry.text)
                    .font(.caption)
                    .foregroundStyle(Theme.muted)
                    .lineLimit(1)
                    .layoutPriority(1)
                Rectangle().fill(Theme.hair).frame(height: 1)
            }
            .accessibilityElement(children: .combine)
        case "plan":
            ChatPlanCard(text: entry.text, waits: planWaits)
        case "unknown":
            faint(entry.text.isEmpty ? "Couldn't read this entry" : entry.text)
        case "cut":
            faint("Cut: " + Self.size(entry.extra["cut"] ?? ""))
        default:
            // Kinds newer than this app.
            VStack(alignment: .leading, spacing: 4) {
                Text(ChatText.markdown(entry.text))
                    .font(.footnote)
                    .foregroundStyle(Theme.muted)
                    .textSelection(.enabled)
                cutLine
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private var failed: Bool { row.result?.extra["error"] == "true" }

    /// A call with no path names what it runs, as `npm test`.
    private var summary: String? {
        entry.kind == "tool" ? ChatText.toolSummary(entry.text, command: entry.extra["command"]) : nil
    }

    @ViewBuilder private var cutLine: some View {
        if let size = entry.extra["cut"] {
            faint("Cut: " + Self.size(size))
        }
    }

    private func faint(_ text: String) -> some View {
        Text(text)
            .font(.footnote)
            .foregroundStyle(Theme.faint)
            .frame(maxWidth: .infinity, alignment: .leading)
    }

    /// "3.1 MB" for "3100000".
    static func size(_ bytes: String) -> String {
        guard let count = Int64(bytes) else { return bytes }
        return ByteCountFormatter.string(fromByteCount: count, countStyle: .file)
    }
}

/// A message of the person's, on the right. One sent from here shows at once, faded with a
/// clock until the transcript has it, red with Retry when it did not go, and with a quiet line
/// when it went but the transcript does not have it yet.
/// A line another agent sent with `matchblox send`: who to whom, when, and the whole text. A
/// long one shows its first lines and opens in place.
/// A message from another agent, or a review the app sent: the builder's, set in from the
/// left as the builder's lines are.
struct ChatMessageCard: View {
    let entry: ChatEntry
    @State private var open = false

    private static let shownLines = 6
    private var review: Bool { entry.kind == "review" }
    private var text: String { review ? ChatText.reviewBody(entry.text) : entry.text }
    private var long: Bool { text.split(separator: "\n", omittingEmptySubsequences: false).count > Self.shownLines }

    private var time: String? {
        guard let raw = entry.extra["time"], let date = try? Date(raw, strategy: .iso8601) else { return nil }
        return date.formatted(date: .omitted, time: .shortened)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Image(systemName: review ? "checklist" : "arrow.left.arrow.right").font(.caption2)
                Text(review ? ChatText.reviewHeader(entry.extra) : ChatText.messageHeader(entry.extra))
                    .font(.caption.weight(.semibold))
                    .lineLimit(1)
                    .accessibilityIdentifier(review ? "chat-review-card" : "chat-message-card")
                if review, let against = entry.extra["against"], !against.isEmpty {
                    Text("against " + against).font(.caption2).lineLimit(1)
                }
                Spacer(minLength: 8)
                if let time { Text(time).font(.caption2).monospacedDigit() }
            }
            .foregroundStyle(Theme.muted)
            Text(text)
                .font(.callout)
                .lineSpacing(3)
                .lineLimit(open || !long ? nil : Self.shownLines)
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
            if long {
                Button(open ? "Show less" : "Show all") {
                    withAnimation(.snappy(duration: 0.25)) { open.toggle() }
                }
                .font(.caption.weight(.semibold))
                .buttonStyle(.plain)
                .foregroundStyle(Theme.accent)
            }
        }
        .padding(12)
        .background(Theme.wash, in: RoundedRectangle(cornerRadius: 12))
        .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(Theme.hair, lineWidth: 1))
        .padding(.leading, review ? 40 : 0)
    }
}

struct ChatUserBubble: View {
    let text: String
    var phase: ChatFeed.Sending.Phase? = nil
    var onRetry: () -> Void = {}

    var body: some View {
        VStack(alignment: .trailing, spacing: 6) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                if phase == .sending {
                    Image(systemName: "clock")
                        .font(.caption2)
                        .foregroundStyle(Theme.muted)
                        .accessibilityLabel("Sending")
                }
                Text(text)
                    .font(.body)
                    .lineSpacing(3)
                    .textSelection(.enabled)
            }
            .padding(12)
            .background(Theme.wash, in: RoundedRectangle(cornerRadius: 12))
            .overlay {
                if failure != nil { RoundedRectangle(cornerRadius: 12).strokeBorder(Theme.neg, lineWidth: 1) }
            }
            .opacity(phase == .sending ? 0.6 : 1)
            if let failure {
                Button(action: onRetry) {
                    HStack(spacing: 6) {
                        Text(failure)
                        Text("Retry").fontWeight(.semibold)
                    }
                    .font(.footnote)
                    .foregroundStyle(Theme.neg)
                    .frame(minHeight: 44)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityIdentifier("chat-retry")
            } else if case .unconfirmed(let words)? = phase {
                Text(words)
                    .font(.footnote)
                    .foregroundStyle(Theme.muted)
            }
        }
        .frame(maxWidth: .infinity, alignment: .trailing)
    }

    private var failure: String? {
        if case .failed(let words)? = phase { return words }
        return nil
    }
}

/// A compact line that opens on a tap to show more: thinking, a tool's result, a diff.
struct ChatFold<Label: View>: View {
    let detail: String
    var error = false
    @ViewBuilder var label: () -> Label

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var open = false

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Button {
                open.toggle()
            } label: {
                HStack(spacing: 6) {
                    label()
                    Spacer(minLength: 0)
                    if !detail.isEmpty {
                        Image(systemName: "chevron.right")
                            .font(.caption2)
                            .rotationEffect(.degrees(open && !reduceMotion ? 90 : 0))
                            .accessibilityHidden(true)
                    }
                }
                .frame(minHeight: 32)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(detail.isEmpty)
            .accessibilityAddTraits(open ? .isSelected : [])
            if open {
                Text(detail)
                    .font(.footnote.monospaced())
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(8)
                    .background(Theme.wash, in: RoundedRectangle(cornerRadius: 6))
                    .transition(.opacity)
            }
        }
        .foregroundStyle(error ? Theme.neg : Theme.muted)
        .animation(reduceMotion ? .easeInOut(duration: 0.2) : .easeOut(duration: 0.2), value: open)
    }
}

/// Three dots in the working colour, each lit in turn while the agent works; still, and all
/// lit, with Reduce Motion.
struct ChatWorkingDots: View {
    static let step = 0.4

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        Group {
            if reduceMotion {
                dots(lit: nil)
            } else {
                TimelineView(.periodic(from: .now, by: Self.step)) { context in
                    dots(lit: Int(context.date.timeIntervalSinceReferenceDate / Self.step) % 3)
                }
            }
        }
        .padding(.vertical, 6)
        .accessibilityElement()
        .accessibilityLabel("Working")
        .accessibilityIdentifier("chat-working")
    }

    private func dots(lit: Int?) -> some View {
        HStack(spacing: 6) {
            ForEach(0..<3, id: \.self) { i in
                DotView(dot: .works, size: 7)
                    .opacity(lit == nil || lit == i ? 1 : 0.3)
            }
        }
        .animation(.easeInOut(duration: 0.3), value: lit)
    }
}
