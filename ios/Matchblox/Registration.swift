import ActivityKit
import CryptoKit
import Foundation
import LocalAuthentication
import MatchbloxKit
import NIOSSH
import UIKit
import UserNotifications

/// The tokens iOS gives the app: the APNs device token (the buzz) and the push-to-start
/// token of the island. Both arrive some time after launch.
@MainActor
final class PushTokens {
    static let shared = PushTokens()

    /// The device token: the one kept from before until iOS gives this launch's.
    var device: String? = IslandSettings.keptDeviceToken
    var start: String?
    private var watching = false

    /// At launch: asks iOS for both tokens. Nothing here connects to a host.
    func begin() {
        guard !watching else { return }
        watching = true
        UIApplication.shared.registerForRemoteNotifications()
        Task {
            for await data in Activity<IslandAttributes>.pushToStartTokenUpdates {
                let token = hexToken(data)
                PushTokens.shared.start = token
                IslandSettings.keptStartToken = token
            }
        }
    }

    /// Waits a little for a token that has not come yet.
    func wait(_ token: KeyPath<PushTokens, String?>, for limit: Duration = .seconds(3)) async -> String? {
        let until = ContinuousClock.now + limit
        while self[keyPath: token] == nil, ContinuousClock.now < until {
            try? await Task.sleep(for: .milliseconds(100))
        }
        return self[keyPath: token]
    }
}

/// The X25519 key the buzz is sealed to. Made once, kept in the shared keychain group, where
/// the buzz extension opens buzzes with it.
enum NotifyKey {
    static let group = Bundle.main.object(forInfoDictionaryKey: "MatchbloxKeychainGroup") as? String
    private static let service = NotifyKeyItem.service
    private static let account = NotifyKeyItem.account

    static func publicKey() -> Data? {
        if let raw = Keychain.get(service: service, account: account, group: group),
           let key = try? Curve25519.KeyAgreement.PrivateKey(rawRepresentation: raw) {
            return key.publicKey.rawRepresentation
        }
        let key = Curve25519.KeyAgreement.PrivateKey()
        guard Keychain.set(key.rawRepresentation, service: service, account: account, group: group) else { return nil }
        return key.publicKey.rawRepresentation
    }
}

/// Registers the phone with a host for the buzz and, for the followed host, the island
/// (design 0010 §3.2). It runs only in the foreground, with a key that Face ID or the
/// passcode unlocked.
@MainActor
enum Registration {
    enum Failure: Error, CustomStringConvertible {
        case noDeviceToken, noNotifyKey, noGrant(String)

        var description: String {
            switch self {
            case .noDeviceToken: "iOS gave no device token yet"
            case .noNotifyKey: "the notification key could not be kept"
            case .noGrant(let kind): "the relay gave no grant for \(kind)"
            }
        }
    }

    private static let replyDeadline: Duration = .seconds(20)
    private static var asked = false

    /// The registration the phone would send this host now; nil with no device token.
    /// The channel is the one kept for this host, or "" when the relay has to make one.
    static func desired(for host: Host) async -> RegistrationRecord? {
        await askForAlerts()
        guard let device = await PushTokens.shared.wait(\.device),
              let notifyKey = NotifyKey.publicKey()
        else { return nil }
        let prefs = IslandSettings.prefs
        let followed = prefs.follow == host.fingerprint
        let island = RegistrationRecord.island(
            followed: followed,
            start: followed ? await PushTokens.shared.wait(\.start) : nil,
            kept: IslandSettings.keptStartToken,
            last: IslandSettings.record(host: host)?.island,
            channel: IslandSettings.channel(host: host)?.channel
        )
        return RegistrationRecord(deviceToken: device, notifyKey: notifyKey, buzz: prefs.buzzOn(host.fingerprint), island: island)
    }

    static func isNeeded(_ host: Host) async -> Bool {
        guard let want = await desired(for: host) else { return false }
        return RegistrationRecord.needed(last: IslandSettings.record(host: host), now: want)
    }

    /// Registers with one host: at an open always, as the reply brings the names of new
    /// sessions; otherwise when anything changed since the last registration with it.
    /// A host that is not followed gets no island, which clears it there.
    static func run(host: Host, key: NIOSSHPrivateKey, atOpen: Bool = false) async throws {
        guard var want = await desired(for: host) else { throw Failure.noDeviceToken }
        guard RegistrationRecord.needed(last: IslandSettings.record(host: host), now: want, atOpen: atOpen) else { return }
        try Task.checkCancellation()

        var grants = try await Attest.grants(items: Relay.items(deviceToken: want.deviceToken, startToken: want.island?.startToken))
        for item in Relay.items(deviceToken: want.deviceToken, startToken: want.island?.startToken)
        where grants[Relay.grantKey(item.kind, item.value)] == nil {
            throw Failure.noGrant(item.kind)
        }
        try Task.checkCancellation()
        if let island = want.island {
            let channel: ChannelGrant
            if let kept = IslandSettings.channel(host: host), kept.channel == island.channel, !island.channel.isEmpty {
                channel = kept
            } else {
                channel = try await Attest.channel()
                IslandSettings.setChannel(channel, host: host)
            }
            want.island?.channel = channel.channel
            grants[Relay.grantKey("channel", channel.channel)] = channel.grant
        }
        // An island of this host that is gone (swiped away, or ended by a new build) is
        // started again by the host only when the phone says so.
        let here = host8(host.fingerprint)
        let shows = Activity<IslandAttributes>.activities.contains {
            $0.attributes.host == here && $0.activityState == .active
        }
        want.island?.ended = !shows
        try Task.checkCancellation()

        let request = RegisterRequest(
            deviceToken: want.deviceToken,
            grants: grants,
            notifyKey: want.notifyKey,
            buzz: want.buzz,
            answers: true,
            island: want.island
        )
        let reply = try await exchange(request, host: host, key: key)
        IslandSettings.saveNames(IslandNames(sessions: reply.sessions, accounts: reply.accounts, machines: reply.machines), host: host)
        var kept = want
        kept.island?.ended = false  // a word of this open: the next comparison never counts it
        IslandSettings.setRecord(kept, host: host)
        islandLog.info("registered with \(host.label, privacy: .public)")
        if want.island == nil, let kept = IslandSettings.channel(host: host) {
            await dropChannel(kept, host: host)
        }
    }

    /// A host no longer followed keeps no channel: the relay deletes it, and the phone forgets
    /// it. A delete that may go through later (a limit, the network) keeps it for the next
    /// registration to try again, unless the host was removed: then nothing would. Following
    /// the host again makes a new one.
    static func dropChannel(_ kept: ChannelGrant, host: Host, removed: Bool = false) async {
        do {
            try await Attest.deleteChannel(kept)
        } catch {
            islandLog.error("delete the channel of \(host.label, privacy: .public): \(String(describing: error), privacy: .public)")
            let forGood: Bool
            switch error {
            case Attest.Failure.relay(let status, _): forGood = IslandChange.forgetsChannel(refusedWith: status)
            case Attest.Failure.unsupported: forGood = true
            default: forGood = false
            }
            guard forGood || removed else { return }
        }
        IslandSettings.removeChannel(host: host)
    }

    /// After a console opens and its key is unlocked: the opened host, and the host that the
    /// default Follow (the host opened last) moved away from, with the same unlock. Errors are
    /// logged and never block the console.
    static func afterOpen(host: Host, key: NIOSSHPrivateKey, context: LAContext?, hosts: [Host]) async {
        guard !host.isDemo else { return }
        var prefs = IslandSettings.prefs
        let lost = prefs.opened(host.fingerprint)
        IslandSettings.prefs = prefs
        if lost != nil { IslandSettings.endStrayActivities() }
        do {
            try await run(host: host, key: key, atOpen: true)
            IslandSettings.clearFailure(host: host)
        } catch {
            islandLog.error("register with \(host.label, privacy: .public): \(String(describing: error), privacy: .public)")
            keep(error, host: host)
        }
        guard !Task.isCancelled, let lost, let context, let old = hosts.first(where: { $0.fingerprint == lost }) else { return }
        do {
            let oldKey = DeviceKey.nioKey(try DeviceKey.load(host: old.fingerprint, context: context))
            try await run(host: old, key: oldKey)
            IslandSettings.clearFailure(host: old)
        } catch {
            islandLog.error("register with \(old.label, privacy: .public): \(String(describing: error), privacy: .public)")
            keep(error, host: old)
        }
    }

    /// After a change of Follow or Buzz: one Face ID for all the hosts concerned. Answers the
    /// hosts it did not change, and the hosts a cancel kept it from trying.
    static func afterChange(hosts concerned: [Host]) async -> IslandChange {
        IslandSettings.endStrayActivities()
        var change = IslandChange()
        var due: [Host] = []
        for host in concerned where !host.isDemo {
            if await isNeeded(host) { due.append(host) }
        }
        guard !due.isEmpty else { return change }
        guard !Task.isCancelled else {
            change.untried = due
            return change
        }
        let context = LAContext()
        context.touchIDAuthenticationAllowableReuseDuration = 10
        do {
            try await context.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: "Change the island on your hosts.")
        } catch {
            // Still locked: each host changes at its next connect, or, if the app went to the
            // background, when it comes back.
            islandLog.info("the island change waits for the next connect")
            if Task.isCancelled { change.untried = due }
            return change
        }
        defer { context.invalidate() }
        for (i, host) in due.enumerated() {
            guard !Task.isCancelled else {
                change.untried.append(contentsOf: due[i...])
                break
            }
            do {
                let key = DeviceKey.nioKey(try DeviceKey.load(host: host.fingerprint, context: context))
                try await run(host: host, key: key)
                IslandSettings.clearFailure(host: host)
            } catch {
                islandLog.error("register with \(host.label, privacy: .public): \(String(describing: error), privacy: .public)")
                change.failed(host, error, cancelled: Task.isCancelled)
                keep(error, host: host)
            }
        }
        return change
    }

    /// Keeps why a registration failed, for the Island screen. A cancel is no failure: the app
    /// went to the background, or a newer change took over.
    private static func keep(_ error: Error, host: Host) {
        guard !Task.isCancelled, !(error is CancellationError) else { return }
        IslandSettings.setFailure(failure(error, at: .now), host: host)
    }

    static func failure(_ error: Error, at now: Date) -> RegistrationFailure {
        switch error {
        case Failure.noDeviceToken: RegistrationFailure(.noDeviceToken, at: now)
        case Failure.noNotifyKey: RegistrationFailure(.noNotifyKey, at: now)
        case Failure.noGrant(let kind): RegistrationFailure(.noGrant, detail: kind, at: now)
        case Attest.Failure.unsupported: RegistrationFailure(.noAppAttest, at: now)
        case Attest.Failure.relay: RegistrationFailure(.relay, detail: String(describing: error), at: now)
        case Attest.Failure.badReply: RegistrationFailure(.relayReply, at: now)
        default: RegistrationFailure.connect(error, at: now)
        }
    }

    private static func askForAlerts() async {
        guard !asked else { return }
        asked = true
        let center = UNUserNotificationCenter.current()
        guard await center.notificationSettings().authorizationStatus == .notDetermined else { return }
        _ = try? await center.requestAuthorization(options: [.alert, .sound, .badge])
    }

    /// The ssh exchange closes at once when its task is cancelled (the app went to the background).
    private static func exchange(_ request: RegisterRequest, host: Host, key: NIOSSHPrivateKey) async throws -> RegisterReply {
        let session = SSHSession(host: host.address, port: host.port, user: host.user, key: key, hostKeyFingerprint: host.fingerprint)
        return try await withTaskCancellationHandler {
            try await exchange(request, over: session)
        } onCancel: {
            Task { await session.close() }
        }
    }

    private static func exchange(_ request: RegisterRequest, over session: SSHSession) async throws -> RegisterReply {
        try Task.checkCancellation()
        let output = try await session.open(command: "matchblox push register", pty: nil)
        let deadline = Task {
            try? await Task.sleep(for: replyDeadline)
            await session.close()
        }
        defer {
            deadline.cancel()
            Task { await session.close() }
        }
        try Task.checkCancellation()
        await session.write(request.line)
        let reply = try await RegisterReply.read(from: output)
        try Task.checkCancellation()
        return reply
    }
}
