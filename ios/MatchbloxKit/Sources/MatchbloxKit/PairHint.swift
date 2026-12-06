import Foundation

/// The line the Mac's pairing screen adds when the link names this Mac: it pairs with itself
/// over SSH, which needs Remote Login.
public enum PairHint {
    public static func remoteLogin(linkHost: String, localNames: [String]) -> String? {
        let host = bare(linkHost)
        guard !host.isEmpty, localNames.map(bare).contains(host) else { return nil }
        return "This Mac pairs with itself over SSH: turn on Remote Login in System Settings › General › Sharing."
    }

    /// A name without case, a trailing dot or a `.local` suffix.
    private static func bare(_ name: String) -> String {
        var name = name.lowercased()
        if name.hasSuffix(".") { name.removeLast() }
        if name.hasSuffix(".local") { name.removeLast(6) }
        return name
    }
}
