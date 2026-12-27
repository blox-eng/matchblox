import MatchbloxKit
import SwiftUI

/// The sidebar's Agent, Change and Ship sections, as `SessionSidebarModel` words them.
/// `handoff` sits under Agent. The next act is the one gold button, under Change; with no
/// `onNext` there is none. `onRetry` is set while the host's answer did not come.
struct SessionSidebarSections<Handoff: View>: View {
    let model: SessionSidebarModel
    /// The running agent's mark, before the Agent section's first line.
    var agentMark: String?
    var onNext: ((SessionSidebarModel.NextAct) -> Void)?
    var onRetry: (() -> Void)?
    @ViewBuilder var handoff: () -> Handoff

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            section(model.agent, mark: agentMark)
            handoff()
            Divider()
            section(model.change, mark: nil)
            if let onRetry {
                Button(action: onRetry) {
                    Text("Try again")
                        .frame(minHeight: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.borderless)
                .accessibilityIdentifier("chat-context-retry")
            }
            if let next = model.next, let onNext {
                HandoffGoldButton(title: next.title, id: "chat-context-next") { onNext(next) }
            }
            Divider()
            section(model.ship, mark: nil)
        }
    }

    private func section(_ section: SessionSidebarModel.Section, mark: String?) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(section.title).font(.headline).accessibilityAddTraits(.isHeader)
            ForEach(Array(section.lines.enumerated()), id: \.offset) { i, line in
                HStack(spacing: 6) {
                    if i == 0, let mark { ChatAgentMark(agent: mark) }
                    if let url = line.link {
                        Link(destination: url) {
                            Text(line.text)
                                .multilineTextAlignment(.leading)
                                .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                                .contentShape(Rectangle())
                        }
                    } else {
                        Text(line.text).foregroundStyle(Self.color(line.tone))
                    }
                }
                .font(line.isTitle ? .body : .footnote)
                .padding(.top, line.isTitle && i > 0 ? 8 : 0)
            }
        }
    }

    private static func color(_ tone: SessionSidebarModel.Line.Tone) -> Color {
        switch tone {
        case .plain: Theme.fg
        case .muted: Theme.muted
        case .warns: Theme.warn
        case .fails: Theme.neg
        }
    }
}
