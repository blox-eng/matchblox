# Claude Code's own bookkeeping records (attachments, request shapes, the
# session owner) carry the prompt it sends, the login's account ids and the
# recording machine's setup. No chat entry comes from them, so a fixture keeps
# each one's shape (for the decoder's skip test) and drops its text.
def keep: ["type", "subtype", "uuid", "parentUuid", "timestamp", "version", "sessionId", "isSidechain"];
def bookkeeping:
  (.type // "") | IN("attachment", "api-request-shape", "api-request-blob", "session-owner");
if bookkeeping then
  . as $o
  | walk(if type == "string" then "redacted" else . end)
  | reduce (keep[] as $k | select($o | has($k)) | $k) as $k (.; .[$k] = $o[$k])
  | if $o.attachment.type? then .attachment.type = $o.attachment.type else . end
# Codex names the login's account and user in its first record.
elif .type == "session_meta" then
  reduce ("creator_account_id", "creator_user_id") as $k (.; if .payload[$k]? then .payload[$k] = "redacted" else . end)
else . end
