/// A held belt key repeats as a keyboard's does: after `delay`, once each `interval`, until the
/// finger lifts. Only the keys that move or delete repeat; a key that acts once never does.
public enum KeyRepeat {
    public static let delay: Duration = .milliseconds(500)
    public static let interval: Duration = .milliseconds(100)

    private static let held: Set<String> = ["⌫", "←", "→", "↑", "↓"]

    public static func repeats(_ id: String) -> Bool { held.contains(id) }
}
