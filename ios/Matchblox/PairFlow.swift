import Foundation
import MatchbloxKit
import NIOSSH

enum PairOutcome: Sendable {
    case paired(Host)
    /// `retry` is true when the host did not answer at the address, or another machine answered: another address can help.
    case failed(String, retry: Bool = false)
}

enum PairFlow {
    /// gate pair refuses a request after 30 s, so a host that says nothing by now never will.
    private static let replyDeadline = Duration.seconds(45)

    static func run(_ draft: PairDraft, store: HostStore) async -> PairOutcome {
        let payload = draft.payload
        let label = payload.name
        let address = draft.address.trimmingCharacters(in: .whitespacesAndNewlines)

        let phoneKey: String
        do {
            phoneKey = try await Task.detached { try DeviceKey.openSSH(for: payload.hostkey) }.value
        } catch {
            return .failed(error.localizedDescription)
        }

        let oneTimeKey: NIOSSHPrivateKey
        do {
            oneTimeKey = try SSHKeys.oneTimeKey(seedBase64: payload.key)
        } catch {
            return .failed(Pairing.message(for: .malformed))
        }

        let session = SSHSession(
            host: address,
            port: draft.port,
            user: payload.user,
            key: oneTimeKey,
            hostKeyFingerprint: payload.hostkey
        )
        let output: AsyncStream<Data>
        do {
            output = try await session.open(command: "matchblox gate pair", pty: nil)
        } catch {
            return .failed(
                Pairing.message(for: error, host: label, address: address),
                retry: error == .unreachable || error == .hostKeyChanged
            )
        }

        let request = Pairing.requestLine(name: Pairing.cleanName(draft.phoneName), key: phoneKey)
        let reply: PairReply
        do {
            reply = try await exchange(request, over: session, output: output)
        } catch {
            let error = Pairing.refineNoReply(error, exitStatus: await session.exitStatus)
            await session.close()
            return .failed(
                Pairing.message(for: error, host: label),
                retry: error == .gateRefused
            )
        }
        await session.close()

        switch reply {
        case .ok:
            let host = Host(
                label: label,
                address: address,
                port: draft.port,
                user: payload.user,
                fingerprint: payload.hostkey
            )
            let stale: [Host]
            do {
                stale = try store.upsert(host)
            } catch {
                return .failed("This device could not save \(label). Free some space on this device, then run matchblox pair on \(label) again.")
            }
            for old in stale {
                try? DeviceKey.remove(host: old.fingerprint)
            }
            return .paired(host)
        case .failed(let refusal):
            return .failed(Pairing.message(for: refusal, host: label))
        }
    }

    private static func exchange(
        _ request: Data,
        over session: SSHSession,
        output: AsyncStream<Data>
    ) async throws(PairReplyError) -> PairReply {
        let deadline = Task {
            try? await Task.sleep(for: replyDeadline)
            await session.close()
        }
        defer { deadline.cancel() }
        await session.write(request)
        return try await Pairing.readReply(from: output)
    }
}
