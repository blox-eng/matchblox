import AppKit
import MatchbloxKit
import SwiftTerm
import SwiftUI

/// The selected session's pane: SwiftTerm's Mac terminal, fed by the pane stream, its keys
/// sent to the agent.
struct MacTerminalView: NSViewRepresentable {
    let pane: MacPane

    func makeCoordinator() -> Coordinator { Coordinator(pane: pane) }

    func makeNSView(context: Context) -> TerminalView {
        let view = TerminalView(frame: .zero)
        view.terminalDelegate = context.coordinator
        view.font = NSFont.monospacedSystemFont(ofSize: 13, weight: .regular)
        pane.terminal = view
        // A first layout may not call sizeChanged: the pane opens at the size the view has then.
        DispatchQueue.main.async { context.coordinator.openIfSized(view) }
        return view
    }

    func updateNSView(_ view: TerminalView, context: Context) {
        if pane.terminal !== view { pane.terminal = view }
    }

    @MainActor
    final class Coordinator: NSObject, @preconcurrency TerminalViewDelegate {
        let pane: MacPane
        private var opened = false

        init(pane: MacPane) { self.pane = pane }

        func send(source: TerminalView, data: ArraySlice<UInt8>) {
            pane.send(Array(data))
        }

        func sizeChanged(source: TerminalView, newCols: Int, newRows: Int) {
            guard newCols > 0, newRows > 0 else { return }
            if opened {
                pane.resize(cols: newCols, rows: newRows)
            } else {
                opened = true
                pane.open(cols: newCols, rows: newRows)
            }
        }

        func openIfSized(_ view: TerminalView) {
            let terminal = view.getTerminal()
            guard !opened, terminal.cols > 0, terminal.rows > 0 else { return }
            opened = true
            pane.open(cols: terminal.cols, rows: terminal.rows)
        }

        func scrolled(source: TerminalView, position: Double) {}
        func requestOpenLink(source: TerminalView, link: String, params: [String: String]) {
            if let url = URL(string: link), ["http", "https"].contains(url.scheme) { NSWorkspace.shared.open(url) }
        }
        func clipboardCopy(source: TerminalView, content: Data) {
            guard let text = String(data: content, encoding: .utf8) else { return }
            NSPasteboard.general.clearContents()
            NSPasteboard.general.setString(text, forType: .string)
        }
        func setTerminalTitle(source: TerminalView, title: String) {}
        func hostCurrentDirectoryUpdate(source: TerminalView, directory: String?) {}
        func rangeChanged(source: TerminalView, startY: Int, endY: Int) {}
    }
}
