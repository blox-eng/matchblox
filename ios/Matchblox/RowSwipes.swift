import MatchbloxKit
import SwiftUI

/// A row's swipes, as in Mail. Right holds, and a full swipe holds; a held row lets go instead.
/// Left: `15 min` snoozes (a full swipe does it), `Snooze` offers each end, and `Kill` asks
/// first, naming the session and its machine: it is never a full swipe. VoiceOver has the same
/// acts as custom actions. Each act goes to the row's machine through the desk. A dialog acts on
/// the agent it opened on: another agent that starts in the pane meanwhile is not the one named.
struct RowSwipes: ViewModifier {
    let row: NeedsYouModel.Row
    let model: NeedsYouModel
    let onResult: (SwipeResult) -> Void

    @State private var snoozing: PhoneSession?
    @State private var killing: PhoneSession?

    private var session: PhoneSession { row.session }
    private var held: Bool { Self.held(session) }

    private static func held(_ session: PhoneSession) -> Bool {
        session.group == "HELD" || session.word == "held"
    }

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
                    Button { snoozing = session } label: { Label("Snooze", systemImage: "clock") }
                        .tint(Theme.muted)
                    Button { killing = session } label: { Label("Kill", systemImage: "xmark") }
                        .tint(Theme.neg)
                }
                .confirmationDialog(
                    snoozing.map { "Snooze \($0.name)" } ?? "", isPresented: shown($snoozing), titleVisibility: .visible,
                    presenting: snoozing
                ) { asked in
                    ForEach(Snooze.allCases, id: \.self) { end in
                        Button(end.label) { snooze(end, asked) }
                    }
                    Button("Cancel", role: .cancel) {}
                }
                .confirmationDialog(
                    killing.map { "Kill \($0.name) on \($0.host)?" } ?? "", isPresented: shown($killing), titleVisibility: .visible,
                    presenting: killing
                ) { asked in
                    Button("Kill", role: .destructive) { send(.kill(asked), on: asked, what: "kill", undo: nil) }
                    Button("Cancel", role: .cancel) {}
                }
                #if DEBUG
                .task(id: killing?.id) { await DemoDesk.swapAgentUnder(killing) }
                #endif
                .accessibilityAction(named: held ? "Let go" : "Hold") {
                    if held { letGo() } else { hold() }
                }
                .accessibilityAction(named: "Snooze 15 min") { snooze(.quarter) }
                .accessibilityAction(named: "Snooze 1 h") { snooze(.hour) }
                .accessibilityAction(named: "Snooze until it asks again") { snooze(.asks) }
                .accessibilityAction(named: "Kill") { killing = session }
        }
    }

    /// A dialog is up while it holds the session it asks about.
    private func shown(_ asked: Binding<PhoneSession?>) -> Binding<Bool> {
        Binding { asked.wrappedValue != nil } set: { if !$0 { asked.wrappedValue = nil } }
    }

    private func hold() {
        send(.park(session, on: true), on: session, what: "hold", undo: "Held")
    }

    private func letGo() {
        send(.park(session, on: false), on: session, what: "let go", undo: nil)
    }

    /// A snooze on a row that was held already has no Undo: letting go would end the first hold
    /// too.
    private func snooze(_ end: Snooze, _ asked: PhoneSession? = nil) {
        let target = asked ?? session
        let line = end == .asks ? "Snoozed until it asks" : "Snoozed \(end.label)"
        send(.snooze(target, end), on: target, what: "snooze", undo: Self.held(target) ? nil : line)
    }

    /// Sends the act on `session`, the row's agent when the act was asked; with `undo`, a sent
    /// act shows that line with Undo, which lets that agent go.
    private func send(_ act: PhoneAct, on session: PhoneSession, what: String, undo: String?) {
        let row = NeedsYouModel.Row(link: row.link, session: session)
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
enum SwipeResult {
    /// Sent; `line` shows with Undo, which lets `row` go.
    case undo(line: String, row: NeedsYouModel.Row)
    case refused(String)
}

extension View {
    func rowSwipes(_ row: NeedsYouModel.Row, model: NeedsYouModel, onResult: @escaping (SwipeResult) -> Void) -> some View {
        modifier(RowSwipes(row: row, model: model, onResult: onResult))
    }
}
