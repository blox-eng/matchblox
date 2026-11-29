import XCTest
import MatchbloxKit

final class SharedUnlockTests: XCTestCase {
    private final class Context: @unchecked Sendable {
        var invalid = false
    }

    private struct Cancelled: Error {}

    /// Counts the evaluations, and holds each one until the test lets it end.
    private actor Prompt {
        private(set) var asked = 0
        private var gate: CheckedContinuation<Void, Never>?
        private var result: Result<Context, Error> = .success(Context())

        func answer(_ result: Result<Context, Error>) {
            self.result = result
        }

        func evaluate() async throws -> Context {
            asked += 1
            await withCheckedContinuation { gate = $0 }
            return try result.get()
        }

        func end() {
            gate?.resume()
            gate = nil
        }
    }

    private actor Loads {
        private(set) var contexts: [Context] = []

        func add(_ context: Context) {
            contexts.append(context)
        }
    }

    private func unlock(_ prompt: Prompt) -> SharedUnlock<Context> {
        SharedUnlock(evaluate: { try await prompt.evaluate() }, invalidate: { $0.invalid = true })
    }

    /// Opens the keys of `hosts` at once, as the feeds do on a cold open.
    private func openAll(_ unlock: SharedUnlock<Context>, _ prompt: Prompt, hosts: [String], loads: Loads) async -> [Result<String, Error>] {
        let before = await prompt.asked
        let tasks = hosts.map { host in
            Task { () -> Result<String, Error> in
                do {
                    let context = try await unlock.open { $0 }
                    await loads.add(context)
                    return .success(host)
                } catch {
                    return .failure(error)
                }
            }
        }
        while await prompt.asked == before { await Task.yield() }
        try? await Task.sleep(for: .milliseconds(200))
        await prompt.end()
        var results: [Result<String, Error>] = []
        for task in tasks { results.append(await task.value) }
        return results
    }

    func testThreeComputersAskFaceIDOnce() async throws {
        let prompt = Prompt()
        let shared = Context()
        await prompt.answer(.success(shared))
        let unlock = unlock(prompt)
        let loads = Loads()

        let results = await openAll(unlock, prompt, hosts: ["desk", "build-box", "laptop"], loads: loads)

        let asked = await prompt.asked
        XCTAssertEqual(asked, 1)
        XCTAssertEqual(results.compactMap { try? $0.get() }.sorted(), ["build-box", "desk", "laptop"])
        let contexts = await loads.contexts
        XCTAssertEqual(contexts.count, 3)
        XCTAssertTrue(contexts.allSatisfy { $0 === shared }, "a key opened with another unlock")
    }

    func testACancelStopsEveryComputerAndTryAgainAsksOnce() async {
        let prompt = Prompt()
        await prompt.answer(.failure(Cancelled()))
        let unlock = unlock(prompt)
        let loads = Loads()

        let refused = await openAll(unlock, prompt, hosts: ["desk", "build-box", "laptop"], loads: loads)
        XCTAssertTrue(refused.allSatisfy { (try? $0.get()) == nil }, "a computer opened without Face ID")
        let none = await loads.contexts
        XCTAssertTrue(none.isEmpty)

        let shared = Context()
        await prompt.answer(.success(shared))
        let again = await openAll(unlock, prompt, hosts: ["desk", "build-box", "laptop"], loads: loads)
        XCTAssertTrue(again.allSatisfy { (try? $0.get()) != nil })
        let asked = await prompt.asked
        XCTAssertEqual(asked, 2)
    }

    func testAKeptUnlockAsksNoMore() async throws {
        let prompt = Prompt()
        let unlock = unlock(prompt)
        let loads = Loads()
        _ = await openAll(unlock, prompt, hosts: ["desk"], loads: loads)

        let context = try await unlock.open { $0 }
        let asked = await prompt.asked
        XCTAssertEqual(asked, 1)
        let first = await loads.contexts.first
        XCTAssertTrue(context === first)
    }

    func testDropInvalidatesTheUnlock() async throws {
        let prompt = Prompt()
        let unlock = unlock(prompt)
        let loads = Loads()
        _ = await openAll(unlock, prompt, hosts: ["desk"], loads: loads)

        await unlock.drop()
        let first = await loads.contexts.first
        XCTAssertEqual(first?.invalid, true)
    }
}
