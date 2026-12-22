# A session keeps its conversation when the agent changes

## The session pane

Pocket and the Mac app show one conversation for a session, whichever
supported agent runs it. The session name stays at the top. Each reply
shows the mark and name of the agent that wrote it. **Chat** shows the
conversation and its composer. **Terminal** shows the agent's prompt.
A builder can read the conversation first and use Terminal for controls
the chat cannot yet show. Only the visible view takes input.

The current agent's name and mark open **Hand off session**. The builder
chooses an available target and confirms **Hand off**. Claude Code,
Codex, OpenCode and Grok Build are peers in the picker. The target list
changes with the host and the session. A builder can cancel before the
handoff without changing the conversation or their draft.

During a live handoff, the chat keeps the messages in view and shows which
agent it is starting. If the current agent is working, the confirmation
says what happens to that turn. A refused switch shows the host's reason
and keeps the original agent as the active one. After the new agent starts,
a quiet line names the change, for example **Grok Build → OpenCode**. New
replies appear below it. The session, worktree and draft stay in place.

## TestFlight demo

- Pocket: choose **Try chat demo** in Settings. On the demo computer, you
  can also touch and hold `api-fix` and tap **Try chat** in its session.
- Mac: choose **Try chat demo** on the pairing screen or in the main window
  before selecting a session.
- Open the agent picker, pick Grok Build, then choose **Cancel**. Open it
  again, pick Grok Build and choose **Hand off**. Repeat with OpenCode.
- Send the draft. The reply from OpenCode refers to the timeout rule and
  attempt limit in the earlier conversation.
- Pocket, in the `api-fix` session: tap **Terminal**, then **Try chat**.
  The conversation and any unsent draft are still there.

The demo uses scripted replies and runs locally.

## What the UI needs from a host

- A feed of visible messages for the selected session. The view accepts
  the same message shape from every harness. Each message has its own
  author and stays attributed to that author after a handoff.
- A session identity that spans a change of process. Chat history follows
  that identity. Capture the old conversation before the existing guarded
  switch and handover. Commit the handoff line when the host confirms
  the new agent. Keep input routed to the selected session.
- Installed targets and an honest reading state per session. A host that
  cannot identify or read the transcript tells the app why. The app can
  open Terminal for that session.
- A separate move within one harness when the builder picks a different
  login. That move must prove the provider can resume the same
  conversation on the other login. See #55, #650 and #651.

The existing read path returns at most 24 messages from the last 512 KiB
for Claude Code and Codex. The Grok Build task handover already has a
source for recent turns in its hooks. OpenCode needs a way to resolve the
session and read its messages before it can feed this pane on a live host.

## Earlier discussions

- #143 describes handing one session to another agent. #526 describes
  carrying the worktree, chain, task record and recent conversation.
- The [pane streaming design](2026-12-02-pocket-pane-stream-design.md)
  records native chat as the second part of the Pocket work.
