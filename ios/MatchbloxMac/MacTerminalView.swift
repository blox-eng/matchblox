import AppKit
import MatchbloxKit
import SwiftTerm
import SwiftUI

/// The selected session's pane: SwiftTerm's Mac terminal, fed by the pane stream, its keys
/// sent to the agent.
struct MacTerminalView: NSViewRepresentable {
    let pane: MacPane
    var hidden = false

    func makeCoordinator() -> Coordinator { Coordinator(pane: pane) }

    func makeNSView(context: Context) -> TerminalView {
        let view = TerminalView(frame: .zero)
        view.terminalDelegate = context.coordinator
        view.font = NSFont.monospacedSystemFont(ofSize: 13, weight: .regular)
        view.nativeBackgroundColor = NSColor(Tokens.bg)
        view.nativeForegroundColor = NSColor(Tokens.fg)
        view.caretColor = NSColor(Tokens.accent)
        pane.terminal = view
        return view
    }

    func updateNSView(_ view: TerminalView, context: Context) {
        view.isHidden = hidden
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

        /// The pane opens at the first real size the window lays out. A view still at zero
        /// size reports a cell or two: a pane opened at that size drew nothing (the owner's
        /// dark pane, 0.1.0).
        func sizeChanged(source: TerminalView, newCols: Int, newRows: Int) {
            guard newCols >= Self.minCols, newRows >= Self.minRows else { return }
            if opened {
                pane.resize(cols: newCols, rows: newRows)
            } else {
                opened = true
                pane.open(cols: newCols, rows: newRows)
            }
        }

        static let minCols = 20
        static let minRows = 5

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
