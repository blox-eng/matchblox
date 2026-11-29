import Foundation
import LocalAuthentication
import MatchbloxKit
import NIOSSH
import os

private let feedLog = Logger(subsystem: "matchblox", category: "phone")

/// A paired host's phone state: `matchblox serve --stdio` over SSH, which the host's gate runs
/// in phone mode for this device's key. A stream that drops says the host is asleep and opens
/// again by itself; a host with no phone mode ends the feed with its fallback. Every feed opens
/// its key with the one unlock of the screen (`SharedUnlock`).
actor HostPhoneFeed: PhoneFeed {
    static let command = "matchblox serve --stdio"
    /// The wait after a short session that keeps ending: the host is reached again, slowly.
    static let stoppedWait = Duration.seconds(30)
    /// Face ID was cancelled or failed: every feed stops with this line, and one Try again opens them all.
    static let lockedLine = "Face ID did not unlock, so your agents stay hidden."

    nonisolated let host: Host
    private let unlock: SharedUnlock<LAContext>
    private var stream: PhoneStream?

    init(host: Host, unlock: SharedUnlock<LAContext>) {
        self.host = host
        self.unlock = unlock
    }

    nonisolated func events() -> AsyncStream<PhoneStream.Event> {
        let (events, out) = AsyncStream<PhoneStream.Event>.makeStream()
        let task = Task { await self.run(out) }
        out.onTermination = { _ in task.cancel() }
        return events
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
                out.yield(.error(error is LAError ? Self.lockedLine : "The key of \(host.label) is still locked. Open its console to unlock it."))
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
        let fingerprint = host.fingerprint
        return try await unlock.open { DeviceKey.nioKey(try DeviceKey.load(host: fingerprint, context: $0)) }
    }
}
