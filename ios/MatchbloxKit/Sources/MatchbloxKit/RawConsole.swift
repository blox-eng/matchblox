import Foundation

/// The home setting `Raw console`: a computer, a card, a buzz and the island open the
/// computer's console on its list, the old way. Off, nothing shows the console.
public struct RawConsole {
    private let defaults: UserDefaults
    private static let key = "pocket.rawConsole"

    public init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
    }

    public var on: Bool {
        get { defaults.bool(forKey: Self.key) }
        nonmutating set { defaults.set(newValue, forKey: Self.key) }
    }
}
