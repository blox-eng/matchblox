import MatchbloxKit
import SwiftUI

/// A row's swipes, as in Mail. Right holds, and a full swipe holds; a held row lets go instead.
/// Left: `15 min` snoozes (a full swipe does it), `Snooze` offers each end, and `Kill` asks
/// first, naming the session and its machine: it is never a full swipe. VoiceOver has the same
/// acts as custom actions. Each act goes to the row's machine through the desk. A dialog acts on
/// the agent it opened on: another agent that starts in the pane meanwhile is not the one named.
/// The dialogs live on the list (`RowAskDialogs`), not on the row: the desk can move a row to
/// another group while a dialog is up, and the row is then a new view.
struct RowSwipes: ViewModifier {
    let row: NeedsYouModel.Row
    let model: NeedsYouModel
    let asks: RowAsks
    let onResult: (SwipeResult) -> Void

    private var session: PhoneSession { row.session }
    private var held: Bool { Self.held(session) }

    static func held(_ session: PhoneSession) -> Bool {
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
                    Button { asks.snoozing = row } label: { Label("Snooze", systemImage: "clock") }
                        .tint(Theme.muted)
                    Button { asks.killing = row } label: { Label("Kill", systemImage: "xmark") }
                        .tint(Theme.neg)
                }
                .accessibilityAction(named: held ? "Let go" : "Hold") {
                    if held { letGo() } else { hold() }
                }
                .accessibilityAction(named: "Snooze 15 min") { snooze(.quarter) }
                .accessibilityAction(named: "Snooze 1 h") { snooze(.hour) }
                .accessibilityAction(named: "Snooze until it asks again") { snooze(.asks) }
                .accessibilityAction(named: "Kill") { asks.killing = row }
        }
    }

    private func hold() {
        send(.park(session, on: true), what: "hold", undo: "Held")
    }

    private func letGo() {
        send(.park(session, on: false), what: "let go", undo: nil)
    }

    private func snooze(_ end: Snooze) {
        RowAct.snooze(end, row, model: model, onResult: onResult)
    }

    private func send(_ act: PhoneAct, what: String, undo: String?) {
        RowAct.send(act, row, what: what, undo: undo, model: model, onResult: onResult)
    }
}

/// The row a Snooze or Kill dialog asks about, as it was when the dialog opened.
@MainActor @Observable
final class RowAsks {
    var snoozing: NeedsYouModel.Row?
    var killing: NeedsYouModel.Row?
}

/// The Snooze and Kill dialogs of home's rows, on the list.
struct RowAskDialogs: ViewModifier {
    let asks: RowAsks
    let model: NeedsYouModel
    let onResult: (SwipeResult) -> Void

    func body(content: Content) -> some View {
        content
            .confirmationDialog(
                asks.snoozing.map { "Snooze \($0.session.name)" } ?? "", isPresented: shown(\.snoozing), titleVisibility: .visible,
                presenting: asks.snoozing
            ) { asked in
                ForEach(Snooze.allCases, id: \.self) { end in
                    Button(end.label) { RowAct.snooze(end, asked, model: model, onResult: onResult) }
                }
                Button("Cancel", role: .cancel) {}
            }
            .confirmationDialog(
                asks.killing.map { "Kill \($0.session.name) on \($0.session.host)?" } ?? "", isPresented: shown(\.killing),
                titleVisibility: .visible, presenting: asks.killing
            ) { asked in
                Button("Kill", role: .destructive) {
                    RowAct.send(.kill(asked.session), asked, what: "kill", undo: nil, model: model, onResult: onResult)
                }
                Button("Cancel", role: .cancel) {}
            }
            #if DEBUG
            .task(id: asks.killing?.id) { await DemoDesk.swapAgentUnder(asks.killing?.session) }
            #endif
    }

    /// A dialog is up while it holds the row it asks about.
    private func shown(_ key: ReferenceWritableKeyPath<RowAsks, NeedsYouModel.Row?>) -> Binding<Bool> {
        Binding { asks[keyPath: key] != nil } set: { if !$0 { asks[keyPath: key] = nil } }
    }
}

/// A row's act, sent through its link's desk.
@MainActor
enum RowAct {
    /// A snooze on a row that was held already has no Undo: letting go would end the first hold
    /// too.
    static func snooze(_ end: Snooze, _ row: NeedsYouModel.Row, model: NeedsYouModel, onResult: @escaping (SwipeResult) -> Void) {
        let line = end == .asks ? "Snoozed until it asks" : "Snoozed \(end.label)"
        send(.snooze(row.session, end), row, what: "snooze", undo: RowSwipes.held(row.session) ? nil : line,
             model: model, onResult: onResult)
    }

    /// Sends the act on the row's agent as it was when the act was asked; with `undo`, a sent
    /// act shows that line with Undo, which lets that agent go.
    static func send(_ act: PhoneAct, _ row: NeedsYouModel.Row, what: String, undo: String?,
                     model: NeedsYouModel, onResult: @escaping (SwipeResult) -> Void) {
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
    func rowSwipes(_ row: NeedsYouModel.Row, model: NeedsYouModel, asks: RowAsks,
                   onResult: @escaping (SwipeResult) -> Void) -> some View {
        modifier(RowSwipes(row: row, model: model, asks: asks, onResult: onResult))
    }

    func rowAskDialogs(_ asks: RowAsks, model: NeedsYouModel, onResult: @escaping (SwipeResult) -> Void) -> some View {
        modifier(RowAskDialogs(asks: asks, model: model, onResult: onResult))
    }
}
