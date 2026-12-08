# Agent icons: where each mark comes from

The `agent-*.imageset` assets in `Shared/Agents.xcassets` (one catalog, for Pocket and the Mac app) are each
maker's own mark, recoloured to one colour and set in a square view box,
with the paths unchanged. Pocket tints them with the theme. This file sits
outside the app's sources, so Xcode does not bundle it.

| Asset | Agent | Source |
|---|---|---|
| `agent-claude` | Claude Code | the Claude Spark, from Anthropic's press kit: https://www.anthropic.com/press-kit |
| `agent-codex` | Codex | the OpenAI Blossom, from https://openai.com/brand/ (https://cdn.openai.com/brand/openai-logos.zip) |
| `agent-opencode` | OpenCode | `opencode-logo-transparent-dark.svg`, from https://opencode.ai/brand |
| `agent-grok` | Grok Build (formerly Cursor) | the two shapes of the favicon grok.com serves, https://grok.com/grok-marketing-site/favicon.svg |

The Grok mark is a stand-in until the official brand kit can be had: the
x.ai brand page refused an automated download (HTTP 403), and Cursor's
brand page (https://cursor.com/brand) points to
https://grok.com/product/build. Replace it with the kit's mark when there
is one, and check each maker's terms before a release.
