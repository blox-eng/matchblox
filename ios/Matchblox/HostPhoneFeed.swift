import Foundation
import LocalAuthentication
import MatchbloxKit
import NIOSSH
import os

private let feedLog = Logger(subsystem: "matchblox", category: "phone")

/// A paired host's phone state: `matchblox serve --stdio` over SSH, which the host's gate runs
/// in phone mode for this device's key. A stream that drops says the host is asleep and opens
/// again by itself; a host with no phone mode ends the feed with its fallback. The unlock keeps
/// the console's grace (`KeptUnlock`).
actor HostPhoneFeed: PhoneFeed {
    static let command = "matchblox serve --stdio"
    /// The wait after a short session that keeps ending: the host is reached again, slowly.
    static let stoppedWait = Duration.seconds(30)

    nonisolated let host: Host
    private var stream: PhoneStream?
    /// The unlock serves reconnects under the console's grace; past it Face ID asks again.
    private var unlock = KeptUnlock<LAContext> { $0.invalidate() }

    init(host: Host) {
        self.host = host
    }

    nonisolated func events() -> AsyncStream<PhoneStream.Event> {
        let (events, out) = AsyncStream<PhoneStream.Event>.makeStream()
        let task = Task {
            await self.run(out)
            await self.stop()
        }
        out.onTermination = { _ in task.cancel() }
        return events
    }

    /// Pocket left the screen: the unlock holds for `UnlockGrace.window`.
    func backgrounded() {
        unlock.backgrounded(at: .now)
    }

    /// Pocket is back: past the window the next connect asks Face ID again.
    func returned() {
        unlock.returned(at: .now)
    }

    /// The feed stopped, or its host was removed: the unlock goes with it.
    func stop() {
        unlock.drop()
    }

    func send(_ act: PhoneAct, id: String) async -> Bool {
        guard let stream else { return false }
        return await stream.send(act, id: id)
    }

    private func run(_ out: AsyncStream<PhoneStream.Event>.Continuation) async {
        var delay = ReconnectDelay()
        var seen: Date?
        while !Task.isCancelled {
            let key: NIOSSHPrivateKey
            do {
                key = try await unlocked()
            } catch {
                out.yield(.error("The key of \(host.label) is still locked. Open its console to unlock it."))
                out.yield(.asleep(since: seen ?? Date()))
                out.finish()
                return
            }
            let session = SSHSession(
                host: host.address,
                port: host.port,
                user: host.user,
                key: key,
                hostKeyFingerprint: host.fingerprint
            )
            let opened = ContinuousClock.now
            var sawState = false
            do {
                let input = try await session.open(command: Self.command, pty: nil)
                let phone = PhoneStream(input: input, write: { data in await session.write(data) })
                stream = phone
                for await event in phone.events() {
                    switch event {
                    case .fallback:
                        out.yield(event)
                        stream = nil
                        await session.close()
                        out.finish()
                        return
                    case .asleep:
                        break
                    case .state:
                        sawState = true
                        seen = Date()
                        out.yield(event)
                    default:
                        seen = Date()
                        out.yield(event)
                    }
                }
            } catch {
                feedLog.error("phone stream failed: \(String(describing: error), privacy: .public)")
            }
            stream = nil
            await session.close()
            guard !Task.isCancelled else { break }
            out.yield(.asleep(since: seen ?? Date()))
            switch delay.next(after: ContinuousClock.now - opened, sawOutput: sawState) {
            case .reconnect(let wait):
                try? await Task.sleep(for: wait)
            case .ended:
                try? await Task.sleep(for: .seconds(1))
            case .stop:
                delay = ReconnectDelay()
                try? await Task.sleep(for: Self.stoppedWait)
            }
        }
        out.finish()
    }

    private func unlocked() async throws -> NIOSSHPrivateKey {
        let context: LAContext
        if let kept = unlock.use(at: .now) {
            context = kept
        } else {
            context = LAContext()
            context.touchIDAuthenticationAllowableReuseDuration = 10
            _ = try await context.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: "Show what the agents of \(host.label) need.")
            unlock.keep(context)
        }
        return DeviceKey.nioKey(try DeviceKey.load(host: host.fingerprint, context: context))
    }
}
