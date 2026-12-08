import Foundation
import LocalAuthentication
import MatchbloxKit
import Network
import NIOSSH
import os
#if canImport(UIKit)
import UIKit
#endif

private let linkLog = Logger(subsystem: "matchblox", category: "link")

/// `matchblox serve --stdio` over SSH, which the host's gate runs in phone mode for this
/// device's key. Each open unlocks the key with the one unlock of every computer
/// (`SharedUnlock`) and dials a new connection.
actor SSHLinkTransport: LinkTransport {
    static let command = "matchblox serve --stdio"

    private let host: Host
    private let unlock: SharedUnlock<LAContext>
    private var session: SSHSession?
    /// Why the last open did not dial: the key stayed locked.
    private var locked: String?

    init(host: Host, unlock: SharedUnlock<LAContext>) {
        self.host = host
        self.unlock = unlock
    }

    func open() async throws(ConnectFailure) -> AsyncStream<Data> {
        await close()
        let fingerprint = host.fingerprint
        let key: NIOSSHPrivateKey
        do {
            key = try await unlock.open { DeviceKey.nioKey(try DeviceKey.load(host: fingerprint, context: $0)) }
        } catch {
            locked = error is LAError ? Opening.faceIDLine : Opening.keyLockedLine(host: host.label)
            throw .refused
        }
        locked = nil
        let session = SSHSession(host: host.address, port: host.port, user: host.user, key: key, hostKeyFingerprint: host.fingerprint)
        self.session = session
        do {
            return try await session.open(command: Self.command, pty: nil)
        } catch {
            linkLog.error("link failed: \(String(describing: error), privacy: .public)")
            throw ConnectFailure.classify(error)
        }
    }

    func stopLine(for failure: ConnectFailure) -> String? {
        failure == .refused ? locked : nil
    }

    func write(_ data: Data) async {
        await session?.write(data)
    }

    func close() async {
        await session?.close()
        session = nil
    }
}

/// A paired computer's one link: its Needs you feed and every session Pocket opens on it.
final class HostLink: PhoneFeed {
    let host: Host
    let core: HostLinkCore

    init(host: Host, unlock: SharedUnlock<LAContext>) {
        self.host = host
        core = HostLinkCore(transport: SSHLinkTransport(host: host, unlock: unlock), label: host.label, log: { line in linkLog.info("\(line, privacy: .public)") })
    }

    /// The feed, with the host marked seen at its first state.
    func events() -> AsyncStream<PhoneStream.Event> {
        let (events, out) = AsyncStream<PhoneStream.Event>.makeStream()
        let feed = core.feed()
        let fingerprint = host.fingerprint
        let task = Task {
            var sawState = false
            for await event in feed {
                if case .state = event, !sawState {
                    sawState = true
                    var sight = HostSight()
                    sight.markSeen(fingerprint)
                }
                out.yield(event)
            }
            out.finish()
        }
        out.onTermination = { _ in task.cancel() }
        return events
    }

    func send(_ act: PhoneAct, id: String) async -> Bool {
        await core.send(act, id: id)
    }
}

/// One link per paired computer, shared by Needs you and every session; one Face ID prompt
/// opens the keys of them all, and keeps the console's grace. A network that comes back
/// dials at once; Pocket in the background keeps its links for the grace.
@MainActor
final class Links {
    private let unlock = SharedUnlock<LAContext>(
        evaluate: {
            let context = LAContext()
            context.touchIDAuthenticationAllowableReuseDuration = 10
            _ = try await context.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: "Show what your agents need.")
            return context
        },
        invalidate: { $0.invalidate() }
    )
    private var byHost: [String: HostLink] = [:]
    /// The demo's in-process links, one per demo computer label (`desk`, `build-box`).
    private var demo: [String: HostLinkCore] = [:]
    private let path = NWPathMonitor()
    #if canImport(UIKit)
    private var background = UIBackgroundTaskIdentifier.invalid
    #endif
    private var graceEnd: Task<Void, Never>?

    init() {
        path.pathUpdateHandler = { [weak self] network in
            guard network.status == .satisfied else { return }
            Task { @MainActor in self?.pathSatisfied() }
        }
        path.start(queue: .main)
    }

    func link(_ host: Host) -> HostLink {
        if let link = byHost[host.fingerprint] { return link }
        let link = HostLink(host: host, unlock: unlock)
        byHost[host.fingerprint] = link
        return link
    }

    /// The link a session opens on: its computer's own, or the demo computer's in-process one.
    func core(_ host: Host, computer: String) -> HostLinkCore? {
        guard host.isDemo else { return link(host).core }
        #if os(iOS)
        if let core = demo[computer] { return core }
        guard let transport = DemoPaneStream.load(host: computer) else { return nil }
        let core = HostLinkCore(transport: transport, label: computer)
        demo[computer] = core
        return core
        #else
        return nil // the demo is Pocket's: its machine is an iOS library
        #endif
    }

    private var cores: [HostLinkCore] { byHost.values.map(\.core) + demo.values }

    /// Hangs up the links of computers that are no longer paired.
    func keep(_ hosts: [Host]) {
        let paired = Set(hosts.map(\.fingerprint))
        for (fingerprint, link) in byHost where !paired.contains(fingerprint) {
            byHost[fingerprint] = nil
            Task { await link.core.end() }
        }
        if !hosts.contains(where: \.isDemo) {
            for core in demo.values { Task { await core.end() } }
            demo = [:]
        }
        if hosts.allSatisfy(\.isDemo) {
            let unlock = unlock
            Task { await unlock.drop() }
        }
    }

    /// Pocket left or came back to the screen.
    func scene(active: Bool) {
        let unlock = unlock
        Task {
            if active { await unlock.returned() } else { await unlock.backgrounded() }
        }
        #if canImport(UIKit)
        if active { endBackground() } else { beginBackground() }
        #endif
        for core in cores {
            Task { await core.scene(active: active) }
        }
    }

    private func pathSatisfied() {
        for core in cores {
            Task { await core.pathSatisfied() }
        }
    }

    #if canImport(UIKit)
    /// Keeps Pocket running through the links' background grace, so they ping, then hang up.
    private func beginBackground() {
        guard background == .invalid else { return }
        background = UIApplication.shared.beginBackgroundTask(withName: "link") { [weak self] in
            MainActor.assumeIsolated { self?.endBackground() }
        }
        graceEnd = Task { [weak self] in
            try? await Task.sleep(for: LinkSchedule.backgroundGrace + .seconds(1))
            guard !Task.isCancelled else { return }
            self?.endBackground()
        }
    }

    private func endBackground() {
        graceEnd?.cancel()
        graceEnd = nil
        guard background != .invalid else { return }
        UIApplication.shared.endBackgroundTask(background)
        background = .invalid
    }
    #endif
}
