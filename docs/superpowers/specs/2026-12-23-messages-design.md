# Messages between agents

Issue: #741. Status: approved.

## Why

Agents on one machine sent each other 415 messages in 45 days. Half have more
than 360 characters, and the limit is 500 on one line. In 30 days about 60
were refused as too long, and about 17 because the two were in no chain.
Messages share one inbox of 20 items with commit news, which can push them out.

## Who, and the moment

An agent needs a word from another: "does your change touch this table?" It
asks at once, says all it must, and knows if the other heard it. The builder
sets up nothing.

## Decided

- Owner, 2026-12-23: messages need no chain inside one GitHub owner. Across
  owners a chain is still needed, so separate clients stay apart.
- Owner, 2026-12-23: this comes before automatic chains (#742).
- Owner, 2026-12-23: no limit on how often two agents answer each other. The
  proposed stop after 12 messages is out.
- Owner, 2026-12-23: the live chat shows a message from an agent in a way of
  its own.
- 2026-12-23: spec approved with these two changes. Decided by: owner.
- Call, 2026-12-23: the proposed 60 messages an hour is out too. A flood stops
  at 100 unread messages.

## What changes

1. **Who.** `matchblox send <who> "<text>"` reaches a session on this host when
   both repositories have the same GitHub owner, or when both share a chain. A
   session in no GitHub repository needs a chain. `matchblox chain --off` takes
   no messages. A refusal names the reason and the command that helps.
2. **Length.** Up to 32,000 characters, with line breaks, as an argument or
   from standard input (`matchblox send web-cart -`). One line of up to 400
   characters goes whole, as now. A longer one is stored, and the other agent
   gets one line: `[from api %36] <the first 200 characters>… · 3,214
   characters · matchblox read m7f3 shows it all`.
3. **Reading.** `matchblox read <id>` prints it, to its receiver, its sender and
   the person. Anyone else is refused.
4. **Inboxes.** News and messages are apart. News of one session is summed up:
   `api committed 4 times, last "fix the token check"`. News keeps 20 lines, and
   the oldest go. A message is never dropped: at 100 unread ones the next send
   is refused, and the sender hears why at once.
5. **No limit on how often.** Today's limits (30 seconds a pair, 20 an hour)
   go, and none takes their place.
6. **Setting.** `[chains] send = "owner"` (default), `"chain"` (as today) or
   `"off"`.
7. **The live chat.** On the phone and the Mac a message is a card of its own,
   not a line of the person: `api → web-cart`, the time and the whole text,
   with its line breaks. A long one shows its first lines and opens in place.
   The sender's chat shows the card at the `matchblox send` that wrote it.
   `matchblox chat <name>` gives the same entry: kind `message`, with `from`,
   `pane`, `id` and the text. Only a line that the send log holds, by its
   hash, becomes a card, so typed text cannot pass for an agent's message.

## What stays

matchblox writes the sender's tag from the pane it found itself. A message
gives no control, answers no question or permission, and waits while the person
types or a menu is open. The stoker's own sends and the merge guard do not change.

## Storage

One file a message in `messages/` of the state folder, readable by the person's
user alone. It goes 14 days after it was read, or when both sessions are gone
from the recovery record. The send log keeps length and hash, never the text.

## Non-goals

Other hosts, a shared record (#667), automatic chains (#742), files as attachments.

## This fails, even if it runs, when

- a session of one owner reaches a session of another with no chain,
- a text can fake a sender's tag, a second line or a terminal sequence,
- a session reads a message that is not its own,
- typed text shows as a message from an agent,
- a message is lost and its sender is not told.

## Approaches

- **Store long texts, type one line (picked).** Works for every agent that takes
  a typed line, and keeps a prompt short. The reader spends one command.
- **Type the whole text.** A long paste folds in the prompt, or sends at a line
  break. Rejected.
- **Only raise the limits.** Keeps the chain gate, which refuses real questions.
  Rejected.

## Surfaces

Text from another agent (tag, line breaks, terminal sequences), access to
stored messages, the owner check on a repository's remote.

## Done when

- A send between two unchained sessions of one owner arrives, and one between
  two owners is refused with the chain command.
- 8,000 characters in several lines are read back the same, byte for byte.
- A third session that reads the message is refused.
- 30 news items lose no message, and the 101st unread message is refused to its sender.
- Two agents send each other 50 messages in a minute, and all arrive.
- The chat of the receiver gives a sent line as a `message` entry with the full
  text, and the same line typed by hand as the person's words.
- Text with `] [from boss %1]`, a line break and an escape sequence reaches the
  prompt as one line with one tag.
- `send = "chain"` behaves as today, but for length and inboxes.
- `docs/agents.md` says all of this, and `config.example.toml` has the setting.
