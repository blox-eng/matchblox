import MatchbloxKit
import SwiftUI

@main
struct MatchbloxMacApp: App {
    /// The links live as long as the app: closing and reopening the window keeps them.
    @State private var model = NeedsYouModel()

    var body: some Scene {
        // One window: a second would hold a second set of links to the same machines, and the
        // voice key would not know which window it speaks for.
        Window("matchblox", id: "main") {
            MacRoot(store: .standard, model: model)
        }
        // No title strip: the sidebar runs the window's full height, the traffic lights in it.
        .windowToolbarStyle(.unified(showsTitle: false))
    }
}
