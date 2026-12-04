import MatchbloxKit
import SwiftUI

/// A row's swipes, as in Mail. Right holds, and a full swipe holds; a held row lets go instead.
/// Left: `15 min` snoozes (a full swipe does it), `Snooze` offers each end, and `Kill` asks
/// first, naming the session and its machine: it is never a full swipe. VoiceOver has the same
/// acts as custom actions. Each act goes to the row's machine through the desk.
struct RowSwipes: ViewModifier {
    let row: NeedsYouModel.Row
    let model: NeedsYouModel
    let onResult: (SwipeResult) -> Void

    @State private var snoozing = false
    @State private var killing = false

    private var session: PhoneSession { row.session }
    private var held: Bool { session.group == "HELD" || session.word == "held" }

    @ViewBuilder
    func body(content: Content) -> some View {
        if session.headless || session.pane.isEmpty {
            content
        } else {
            content
                .swipeActions(edge: .leading, allowsFullSwipe: true) {
                    if held {
                        Button { letGo() } label: { Label("Let go", systemImage: "play") }
                            .tint(Theme.accent)
                    } else {
                        Button { hold() } label: { Label("Hold", systemImage: "pause") }
                            .tint(Theme.accent)
                    }
                }
                .swipeActions(edge: .trailing, allowsFullSwipe: true) {
                    Button { snooze(.quarter) } label: { Label(Snooze.quarter.label, systemImage: "moon.zzz") }
                        .tint(Theme.warn)
                    Button { snoozing = true } label: { Label("Snooze", systemImage: "clock") }
                        .tint(Theme.muted)
                    Button { killing = true } label: { Label("Kill", systemImage: "xmark") }
                        .tint(Theme.neg)
                }
                .confirmationDialog("Snooze \(session.name)", isPresented: $snoozing, titleVisibility: .visible) {
                    ForEach(Snooze.allCases, id: \.self) { end in
                        Button(end.label) { snooze(end) }
                    }
                    Button("Cancel", role: .cancel) {}
                }
                .confirmationDialog("Kill \(session.name) on \(session.host)?", isPresented: $killing, titleVisibility: .visible) {
                    Button("Kill", role: .destructive) { send(.kill(session), what: "kill", undo: nil) }
                    Button("Cancel", role: .cancel) {}
                }
                .accessibilityAction(named: held ? "Let go" : "Hold") {
                    if held { letGo() } else { hold() }
                }
                .accessibilityAction(named: "Snooze 15 min") { snooze(.quarter) }
                .accessibilityAction(named: "Snooze 1 h") { snooze(.hour) }
                .accessibilityAction(named: "Snooze until it asks again") { snooze(.asks) }
                .accessibilityAction(named: "Kill") { killing = true }
        }
    }

    private func hold() {
        send(.park(session, on: true), what: "hold", undo: "Held")
    }

    private func letGo() {
        send(.park(session, on: false), what: "let go", undo: nil)
    }

    /// A snooze on a row that was held already has no Undo: letting go would end the first hold
    /// too.
    private func snooze(_ end: Snooze) {
        let line = end == .asks ? "Snoozed until it asks" : "Snoozed \(end.label)"
        send(.snooze(session, end), what: "snooze", undo: held ? nil : line)
    }

    /// Sends the act on the row; with `undo`, a sent act shows that line with Undo, which lets
    /// the row go.
    private func send(_ act: PhoneAct, what: String, undo: String?) {
        let row = row
        let model = model
        let onResult = onResult
        Task { @MainActor in
            switch await model.send(act, for: row, what: what) {
            case .sent:
                if let undo { onResult(.undo(line: undo, row: row)) }
            case .gone:
                onResult(.refused("That session ended"))
            case .refused(let why):
                onResult(.refused(why))
            }
        }
    }
}

/// What a swipe's act came to, for home's bottom line.
enum SwipeResult: Equatable {
    /// Sent; `line` shows with Undo, which lets `row` go.
    case undo(line: String, row: NeedsYouModel.Row)
    case refused(String)
}

extension View {
    func rowSwipes(_ row: NeedsYouModel.Row, model: NeedsYouModel, onResult: @escaping (SwipeResult) -> Void) -> some View {
        modifier(RowSwipes(row: row, model: model, onResult: onResult))
    }
}
