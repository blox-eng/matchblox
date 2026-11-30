import Foundation
import XCTest
@testable import MatchbloxKit
import struct MatchbloxKit.Host

final class DemoHostTests: XCTestCase {
    private var directory: URL!

    override func setUpWithError() throws {
        directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
    }

    override func tearDownWithError() throws {
        try? FileManager.default.removeItem(at: directory)
    }

    private var file: URL { directory.appendingPathComponent("hosts.json") }

    private func real(_ fingerprint: String = "SHA256:a", address: String = "ws-1.local") -> Host {
        Host(label: "ws-1", address: address, port: 22, user: "builder", fingerprint: fingerprint)
    }

    func testADemoHostSavesAndLoads() throws {
        let store = HostStore(file: file)
        try store.upsert(.demo)

        XCTAssertEqual(store.all(), [.demo])
        XCTAssertTrue(store.all()[0].isDemo)
        let row = try JSONDecoder().decode([[String: JSONValue]].self, from: Data(contentsOf: file))
        XCTAssertEqual(Set(row[0].keys), ["label", "address", "port", "user", "fingerprint"])
    }

    /// The demo opens on Needs you, fed by its bundled phone state; its console is a tap away.
    func testOneDemoHostOpensNeedsYou() {
        XCTAssertEqual(Opening.first(hosts: [.demo]), .needsYou)
    }

    func testPairingARealHostRemovesTheDemo() throws {
        let store = HostStore(file: file)
        try store.upsert(.demo)
        let stale = try store.upsert(real())

        XCTAssertEqual(store.all(), [real()])
        XCTAssertEqual(stale, [])
    }

    func testTheDemoNeverMatchesARealHost() {
        XCTAssertFalse(real().isDemo)
        XCTAssertFalse(Host.demoFingerprint.hasPrefix("SHA256:"))
    }

    /// The demo is for a phone with no computer yet. Once a real host is paired, the demo is
    /// never offered again and never listed beside it as a machine.
    func testTheDemoDoesNotJoinARealHost() throws {
        let store = HostStore(file: file)
        try store.upsert(real(address: "this phone"))
        try store.upsert(.demo)

        XCTAssertEqual(store.all(), [real(address: "this phone")])
        XCTAssertFalse(store.offersDemo)
    }

    /// A phone that saved the demo beside a real host (the old home footer's `demo`) lists only the real host.
    func testAStoredDemoBesideARealHostIsGone() throws {
        let store = HostStore(file: file)
        try JSONEncoder().encode([real(), .demo]).write(to: file.creatingDirectory())

        XCTAssertEqual(store.all(), [real()])
        XCTAssertEqual(store.real(), [real()])
    }

    func testOnlyAnEmptyPhoneOffersTheDemo() throws {
        let store = HostStore(file: file)
        XCTAssertTrue(store.offersDemo)
        try store.upsert(.demo)
        XCTAssertFalse(store.offersDemo)
    }

    func testTheIslandAndPushSeeOnlyRealHosts() throws {
        let store = HostStore(file: file)
        try store.upsert(.demo)
        XCTAssertEqual(store.real(), [])
        try store.upsert(real())
        XCTAssertEqual(store.real(), [real()])
    }
}

private extension URL {
    func creatingDirectory() throws -> URL {
        try FileManager.default.createDirectory(at: deletingLastPathComponent(), withIntermediateDirectories: true)
        return self
    }
}

private enum JSONValue: Decodable {
    case text(String)
    case number(Int)

    init(from decoder: Decoder) throws {
        let value = try decoder.singleValueContainer()
        if let number = try? value.decode(Int.self) { self = .number(number) } else { self = .text(try value.decode(String.self)) }
    }
}
