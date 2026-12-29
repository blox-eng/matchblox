import MatchbloxKit
import SwiftUI

/// The sidebar's Agent, Change and Ship sections, as `SessionSidebarModel` words them.
/// `handoff` sits under Agent. The next act is the one gold button, and the other acts are plain
/// ones, each under the section it is about. `onQueue` puts the session in SHIP or takes it out,
/// and `note` is what came of the last act. `onRetry` is set while the host's answer did not come.
struct SessionSidebarSections<Handoff: View>: View {
    let model: SessionSidebarModel
    /// The running agent's mark, before the Agent section's first line.
    var agentMark: String?
    let onNext: (SessionSidebarModel.NextAct) -> Void
    var onQueue: ((Bool) -> Void)?
    var note: String?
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
            acts(ships: false)
            Divider()
            section(model.ship, mark: nil)
            acts(ships: true)
            if let on = model.queues, let onQueue {
                HandoffPlainButton(title: on ? "Add to SHIP" : "Take out of SHIP", id: "chat-context-queue") { onQueue(on) }
            }
            if let note {
                Text(note)
                    .font(.footnote)
                    .foregroundStyle(Theme.muted)
                    .accessibilityIdentifier("chat-context-note")
            }
        }
    }

    /// The buttons of one section: gold for the next act, plain for the others.
    @ViewBuilder private func acts(ships: Bool) -> some View {
        if let next = model.next, next.ships == ships {
            HandoffGoldButton(title: next.title, id: "chat-context-next") { onNext(next) }
        }
        ForEach(model.others.filter { $0.ships == ships }, id: \.self) { act in
            HandoffPlainButton(title: act.title, id: "chat-context-other") { onNext(act) }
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
