# A session keeps its conversation when the agent changes

Pocket and the Mac app show one conversation for a session. When a builder
changes from Claude Code to Codex, the existing messages stay in view. A
line between the old and new messages names the change. The next reply
appears below that line. A session shows one input: the chat composer in
Chat, or the agent's prompt in Terminal.

## TestFlight demo

- Pocket: choose **Try chat demo** in Settings. On the demo computer,
  you can also touch and hold `api-fix` and tap **Try chat** in its session.
- Mac: choose **Try chat demo** on the pairing screen or in the main
  window before selecting a session.
- Open the harness menu and choose **Switch to Codex**. The first request
  and reply stay, and the change appears in the conversation.
- Send the draft. The reply from Codex refers to the timeout rule and
  attempt limit in the earlier conversation.
- Pocket, in the `api-fix` session: tap **Terminal**, then **Try chat** again. The chat still shows
  both earlier messages and the change. Only the current view takes input.

The demo uses scripted replies and runs locally. It exercises the view and
the switch sequence without requiring a paired machine or agent accounts.

## Live session work

On an updated host, **Transcript** shows the latest messages of a paired
Claude Code or Codex session in Pocket and on the Mac. It reads up to
24 messages from the last 512 KiB of the transcript. Refresh reads again.
**Terminal** returns to the agent's prompt.

1. Add conversation pages to the bounded snapshot when a builder needs
   to read earlier messages.
2. Keep the identity of the conversation when its harness changes. Use the
   existing guarded switch and handover. Record the change only when the
   new harness is confirmed, and keep the previous messages if the switch
   fails. Send messages through the selected session's existing input
   path. Continue to offer Terminal for agent controls.
3. For a change of login within one harness, prove that the same provider
   conversation resumes from the other account. Keep account settings in
   the console and on the Mac through the account work in #55 and #651.
   Track the resume separately in #650.
