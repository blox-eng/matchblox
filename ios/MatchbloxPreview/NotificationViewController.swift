import MatchbloxKit
import SwiftUI
import UserNotifications
import UserNotificationsUI

/// The system supplies the registered actions and handles authentication.
final class NotificationViewController: UIViewController, UNNotificationContentExtension {
    private var host: UIHostingController<RequestPreview>?

    func didReceive(_ notification: UNNotification) {
        let content = notification.request.content
        let preview = (content.userInfo[BuzzPreview.key] as? String).flatMap(BuzzPreview.read)
        let root = RequestPreview(preview: preview, fallback: content.body)
        if let host {
            host.rootView = root
        } else {
            let child = UIHostingController(rootView: root)
            addChild(child)
            child.view.frame = view.bounds
            child.view.autoresizingMask = [.flexibleWidth, .flexibleHeight]
            view.addSubview(child.view)
            child.didMove(toParent: self)
            host = child
        }
        view.setNeedsLayout()
    }

    override func viewDidLayoutSubviews() {
        super.viewDidLayoutSubviews()
        guard let host, view.bounds.width > 0 else { return }
        let size = host.sizeThatFits(in: CGSize(width: view.bounds.width, height: .greatestFiniteMagnitude))
        if preferredContentSize != size { preferredContentSize = size }
    }
}

private struct RequestPreview: View {
    let preview: BuzzPreview?
    let fallback: String

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            if let preview {
                HStack(spacing: 8) {
                    DotView(dot: .waits, size: 9)
                    Text(preview.title).font(.headline).lineLimit(1)
                    if let asset = AgentMark.asset(preview.agent) {
                        Image(asset).renderingMode(.template).resizable().scaledToFit()
                            .frame(width: 16, height: 16)
                            .accessibilityLabel(AgentMark.name(preview.agent) ?? preview.agent)
                    }
                }
                if !preview.subtitle.isEmpty {
                    Text(preview.subtitle).foregroundStyle(Tokens.muted).lineLimit(1)
                }
                if !preview.lines.isEmpty {
                    Text(verbatim: preview.lines.joined(separator: "\n"))
                        .foregroundStyle(Tokens.muted)
                        .lineSpacing(3)
                        .lineLimit(11)
                        .truncationMode(.head)
                }
                Text(verbatim: preview.ask)
                    .fontWeight(.medium)
                    .foregroundStyle(Tokens.flameCore)
                    .padding(10)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(Tokens.wash)
                    .overlay(alignment: .leading) { Rectangle().fill(Tokens.accent).frame(width: 2) }
            } else {
                Text(verbatim: fallback)
            }
        }
        .font(.system(.footnote, design: .monospaced))
        .foregroundStyle(Tokens.fg)
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Tokens.bg)
    }
}
