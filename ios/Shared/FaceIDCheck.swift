import LocalAuthentication
import MatchbloxKit

/// The Face ID check before a send, an ok or a merge: the passcode stands in for a face, as it
/// does for every key of the app. On a Mac it is Touch ID, or the password.
struct FaceIDCheck: OwnerCheck {
    func check(_ reason: String) async -> Bool {
        let context = LAContext()
        defer { context.invalidate() }
        return (try? await context.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: reason)) ?? false
    }
}
