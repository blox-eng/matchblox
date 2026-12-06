import LocalAuthentication
import MatchbloxKit
import NIOSSH
import os
import UIKit
import UserNotifications

private let answerLog = Logger(subsystem: "matchblox", category: "answer")

/// Sends a notification's Approve or Decline to its host by the phone's paired key, as
/// `matchblox push answer`, with the app left in the background. A wait the desk relays goes to
/// the desk, naming its machine. iOS asked for the unlock
/// before the action ran (`.authenticationRequired`); the key opens with that unlock, never
/// with a prompt of its own. The result comes back as a local notification. Nothing here
/// logs the ticket or the answer.
@MainActor
enum NotificationAnswer {
    enum Failure: Error {
        case noHost, locked, noReply, refused(String)
    }

    private static let replyDeadline: Duration = .seconds(15)

    static func send(_ choice: BuzzAnswer.Choice, answer: BuzzAnswer, host here: String, machine: String, name: String) async {
        let task = UIApplication.shared.beginBackgroundTask(withName: "answer", expirationHandler: nil)
        let words: String
        do {
            try await exchange(choice, answer: answer, host: here, machine: machine)
            words = BuzzAnswer.result(choice, name: name)
        } catch {
            answerLog.error("no answer: \(String(describing: kind(of: error)), privacy: .public)")
            words = message(error)
        }
        await post(words)
        UIApplication.shared.endBackgroundTask(task)
    }

    private static func exchange(_ choice: BuzzAnswer.Choice, answer: BuzzAnswer, host here: String, machine: String) async throws {
        guard let host = HostStore.standard.real().first(where: { host8($0.fingerprint) == here }) else {
            throw Failure.noHost
        }
        // The unlock iOS just asked for opens the key: a fresh Face ID needs no second look.
        let context = LAContext()
        context.touchIDAuthenticationAllowableReuseDuration = LATouchIDAuthenticationMaximumAllowableReuseDuration
        defer { context.invalidate() }
        do {
            _ = try await context.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: "Answer on \(host.label).")
        } catch {
            throw Failure.locked
        }
        let key = DeviceKey.nioKey(try DeviceKey.load(host: host.fingerprint, context: context))
        let session = SSHSession(host: host.address, port: host.port, user: host.user, key: key, hostKeyFingerprint: host.fingerprint)
        let output = try await session.open(command: "matchblox push answer", pty: nil)
        let deadline = Task {
            try? await Task.sleep(for: replyDeadline)
            await session.close()
        }
        defer {
            deadline.cancel()
            Task { await session.close() }
        }
        await session.write(answer.requestLine(pick: choice, host: machine))
        let reply = try await read(output)
        guard reply.ok else { throw Failure.refused(reply.error ?? "The host refused the answer.") }
    }

    /// The first reply line; the deadline ends the stream when none comes.
    private static func read(_ output: AsyncStream<Data>) async throws -> BuzzAnswer.Reply {
        var got = Data()
        for await chunk in output {
            got.append(chunk)
            if let reply = BuzzAnswer.reply(in: got) { return reply }
            if got.count > 64 * 1024 { break }
        }
        got.append(UInt8(ascii: "\n"))
        guard let reply = BuzzAnswer.reply(in: got) else { throw Failure.noReply }
        return reply
    }

    /// The host's own words on a refusal ("The question changed. Open the match to see it."),
    /// else what to do now.
    private static func message(_ error: Error) -> String {
        switch error {
        case Failure.refused(let words): words
        case Failure.noHost: "This phone no longer has that host. Pair it again to answer from here."
        case Failure.locked, DeviceKeyError.locked, DeviceKeyError.keyUnavailable:
            "The key stayed locked. Open the match to answer."
        default: "The answer did not reach the host. Open the match to answer."
        }
    }

    /// The failure without the reply's words, for the log.
    private static func kind(of error: Error) -> String {
        switch error {
        case Failure.refused: "refused"
        case let failure as Failure: String(describing: failure)
        default: String(describing: type(of: error))
        }
    }

    private static func post(_ words: String) async {
        let content = UNMutableNotificationContent()
        content.body = words
        let request = UNNotificationRequest(identifier: UUID().uuidString, content: content, trigger: nil)
        do {
            try await UNUserNotificationCenter.current().add(request)
        } catch {
            answerLog.error("the answer's result did not post: \(String(describing: error), privacy: .public)")
        }
    }
}
