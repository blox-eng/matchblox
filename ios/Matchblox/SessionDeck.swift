import MatchbloxKit
import SwiftUI

/// Pocket's list and its open session, laid out by `DeckLayout`. Wide (iPad): the list is a
/// sidebar, as in the Mac app, and ☰ folds it away. Narrow (iPhone): the session fills the
/// screen, and the list slides in over it from the left edge or ☰; a tap on its dimmed edge puts
/// it away. The list is one view in every layout, so it keeps its scroll and its dialogs.
struct SessionDeck<ListView: View, Pane: View>: View {
    let open: Bool
    @Binding var drawer: Bool
    @Binding var folded: Bool
    @ViewBuilder var list: ListView
    @ViewBuilder var pane: Pane

    @Environment(\.horizontalSizeClass) private var size
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    static var sideWidth: CGFloat { 340 }
    /// How far a pull from the left edge goes before the list comes.
    static var pull: CGFloat { 50 }

    var body: some View {
        GeometryReader { geo in
            let layout = DeckLayout.of(wide: size == .regular, open: open, drawer: drawer, folded: folded)
            let width = geo.size.width
            let listWidth = listWidth(layout, in: width)
            let wide = size == .regular
            ZStack(alignment: .topLeading) {
                paneArea
                    .environment(\.showSessions, { if wide { folded.toggle() } else { drawer = true } })
                    .frame(width: paneWidth(layout, in: width), height: geo.size.height)
                    .offset(x: layout == .side(open: open) ? Self.sideWidth + 1 : 0)
                    .accessibilityHidden(layout == .list || layout == .session(drawer: true))
                if case .side = layout {
                    Rectangle()
                        .fill(Theme.hair)
                        .frame(width: 1, height: geo.size.height)
                        .offset(x: Self.sideWidth)
                }
                if layout == .session(drawer: true) {
                    Color.black.opacity(0.45)
                        .ignoresSafeArea()
                        .onTapGesture { drawer = false }
                        .accessibilityLabel("Close sessions")
                        .accessibilityAddTraits(.isButton)
                        .transition(.opacity)
                }
                list
                    .frame(width: listWidth, height: geo.size.height)
                    .background(Theme.bg.ignoresSafeArea())
                    .offset(x: layout.showsList ? 0 : -listWidth - 1)
                    .shadow(color: .black.opacity(layout == .session(drawer: true) ? 0.5 : 0), radius: 16)
                    .accessibilityHidden(!layout.showsList)
                    .accessibilityAction(.escape) { drawer = false }
                if layout == .session(drawer: false) {
                    edge
                }
            }
            .animation(reduceMotion ? nil : .spring(duration: 0.3, bounce: 0.08), value: layout)
        }
        .onChange(of: open) { _, open in
            if !open { drawer = false }
        }
    }

    /// The list's width: the whole screen, a sidebar, or a drawer that leaves an edge of the
    /// session to tap.
    private func listWidth(_ layout: DeckLayout, in width: CGFloat) -> CGFloat {
        switch layout {
        case .list: width
        case .side, .folded: Self.sideWidth
        case .session: min(width * 0.86, 380)
        }
    }

    private func paneWidth(_ layout: DeckLayout, in width: CGFloat) -> CGFloat {
        if case .side = layout { return max(0, width - Self.sideWidth - 1) }
        return width
    }

    /// The open session, or on a wide screen with none open, the mark and what to do.
    @ViewBuilder private var paneArea: some View {
        if open {
            pane
        } else {
            VStack(spacing: 14) {
                Image("icon-four-red")
                    .resizable()
                    .frame(width: 64, height: 64)
                    .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
                    .accessibilityHidden(true)
                Text("Select a session")
                    .foregroundStyle(Theme.muted)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(Theme.bg.ignoresSafeArea())
        }
    }

    /// A strip down the left edge: a pull to the right brings the list in.
    private var edge: some View {
        Color.clear
            .frame(width: 20)
            .frame(maxHeight: .infinity)
            .contentShape(Rectangle())
            .gesture(
                DragGesture(minimumDistance: 10)
                    .onEnded { pull in
                        if pull.translation.width > Self.pull { drawer = true }
                    }
            )
            .accessibilityHidden(true)
    }
}

extension EnvironmentValues {
    /// Brings the list to the open session's screen, when a `SessionDeck` holds it.
    @Entry var showSessions: (() -> Void)? = nil
}
