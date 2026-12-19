package chat

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/blox-eng/matchblox/internal/proto"
)

// SkipRow names a transcript row that is not part of the conversation: the
// harness's meta rows, a compaction summary (the harness's words, written as
// a user row), rows only the transcript view shows, and a subagent's rows.
func SkipRow(rec map[string]any) bool {
	for _, flag := range []string{"isMeta", "isCompactSummary", "isVisibleInTranscriptOnly", "isSidechain"} {
		if rec[flag] == true {
			return true
		}
	}
	return false
}

// harnessWrappers open the user-role text an agent's harness injects
// (environment, instruction files, reminders). It is not user direction.
var harnessWrappers = []string{
	"<environment_context>", "<user_instructions>", "<permissions instructions>",
	"<INSTRUCTIONS>", "# AGENTS.md instructions", "<turn_aborted>",
	"<system-reminder>", "<local-command-stdout>", "<local-command-stderr>",
	"<task-notification>", "<bash-stdout>", "<bash-stderr>", "[Request interrupted by user",
}

func HarnessText(s string) bool {
	s = strings.TrimSpace(s)
	return slices.ContainsFunc(harnessWrappers, func(w string) bool { return strings.HasPrefix(s, w) })
}

// The switch prompt: a receiving match's first message, which matchblox
// sends. The service writes it; the chat and the handover read it.
const (
	SwitchPromptLead = "Read the repository instructions. Then read the handover evidence in "
	SwitchPromptNext = ". From it, find the goal, the latest user corrections, the completed work, the decisions, the checks that ran and the next step. Check each claim against the current tree. Then do the next step. If the goal is missing, ask the user one question."
	SwitchExtrasLead = " The user adds these instructions for this switch. They take priority over the handover: "
)

// ReleasedSwitchLead opens the switch prompt that releases from v0.25.0 sent.
const ReleasedSwitchLead = "Read the repository instructions, then "
const releasedSwitchNext = ". Identify the goal, latest user corrections, completed work, decisions, verification and next action from that evidence. Verify claims against the current tree. Continue the recorded next step. Ask one focused question if essential intent is missing."

// IsSwitchPrompt names a first message that matchblox, not the builder,
// sent at a switch: its own prompt, the prompt a released service sent, or
// the line an older service passes on. extra is the builder's words for
// that switch.
func IsSwitchPrompt(text string) (extra string, ok bool) {
	extra, ok = proto.HandoffExtra(text)
	if !ok {
		extra = "" // HandoffExtra hands back the whole line when it does not match
	}
	for _, lead := range [][2]string{{SwitchPromptLead, SwitchPromptNext}, {ReleasedSwitchLead, releasedSwitchNext}} {
		rest, found := strings.CutPrefix(text, lead[0])
		if ok || !found {
			continue
		}
		// Only the whole fixed text counts: the builder's own words that
		// start the same way stay theirs.
		q, err := strconv.QuotedPrefix(rest)
		if path, e := strconv.Unquote(q); err != nil || e != nil || filepath.Base(path) != "capture.md" {
			continue
		}
		after, found := strings.CutPrefix(rest[len(q):], lead[1])
		if !found {
			continue
		}
		if after == "" {
			ok = true
		} else if q, found := strings.CutPrefix(after, SwitchExtrasLead); found && lead[0] == SwitchPromptLead {
			if x, err := strconv.Unquote(q); err == nil { // one quoted string, nothing after it
				ok, extra = true, x
			}
		}
	}
	if !ok {
		return "", false
	}
	return extra, true
}
