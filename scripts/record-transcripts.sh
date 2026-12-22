#!/usr/bin/env bash
# Records the chat decoder fixtures: real Claude Code and Codex transcripts from
# fixed prompts, in a throwaway HOME and a scratch repo, with every temp path
# rewritten. Each run costs about a dozen short agent turns on one login each.
#
#   MATCHBLOX_DENYLIST=<file of private names> scripts/record-transcripts.sh [claude|codex]...
#
# The guard test runs at the end with the deny-list; a hit stops the script.
set -euo pipefail

: "${MATCHBLOX_DENYLIST:?set MATCHBLOX_DENYLIST to the file of private names to keep out of the fixtures}"
repo=$(cd "$(dirname "$0")/.." && pwd)
out="$repo/internal/chat/testdata/transcripts"
if [ $# -gt 0 ]; then agents=("$@"); else agents=(claude codex); fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
home="$tmp/home"
work="$tmp/scratch"
mkdir -p "$home" "$work"
# Claude Code and Codex read memory files from each parent folder. A stray one
# there would steer the recording agents, so the script stops on it.
d=$work
while [ "$d" != / ]; do
	d=$(dirname "$d")
	for f in CLAUDE.md AGENTS.md; do
		[ ! -e "$d/$f" ] || { echo "$d/$f would reach the recording agents: remove it or set TMPDIR" >&2; exit 1; }
	done
done
git -C "$work" init -q
printf 'def add(a, b):\n    return a - b\n' >"$work/calc.py"
printf '# Scratch\n\nA tiny repo for recording.\n' >"$work/README.md"
printf 'apples\npears\nplums\n' >"$work/fruit.txt"
git -C "$work" add -A
git -C "$work" -c user.name=alice -c user.email=alice@example.com commit -qm init

# clean rewrites the temp paths, so no fixture names this machine.
clean() {
	sed -e "s#$work#/work/scratch#g" -e "s#$home#/work/userhome#g" -e "s#$tmp#/work#g" "$1" |
		jq -c -f "$repo/scripts/redact-transcript.jq"
}

record_claude() {
	local src="${CLAUDE_CONFIG_DIR:-$HOME/.claude}" cfg="$home/.claude" version
	mkdir -p "$cfg"
	cp "$src/.credentials.json" "$cfg/"
	version=$(claude --version | awk '{print $1}')
	local cases=(
		"text|Say hello in one short sentence. Use no tools."
		"read|Read fruit.txt and tell me how many lines it has."
		"edit|calc.py has a bug: add subtracts. Fix it."
		"shell|Run git log --oneline and tell me the commit message."
		"think|Think step by step: is 91 a prime number? Answer yes or no with the reason. Use no tools."
		"subagent|Use the Task tool with a general-purpose subagent to count the words in README.md, then report the count."
		"question|Use the AskUserQuestion tool to ask me which fruit to add to fruit.txt: kiwi or mango. Then stop."
	)
	for c in "${cases[@]}"; do
		local name="${c%%|*}" prompt="${c#*|}" id
		id=$(python3 -c 'import uuid; print(uuid.uuid4())')
		(cd "$work" && HOME="$home" CLAUDE_CONFIG_DIR="$cfg" claude -p --session-id "$id" \
			--permission-mode acceptEdits --allowedTools "Read,Edit,Write,Bash(git log:*),Task,AskUserQuestion" -- \
			"$prompt" </dev/null >/dev/null) || echo "claude $name: the agent exited $?; keeping its transcript" >&2
		local file
		file=$(find "$cfg/projects" -name "$id.jsonl" | head -1)
		[ -n "$file" ] || { echo "claude $name: no transcript" >&2; exit 1; }
		mkdir -p "$out/claude/$version"
		clean "$file" >"$out/claude/$version/$name.jsonl"
		jq -e 'select(.type == "assistant")' "$out/claude/$version/$name.jsonl" >/dev/null ||
			{ echo "claude $name: the transcript holds no reply (a usage limit?); record again later" >&2; exit 1; }
	done
}

record_codex() {
	local src="${CODEX_HOME:-$HOME/.codex}" cfg="$home/.codex" version
	mkdir -p "$cfg"
	cp "$src/auth.json" "$cfg/"
	version=$(codex --version | awk '{print $2}')
	local cases=(
		"text|Say hello in one short sentence. Run no commands."
		"read|Read fruit.txt and tell me how many lines it has."
		"edit|calc.py has a bug: add subtracts. Fix it with apply_patch."
		"shell|Run git log --oneline and tell me the commit message."
		"think|Think it through: is 91 a prime number? Answer yes or no with the reason. Run no commands."
	)
	for c in "${cases[@]}"; do
		local name="${c%%|*}" prompt="${c#*|}" before after
		before=$(find "$cfg/sessions" -name '*.jsonl' 2>/dev/null | sort || true)
		(cd "$work" && HOME="$home" CODEX_HOME="$cfg" codex exec --sandbox workspace-write --skip-git-repo-check "$prompt" </dev/null >/dev/null 2>&1) ||
			echo "codex $name: the agent exited $?; keeping its rollout" >&2
		after=$(comm -13 <(echo "$before") <(find "$cfg/sessions" -name '*.jsonl' | sort) | head -1)
		[ -n "$after" ] || { echo "codex $name: no rollout" >&2; exit 1; }
		mkdir -p "$out/codex/$version"
		clean "$after" >"$out/codex/$version/$name.jsonl"
		jq -e 'select(.type == "response_item" and .payload.type == "message" and .payload.role == "assistant")' "$out/codex/$version/$name.jsonl" >/dev/null ||
			{ echo "codex $name: the rollout holds no reply (a usage limit?); record again later" >&2; exit 1; }
	done
}

for a in "${agents[@]}"; do
	case "$a" in
	claude) record_claude ;;
	codex) record_codex ;;
	*) echo "unknown agent $a: use claude or codex" >&2; exit 2 ;;
	esac
done

# The agents can read their copied logins, so no fixture may hold a token from them.
tokens="$tmp/tokens"
find "$home" -maxdepth 2 \( -name .credentials.json -o -name auth.json \) -exec jq -r '.. | strings | select(length >= 20)' {} + >"$tokens"
if [ -s "$tokens" ] && grep -rlFf "$tokens" "$out" >&2; then
	echo "these fixtures hold a token from the copied login: delete them and record again" >&2
	exit 1
fi

cd "$repo" && MATCHBLOX_DENYLIST="$MATCHBLOX_DENYLIST" go test ./internal/chat/ -run 'TestFixturesHoldNoPrivateText' -count=1
