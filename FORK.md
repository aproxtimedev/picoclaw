# Fork notes — query-recall memory injection

This is a fork of [sipeed/picoclaw](https://github.com/sipeed/picoclaw)
(base commit `bbf6893`) with one behavioural change: **how long-term memory
is injected into the system prompt.**

## The problem

Upstream PicoClaw injects the *entire* memory store into every turn:
all of `memory/MEMORY.md` plus the last 3 daily notes
(`MemoryStore.GetMemoryContext()`). Token cost per turn therefore grows
linearly with memory size — a 42 KB memory costs ~17k tokens on *every*
message, including "good morning".

## The change

`pkg/agent/memory_recall.go` adds hybrid query-recall:

- Memory content is chunked by markdown headings/paragraphs
  (~400 tokens per chunk max).
- An in-memory **BM25** index (pure Go stdlib, **no new dependencies**)
  ranks chunks against the current user message. Tokenizer handles
  English + Indonesian stopwords.
- Only the top chunks that fit a **token budget** are injected, restored
  to original document order. Budget defaults to **1500 tokens** and can
  be changed with the `PICOCLAW_MEMORY_RECALL_BUDGET_TOKENS` env var.
- Identity/bootstrap files are untouched and still always injected.

Fallbacks (memory is never silently dropped):

- Total memory ≤ budget → full injection, exactly like upstream.
- No current/history user message, or zero matching chunks → full
  injection.

The original `GetMemoryContext()` in `pkg/agent/memory.go` is unchanged
and remains the fallback path.

## Measured effect

Synthetic ~42 KB memory (mixed Indonesian/English topics), tokens counted
with PicoClaw's own estimator. Full injection = **17,055 tokens** per turn.

| Query | Query-recall | Saved |
|---|---:|---:|
| "baterai Z Flip 4 kemarin estimasinya berapa?" | 1,449 | 91.5% |
| "paket Smartfren unlimited harganya berapa?" | 1,362 | 92.0% |
| "komik reader crash-nya sudah diperbaiki belum?" | 1,339 | 92.1% |

In each case the recalled chunks were the topically correct ones.

## Tests

`pkg/agent/memory_recall_test.go` — 9 tests (tokenizer, chunking, BM25
ranking, budget enforcement, fallbacks, store integration, env override,
benchmark). Full `pkg/agent` suite passes with no regressions vs the
pristine upstream tree.

## Runtime thinking-level command (`/think`)

Upstream PicoClaw can only set a model's thinking level statically in
`config.json` (`thinking_level` per model). This fork adds a Hermes-style
runtime override, changeable from any chat channel (e.g. Telegram):

- `/think` — show the current effective level and where it comes from.
- `/think <off|low|medium|high|xhigh|adaptive>` — override the level for
  subsequent turns.
- `/think reset` — clear the override; the model config default applies
  again.

Implementation: `pkg/commands/cmd_think.go` (definition + handler) talks to
the agent through new `Runtime` callbacks wired in
`pkg/agent/agent_command.go`. The override lives on `AgentInstance`
(`ThinkingOverride`/`ThinkingOverrideSet`) and takes precedence in
`activeThinkingSettings()` over the per-model config value. It survives
model switches, and `/think` also **persists** the choice into the current
model's `thinking_level` in `config.json` (same load-modify-save pattern
as `picoclaw mcp add`), so it survives gateway restarts too; `/think reset`
clears both the override and the persisted field. Covered by
`TestActiveThinkingSettingsOverride` in `pkg/agent/thinking_test.go`.

## Button pickers for `/think` and `/model` (Telegram inline keyboards)

Upstream PicoClaw has no inline-button support anywhere. This fork adds a
minimal, channel-agnostic button pipeline:

- `bus.OutboundMessage` gains `Buttons [][]OutboundButton`; commands set
  them via the new `Request.ReplyButtons`, which the agent loop parks in a
  per-session pending slot (same pattern as pending skills) and
  `PublishResponseIfNeeded` attaches to the reply being published.
- `/think` with no argument replies with the current level plus a button
  per level (current one marked ✓). A new `/model` command
  (`pkg/commands/cmd_model.go`) does the same for the configured models
  and also accepts `/model <name>` as a direct switch.
- Button payloads are `cmd:<command text>` (e.g. `cmd:/think low`,
  `cmd:/switch model to <name>`). The Telegram channel renders them as an
  inline keyboard (`pkg/channels/telegram/telegram.go`) and, on tap,
  converts the callback query back into a synthetic message carrying that
  command text — so allowlist checks, session routing and command replies
  all apply unchanged. The picker keyboard is removed after a tap.
- Channels without button support ignore `Buttons`; `/think` and `/model`
  fall back to plain-text status/list replies.

## Manual `/compact` command

Upstream PicoClaw only summarizes history automatically when thresholds
are crossed; there is no way to force it. This fork adds `/compact`
(alias `/compress`, `pkg/commands/cmd_compact.go`), wired through a
`Runtime.CompactSession` callback in `pkg/agent/agent_command.go`. For
the default legacy context manager it calls the new
`legacyContextManager.SummarizeNow`, which runs the existing
`summarizeSession` synchronously while bypassing the thresholds (still a
no-op for histories of ≤4 messages or while another summarization is in
flight) and reports message counts and history-token estimates before
and after. Other context managers fall back to their generic
`Compact(Reason: summarize)` path.

## In-place `/restart` command

Restarting the gateway used to mean going back to a shell (kill the
tmux session, relaunch). This fork adds `/restart`
(`pkg/commands/cmd_restart.go`), wired through a `Runtime.RestartGateway`
callback to `scheduleGatewayRestart` in `pkg/agent/gateway_restart.go`.
The gateway marks itself at startup (`agent.MarkGatewayProcess()`, called
by `pkg/gateway.Run`); the command refuses in one-shot CLI mode. On
accept, it replies first, then after a short delay re-executes the
process image in place (`syscall.Exec` of the same binary with the same
arguments): the tmux session and PID survive, the port is re-bound by
the new image, and sessions/config are reloaded from disk — so a
rebuilt binary or edited config is picked up without touching a shell.
Before the exec, the command leaves a marker file
(`restart-pending.json` in the PicoClaw home) naming the requesting
channel/chat; on startup, once channels are up, the gateway consumes
the marker and posts a "✅ Restart berhasil — back online" message
(with the downtime) to that chat, so a restart is confirmed, not just
announced. Stale markers (>10 minutes) are discarded silently.

## Known limitations

- Keyword BM25 only, no stemming: "estimasinya" does not match
  "estimasi". An Indonesian stemmer is the first planned improvement.
- The index is rebuilt in memory per recall-active turn; fine for
  tens-of-KB memory files, not designed for megabyte-scale memory.
- When recall is active, the local system-prompt cache is bypassed for
  that turn (the prompt depends on the query by design).
