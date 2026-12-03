# A builder closes one agent's pane beside the list, and the other panes stay

Issue: #579

## Who, and the moment

A builder runs several agents from the console. The chain view shows four of them in a 2×2 grid beside the list. One agent finishes, or one pane holds a stale view. The builder wants that one pane gone, so that the other agents get its room. The keys are in that pane.

Evidence: the owner's request on 2026-12-01: "with multi panes I need a shortcut to be able to close each pane". Issue #577: extra agent panes stayed beside the list, and the only way to close them was a raw tmux command.

## Why it matters

Today the builder has two choices:

- `g` or `Esc` closes the whole chain view. All four views go, not one.
- tmux's `prefix x` closes the pane, but matchblox does not know. The chain stays stale. A closed agent pane leaves the next ⏎ to split a new pane. `prefix x` on the list's pane ends the console.

Cost: one more step and a lost layout each time (estimated, not measured).

## The experience

1. The keys are in a pane beside the list. The builder presses `prefix x`.
2. That pane closes. The agent in it goes on running. Its row stays in the list, and it loses its `▸`.
3. The panes that stay share the room. With one view left, that view fills the right side.
4. The last view leaves its pane with the start text: "⏎ on a row shows its agent here." The window keeps one agent pane.
5. A pane that matchblox does not name (an orphan view) closes too.

When it goes wrong:

- On the list's pane, the header or the bar, nothing closes. The bar says: "The list stays open. Ctrl+C in the list quits matchblox."
- Outside the console's window, `prefix x` is tmux's own key, with its own y/n question.

## Non-goals

- No key in the list for this. The keys are in the pane that closes.
- No way to reopen a closed view other than ⏎ or `g`.
- No change to `g`, `Esc` or `ctrl+q`.
- No end to an agent. That is `x` in the list, with its own confirm.

## Anti-goals (failure even if it works)

- The key ends an agent, or its tmux session, instead of only its view.
- The key closes the list's pane, and the console is gone.
- The key in a window that is not the console's acts as matchblox, not as tmux.
- After a close, the list marks a member `▸` that no pane shows.

## Surfaces

- No sensitive surface touched. Checked: authentication, money, uploads, webhooks, secrets, CI, an agent's tools, personal data. The key closes a view client. It sends nothing to an agent.

## Rulings

- 2026-12-01 — The feature comes after the fix for #577, in its own pull request — because the fix must not wait on a key design. — the owner.
- 2026-12-01 — Ways shown: (1) matchblox takes `prefix x` in the console's window only, and closes the pane with the keys; (2) a list key on a `▸` row closes that member's pane; (3) docs name tmux's own `prefix x`, and matchblox heals on the next ⏎. Trade-offs: (1) keeps a tmux habit and reaches orphan panes, but changes a tmux default in one window; (2) works from the list, but does not reach orphan panes and adds a list key; (3) needs no code, but leaves a stale chain and lets the list's pane close. Pick: (1) — because the keys are already in the pane that the builder wants gone. — the owner.
- 2026-12-01 — No y/n question before the close, and the chord is `prefix x` — because a view closes, no agent ends, and ⏎ shows it again. — the owner.
- 2026-12-01: spec approved. Decided by: the owner.

## Left to the builder

- How the binding finds the console's window. `ctrl+q` already has a guard for this.
- The grid shape after a close: 3 views as one tall pane and two small ones, or as 3 rows.

## Calls to check

- Ask y/n before the close? Recommendation: no — because a view closes, no agent ends, and ⏎ shows it again. Cost if wrong: one stray key loses a view until the next ⏎.
- Keep `prefix x` or take another chord? Recommendation: `prefix x` — because it is tmux's own key for "close this pane". Cost if wrong: a builder who remapped `x` in tmux loses their binding in the console's window.

## Done when

- [ ] In a 2×2 chain view, `prefix x` in one pane closes it. The other three panes stay and fill the room. The agent goes on, and `matchblox status` lists it.
- [ ] `prefix x` in the last view leaves one agent pane with the start text. The next ⏎ shows a view in that pane, with no new split.
- [ ] `prefix x` on the list's pane closes nothing, and the bar says how to quit.
- [ ] An orphan view pane in the console's window closes with `prefix x`.
- [ ] `prefix x` in another tmux window asks tmux's own y/n question.
- [ ] `docs/keys.md` names the key in "The chain view beside the list".
