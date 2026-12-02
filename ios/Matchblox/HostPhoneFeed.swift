import Foundation
import LocalAuthentication
import MatchbloxKit
import NIOSSH
import os

private let feedLog = Logger(subsystem: "matchblox", category: "phone")

/// A paired host's phone state: `matchblox serve --stdio` over SSH, which the host's gate runs
/// in phone mode for this device's key. A host Pocket reached before is tried again by the
/// console's rule (`QuietRetry`) for as long as the screen is open; a changed or refused key, or
/// a host never reached, stops the feed with the fix. A host with no phone mode ends the feed
/// with the side to update. Every feed opens its key with the one unlock of the screen (`SharedUnlock`).
actor HostPhoneFeed: PhoneFeed {
    static let command = "matchblox serve --stdio"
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
        var quiet = QuietRetry(reachedBefore: HostSight().reached(host.fingerprint))
        var seen: Date?
        while !Task.isCancelled {
            let key: NIOSSHPrivateKey
            do {
                key = try await unlocked()
            } catch {
                out.yield(.error(error is LAError ? Self.lockedLine : "The key of \(host.label) is still locked. Open its console to unlock it."))
                out.yield(.reaching(since: seen ?? Date(), says: true))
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
            var failure = ConnectFailure.closed("the stream ended")
            do {
                let input = try await session.open(command: Self.command, pty: nil)
                let phone = PhoneStream(input: input, write: { data in await session.write(data) })
                stream = phone
                for await event in phone.events() {
                    switch event {
                    case .outdated:
                        out.yield(event)
                        stream = nil
                        await session.close()
                        out.finish()
                        return
                    case .reaching:
                        break
                    case .state:
                        if !sawState {
                            var sight = HostSight()
                            sight.markSeen(host.fingerprint)
                        }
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
                failure = ConnectFailure.classify(error)
            }
            stream = nil
            await session.close()
            guard !Task.isCancelled else { break }
            // A stream that drew and lasted starts its tries over; a host that drops each stream
            // at once goes on to the longer waits, as the console does.
            if sawState, ContinuousClock.now - opened >= ReconnectDelay.steady {
                quiet = QuietRetry(reachedBefore: true)
            }
            switch quiet.next(after: failure, at: .now) {
            case .retry(let wait, let says):
                out.yield(.reaching(since: seen ?? Date(), says: says))
                try? await Task.sleep(for: wait)
            case .leave:
                out.yield(.error(Opening.feedStopLine(failure, host: host.label)))
                out.yield(.reaching(since: seen ?? Date(), says: true))
                out.finish()
                return
            }
        }
        out.finish()
    }

    private func unlocked() async throws -> NIOSSHPrivateKey {
        let fingerprint = host.fingerprint
        return try await unlock.open { DeviceKey.nioKey(try DeviceKey.load(host: fingerprint, context: $0)) }
    }
}
