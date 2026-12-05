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
the agent through two new `Runtime` callbacks wired in
`pkg/agent/agent_command.go`. The override lives on `AgentInstance`
(`ThinkingOverride`/`ThinkingOverrideSet`) and takes precedence in
`activeThinkingSettings()` over the per-model config value. The override
is in-memory only: it survives model switches but not a gateway restart.
Covered by `TestActiveThinkingSettingsOverride` in
`pkg/agent/thinking_test.go`.

## Known limitations

- Keyword BM25 only, no stemming: "estimasinya" does not match
  "estimasi". An Indonesian stemmer is the first planned improvement.
- The index is rebuilt in memory per recall-active turn; fine for
  tens-of-KB memory files, not designed for megabyte-scale memory.
- When recall is active, the local system-prompt cache is bypassed for
  that turn (the prompt depends on the query by design).
