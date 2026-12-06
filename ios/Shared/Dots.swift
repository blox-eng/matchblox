import MatchbloxKit
import SwiftUI

// The island's dots, drawn the same in the island and in the app's loading screen.

extension IslandLook.Dot {
    var colour: Color {
        switch self {
        case .waits: Color(hex: 0xE2603D)
        case .works: Color(hex: 0xFFD58A)
        case .idle: Color(hex: 0x6D665B)
        case .done: Color(hex: 0x2E2A25)
        case .out: Tokens.night
        }
    }

    var glows: Bool { self == .waits || self == .works }

    /// What the dot says to VoiceOver.
    var spoken: String {
        switch self {
        case .waits: "needs you"
        case .works: "working"
        case .idle: "quiet"
        case .done: "turn ended"
        case .out: "stopped by a limit"
        }
    }
}

struct DotView: View {
    let dot: IslandLook.Dot
    let size: CGFloat

    var body: some View {
        Circle()
            .fill(dot.colour)
            .overlay {
                if dot == .done { Circle().strokeBorder(Tokens.muted.opacity(0.35), lineWidth: 1) }
            }
            .frame(width: size, height: size)
            .shadow(color: dot.glows ? dot.colour.opacity(0.7) : .clear, radius: dot.glows ? size * 0.5 : 0)
    }
}
