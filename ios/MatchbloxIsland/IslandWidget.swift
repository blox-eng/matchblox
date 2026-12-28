import ActivityKit
import MatchbloxKit
import SwiftUI
import WidgetKit

/// What one render of the island needs: the state, the face the setting picks, and the
/// names the phone keeps for the numbers.
struct IslandModel {
    let state: IslandState
    let face: Face
    let names: IslandNames
    /// The host's short name, or its 8 characters when the phone has none.
    let label: String
    let now: Date

    /// Nil on the face `nothing`: the widget URL and the buttons open nothing there.
    var link: URL? { IslandLook.link(state, face: face, names: names) }
}

/// Reads the Island setting and the names from the App Group, where the app keeps them.
/// A Live Activity does not draw again when these change: the app updates the activity.
enum IslandStore {
    static let appGroup = Bundle.main.object(forInfoDictionaryKey: "MatchbloxAppGroup") as? String ?? ""
    private static var defaults: UserDefaults { UserDefaults(suiteName: appGroup) ?? .standard }

    static var prefs: IslandPrefs {
        guard let data = defaults.data(forKey: IslandShelf.prefsKey),
              let prefs = try? JSONDecoder().decode(IslandPrefs.self, from: data)
        else { return IslandPrefs() }
        return prefs
    }

    static func names(host: String) -> IslandNames {
        guard let dir = FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: appGroup),
              let data = try? Data(contentsOf: dir.appendingPathComponent(IslandNames.fileName(host: host))),
              let names = try? JSONDecoder().decode(IslandNames.self, from: data)
        else { return IslandNames() }
        return names
    }

    static func label(host: String) -> String {
        defaults.string(forKey: IslandShelf.labelKey(host: host)) ?? host
    }

    /// The model of one render. `now` is the time of the render: the system renders again
    /// at the content's stale date, the end of a wait's break-through.
    static func model(_ state: IslandState, now: Date = .now) -> IslandModel {
        if IslandPreview.running { return IslandPreview.model(state, now: now) }
        let prefs = prefs
        let face = face(for: state, show: prefs.show, followed: IslandShelf.followed(prefs), now: now)
        return IslandModel(state: state, face: face, names: names(host: state.host), label: label(host: state.host), now: now)
    }
}

struct MatchbloxIslandActivity: Widget {
    var body: some WidgetConfiguration {
        ActivityConfiguration(for: IslandAttributes.self) { context in
            let m = IslandStore.model(context.state)
            LockFace(m)
                .activityBackgroundTint(Tokens.bg.opacity(0.78))
                .activitySystemActionForegroundColor(Tokens.fg)
                .widgetURL(m.link)
        } dynamicIsland: { context in
            let m = IslandStore.model(context.state)
            return DynamicIsland {
                // The Sessions face has no host line and no counts: its dots say it.
                DynamicIslandExpandedRegion(.leading) {
                    if m.face == .usage { HostLine(label: m.label).padding(.leading, 6) }
                }
                DynamicIslandExpandedRegion(.trailing) {
                    if m.face == .usage { UsageCounts(state: m.state).padding(.trailing, 6) }
                }
                DynamicIslandExpandedRegion(.bottom) {
                    switch m.face {
                    case .sessions: SessionsExpanded(m)
                    case .usage: UsageExpanded(m)
                    case .nothing: EmptyView()
                    }
                }
            } compactLeading: {
                // The dots on both faces.
                if m.face != .nothing { SessionsCompactLeading(m) }
            } compactTrailing: {
                switch m.face {
                case .sessions: SessionsCompactTrailing(m)
                case .usage: UsageCompactTrailing(m)
                case .nothing: EmptyView()
                }
            } minimal: {
                switch m.face {
                case .sessions: SessionsMinimal(m)
                case .usage: UsageMinimal(m)
                case .nothing: EmptyView()
                }
            }
            .widgetURL(m.link)
            .keylineTint(Tokens.accent)
        }
        // The Watch Smart Stack and CarPlay show the same activity, small.
        .supplementalActivityFamilies([.small])
    }
}

/// The lock screen: one face or the other; nothing for a host that is not followed. The Watch
/// Smart Stack and CarPlay draw the small Sessions face whatever the setting.
struct LockFace: View {
    let m: IslandModel
    @Environment(\.activityFamily) private var family
    init(_ m: IslandModel) { self.m = m }

    var body: some View {
        switch m.face {
        case .nothing: EmptyView()
        case _ where family == .small: SessionsSmall(m)
        case .sessions: SessionsLock(m)
        case .usage: UsageLock(m)
        }
    }
}

// MARK: shared pieces

/// Draws the first of `content`'s faces, from the fullest to the leanest, that is no taller than
/// `limit` points: the system cuts a taller activity. It takes the height of the face it draws.
struct FitsUnder<Content: View>: View {
    let limit: Double
    @ViewBuilder let content: () -> Content

    var body: some View {
        HeightLimit(limit: CGFloat(limit)) {
            ViewThatFits(in: .vertical) { content() }
        }
    }
}

/// Offers its one view at most `limit` points of height, however many the system offers.
private struct HeightLimit: Layout {
    let limit: CGFloat

    private func offer(_ proposal: ProposedViewSize) -> ProposedViewSize {
        ProposedViewSize(width: proposal.width, height: min(proposal.height ?? limit, limit))
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        subviews.first?.sizeThatFits(offer(proposal)) ?? .zero
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: bounds.origin, proposal: offer(proposal))
    }
}

enum IslandFont {
    static let mono = Font.system(size: 13, weight: .medium, design: .monospaced)
    static let monoSmall = Font.system(size: 12, weight: .medium, design: .monospaced)
    static let name = Font.system(size: 15, weight: .semibold)
    static let compact = Font.system(size: 12, weight: .medium)
}

/// `▰ ws-1`: the host, with its mark in the accent.
struct HostLine: View {
    let label: String
    var body: some View {
        (Text("▰ ").foregroundColor(Tokens.accent) + Text(label).foregroundColor(Tokens.fg))
            .font(IslandFont.mono)
            .lineLimit(1)
    }
}

extension Level {
    /// A bar's fill: the accent below 60 %, then warn and neg.
    var fill: Color {
        switch self {
        case .normal: Tokens.accent
        case .warn: Tokens.warn
        case .neg: Tokens.neg
        }
    }

    /// A percent: plain text below 60 %, else the colour of its bar.
    var text: Color { self == .normal ? Tokens.fg : fill }
}

@main
struct MatchbloxIslandBundle: WidgetBundle {
    var body: some Widget {
        MatchbloxIslandActivity()
    }
}
