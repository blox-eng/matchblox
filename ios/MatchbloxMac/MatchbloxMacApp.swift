import MatchbloxKit
import SwiftUI

@main
struct MatchbloxMacApp: App {
    var body: some Scene {
        WindowGroup("matchblox") {
            MacRoot(store: .standard)
        }
    }
}
