# Held Sinks to HELD Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A held session shows only in HELD, and HELD is the last section on Pocket and the Mac app, also with two computers paired (#683, #684).

**Architecture:** PR 1 of the five in the spec's order of work. Each later PR gets its own plan, written when the PR before it lands. The Go fix is in `desklist.Index.NeedGroup`, which the desk list, the TUI (`internal/app/fuse.go:99`) and the phone list (`internal/service/phonelist.go:65`) all call. The Swift fix moves the place of a new section into a pure MatchbloxKit function, so a unit test covers it, and `NeedsYouModel.add` (shared by Pocket and the Mac app) calls it.

**Tech Stack:** Go (tests run locally), Swift / MatchbloxKit (tests run in CI on a pushed `build/*` branch).

**Spec:** `docs/superpowers/specs/2026-12-10-glance-list-notify-design.md` (Rulings: the held chain member; Design §2 "Held" and "Several computers").

## Global Constraints

- Group names and order: `NEEDS YOU`, `WORKING`, `QUIET`, `HELD` (`desklist.GroupNames`).
- A held session is always in HELD; its chain's need never lifts it (ruling 2026-12-10).
- No private names, machine names, user names or home paths in code, fixtures, commits or the PR. Fixtures use `desk`, `build-box`, `alice`.
- Commits: signed Conventional Commits, no `--no-verify`, ending `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Go tests isolate `HOME`, `XDG_*` and `TMUX_TMPDIR` in a temp dir and pass the real `GOMODCACHE` and `GOCACHE`.
- The PR merges only after the owner approves its TestFlight build.

## Review Focus

1. A held chain head (the stoker's own row): it goes to HELD; its members keep their own groups. Test in Task 1.
2. Every member of a chain held: nothing of the chain stays outside HELD. Test in Task 1.
3. Only the second computer has a WORKING section, and the first has HELD: WORKING lands above HELD. Test in Task 2.
4. A section name the app does not know (a newer desk): it lands before HELD, never after it. Test in Task 2.
5. A held member that asks a question: it stays in HELD and asks nothing (today's `testAHeldSessionThatAsksAsksYouNothing` must stay green). Covered by the existing test; Task 2 runs it.

---

### Task 1: A held session never takes its chain's group

**Files:**
- Modify: `internal/desklist/desklist.go:89-98` (`NeedGroup`)
- Test: `internal/desklist/desklist_test.go`, `internal/service/phonelist_test.go`

**Interfaces:**
- Consumes: `twoHosts(t)` fixture (`testdata/desklist/two-hosts.json`): on the first host (`""`), `chain-a` (pane `%7`, `sid-a`, busy) and `chain-b` (pane `%8`, `sid-b`, idle) form a chain that sits in NEEDS YOU; `parked` is held.
- Produces: `NeedGroup(s, own)` returns `Held` when `own == Held`; otherwise unchanged.

- [ ] **Step 1: Write the failing tests** in `internal/desklist/desklist_test.go`

```go
// TestAHeldChainMemberSinksToHeld: a hold beats the chain's need (#683).
func TestAHeldChainMemberSinksToHeld(t *testing.T) {
	in := twoHosts(t)
	in.Hosts[0].State.Holds = append(in.Hosts[0].State.Holds, proto.Hold{SessionID: "sid-b", Pane: "%8", Name: "chain-b"})
	rows, _ := Build(in)
	got := groupsOf(rows, "")
	if got["chain-b"] != "HELD" || got["chain-a"] != "NEEDS YOU" {
		t.Fatalf("chain-b %q, chain-a %q; want HELD and NEEDS YOU", got["chain-b"], got["chain-a"])
	}
	if last := rows[len(rows)-1]; GroupNames[last.Group] != "HELD" {
		t.Fatalf("last row %s in %s; HELD is last", last.Session.Name, GroupNames[last.Group])
	}
}

// TestAWhollyHeldChainLeavesNothingOutside: every member held, all in HELD.
func TestAWhollyHeldChainLeavesNothingOutside(t *testing.T)
```

The second test holds both `sid-a` and `sid-b` and asserts both are `HELD`. Add a `groupsOf(rows []Row, host string) map[string]string` test helper (name → group name). Review Focus 1 (held head) is the `chain-a` stoker row: add the case to the second test if the fixture's head row is a separate session; otherwise the second test covers it.

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/desklist/ -run 'Held' -v`
Expected: FAIL, `chain-b "NEEDS YOU"`.

- [ ] **Step 3: Make `NeedGroup` return `own` when `own == Held`** in `internal/desklist/desklist.go`; update its doc comment to say a hold beats the chain.

- [ ] **Step 4: Add the phone-side test** in `internal/service/phonelist_test.go`

`TestPhoneListSinksAHeldChainMember`: as `TestPhoneListCarriesTheSnoozeEnd`, but append `proto.Hold{SessionID: "sid-b", Pane: "%8", Name: "chain-b"}` to `s.cur.Holds`; assert the `chain-b` phone row has `Group == "HELD"` and is after every non-HELD row.

- [ ] **Step 5: Run the packages that use `NeedGroup`**

Run (isolated env): `go test ./internal/desklist/ ./internal/service/ ./internal/app/`
Expected: PASS, the goldens (`two-hosts.golden`, `TestConsoleOrderIsTheDeskListGolden`) unchanged.

- [ ] **Step 6: Commit**

```bash
git add internal/desklist internal/service/phonelist_test.go
git commit -m "fix(desklist): a held session stays in HELD

Refs #683"
```

### Task 2: HELD is the last section with several computers

**Files:**
- Modify: `ios/MatchbloxKit/Sources/MatchbloxKit/DeskList.swift` (the `extension DeskList` with `needsYou` and `held`)
- Modify: `ios/Matchblox/NeedsYouModel.swift:285-297` (`add`)
- Test: `ios/MatchbloxKit/Tests/MatchbloxKitTests/DeskListTests.swift`

**Interfaces:**
- Produces: `DeskList.order: [String]` = `[needsYou, "WORKING", "QUIET", held]`, and `DeskList.place(_ name: String, among names: [String]) -> Int`: the index at which a new section `name` goes in a list of section names that is already in order. A name not in `order` ranks just before `held`.

- [ ] **Step 1: Write the failing tests** in `DeskListTests.swift`

```swift
func testASecondComputersWorkingGoesAboveHeld() {
    XCTAssertEqual(DeskList.place("WORKING", among: ["NEEDS YOU", "QUIET", "HELD"]), 1)
    XCTAssertEqual(DeskList.place("WORKING", among: ["HELD"]), 0)
    XCTAssertEqual(DeskList.place("HELD", among: ["NEEDS YOU", "WORKING"]), 2)
    XCTAssertEqual(DeskList.place("NEEDS YOU", among: ["WORKING", "HELD"]), 0)
}

func testANewGroupNameGoesBeforeHeld() {
    XCTAssertEqual(DeskList.place("LATER", among: ["NEEDS YOU", "QUIET", "HELD"]), 2)
    XCTAssertEqual(DeskList.place("LATER", among: ["NEEDS YOU", "QUIET"]), 2)
}
```

- [ ] **Step 2: Implement `order` and `place`** in `DeskList.swift`.

- [ ] **Step 3: Use `place` in `NeedsYouModel.add`**: when `merge` is true and no section of that name exists, insert at `DeskList.place(name, among: out.map(\.name))` instead of the NEEDS YOU special case and `append`. The `merge: false` path (the first computer, in its desk's order) and the `"\(name) \(again + 1)"` id stay.

- [ ] **Step 4: Commit and push for CI**

```bash
git add ios/MatchbloxKit ios/Matchblox/NeedsYouModel.swift
git commit -m "fix(pocket): HELD stays last with two computers paired

Refs #684"
git push -u origin build/held-sinks
```

Expected: CI's Swift job green, including `DeskListTests` and the existing `testAHeldSessionThatAsksAsksYouNothing`.

### Task 3: Changelog, review, PR and TestFlight

- [ ] **Step 1:** Add under `## [Unreleased]` → `### Fixed` in `CHANGELOG.md`: headline `**Held sessions stay at the bottom.**` (≤7 words), then one or two sentences: a held chain member no longer rises with its chain, and with two computers paired HELD stays the last section. Deny-scan the staged diff, then commit `docs(changelog): held sessions stay at the bottom`.
- [ ] **Step 2:** Run the full Go suite (isolated env): `go test ./...`. Expected: PASS.
- [ ] **Step 3:** Final whole-branch review by a fresh reviewer; fix Critical and Important findings with a failing test first.
- [ ] **Step 4:** Open the PR `fix: held sessions stay at the bottom` (body ends with the Claude Code line, `Closes #683`, `Closes #684`; deny-scanned). Board: #683 and #684 to In review.
- [ ] **Step 5:** Upload a TestFlight build of `build/held-sinks`; the PR waits for the owner's approval of that build.
