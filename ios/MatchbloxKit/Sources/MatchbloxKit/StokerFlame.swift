import Foundation

/// How the stoker's head moves: one motion per state, none with Reduce Motion
/// (DESIGN.md §4, the stoker's head). The numbers are the approved canvas's.
public enum StokerFlame {
    public struct Motion: Equatable, Sendable {
        public enum Part: Equatable, Sendable { case flame, ember }
        public let part: Part
        public let from: Double
        public let to: Double
        /// Seconds for one breath out and back.
        public let period: Double
    }

    /// The flame's size against the full flame; 0 means no flame (the ember shows).
    public static func size(_ state: StokerFace.State) -> Double {
        switch state {
        case .rest: 0
        case .listen: 0.5
        case .work: 0.72
        case .speak: 0.9
        }
    }

    /// The one looping motion of a state. Speaking has none: it moves with each word.
    public static func motion(for state: StokerFace.State, reduceMotion: Bool) -> Motion? {
        guard !reduceMotion else { return nil }
        switch state {
        case .rest: return Motion(part: .ember, from: 0.55, to: 1, period: 4.2)
        case .listen: return Motion(part: .flame, from: 1, to: 1.04, period: 3.0)
        case .work: return Motion(part: .flame, from: 1, to: 1.07, period: 1.6)
        case .speak: return nil
        }
    }

    /// The flame's lift for a spoken word: a longer word lifts it more, at most 14 %.
    public static func wordPulse(length: Int, reduceMotion: Bool = false) -> Double {
        guard length > 0, !reduceMotion else { return 1 }
        return min(1.14, 1.02 + Double(length) * 0.004)
    }
}
