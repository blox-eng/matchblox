import Foundation
import LocalAuthentication
import MatchbloxKit
import Network
import NIOSSH
import os
import UIKit

private let linkLog = Logger(subsystem: "matchblox", category: "link")

/// `matchblox serve --stdio` over SSH, which the host's gate runs in phone mode for this
/// device's key. Each open unlocks the key with the one unlock of every computer
/// (`SharedUnlock`) and dials a new connection.
actor SSHLinkTransport: LinkTransport {
    static let command = "matchblox serve --stdio"
    /// Face ID was cancelled or failed: every feed stops with this line, and one Try again opens them all.
    static let lockedLine = "Face ID did not unlock, so your agents stay hidden."

    private let host: Host
    private let unlock: SharedUnlock<LAContext>
    private var session: SSHSession?
    /// Why the last open did not dial: the key stayed locked.
    private(set) var locked: String?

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
            locked = error is LAError ? Self.lockedLine : "The key of \(host.label) is still locked. Open its console to unlock it."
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
    private let transport: SSHLinkTransport

    init(host: Host, unlock: SharedUnlock<LAContext>) {
        self.host = host
        transport = SSHLinkTransport(host: host, unlock: unlock)
        core = HostLinkCore(transport: transport, label: host.label, log: { line in linkLog.info("\(line, privacy: .public)") })
    }

    /// The feed, with the locked key's own line, and the host marked seen at its first state.
    func events() -> AsyncStream<PhoneStream.Event> {
        let (events, out) = AsyncStream<PhoneStream.Event>.makeStream()
        let feed = core.feed()
        let transport = transport
        let fingerprint = host.fingerprint
        let task = Task {
            var sawState = false
            for await event in feed {
                switch event {
                case .error(let line):
                    let locked = await transport.locked
                    out.yield(.error(locked ?? line))
                case .state:
                    if !sawState {
                        sawState = true
                        var sight = HostSight()
                        sight.markSeen(fingerprint)
                    }
                    out.yield(event)
                default:
                    out.yield(event)
                }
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
    private let path = NWPathMonitor()
    private var background = UIBackgroundTaskIdentifier.invalid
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

    /// Hangs up the links of computers that are no longer paired.
    func keep(_ hosts: [Host]) {
        let paired = Set(hosts.map(\.fingerprint))
        for (fingerprint, link) in byHost where !paired.contains(fingerprint) {
            byHost[fingerprint] = nil
            Task { await link.core.end() }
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
        if active { endBackground() } else { beginBackground() }
        for link in byHost.values {
            Task { await link.core.scene(active: active) }
        }
    }

    private func pathSatisfied() {
        for link in byHost.values {
            Task { await link.core.pathSatisfied() }
        }
    }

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
}
