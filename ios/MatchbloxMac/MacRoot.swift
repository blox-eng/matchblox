import MatchbloxKit
import SwiftUI

/// The pairing step until a machine is paired, then the window.
struct MacRoot: View {
    let store: HostStore
    @State private var hosts: [Host] = []

    var body: some View {
        Group {
            if hosts.isEmpty {
                MacPairView(store: store) { _ in hosts = store.real() }
            } else {
                Text("Paired: \(hosts.map(\.label).joined(separator: ", "))")
            }
        }
        .frame(minWidth: 720, minHeight: 440)
        .onAppear { hosts = store.real() }
    }
}
