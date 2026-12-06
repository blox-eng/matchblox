import MatchbloxKit

/// On macOS Foundation has a `Host` too. The shared Pocket files mean matchblox's, and a name
/// declared in this module wins over both imports.
typealias Host = MatchbloxKit.Host
