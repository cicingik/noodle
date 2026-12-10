---
id: 120
created: 2026-12-09
status: ready
---

# Grok provider

Back to [[plans/index]]

You can set a stage's provider to `grok`. Noodle launches the `grok` CLI in that stage's worktree, reads its `stream-json` output, and finishes when the process exits.

This is the same kind of provider as Claude and Codex. It is not an HTTP client, and it does not wait for the runtime plugin plan. The process runtime stays the only runtime that runs it.

Measured on 2026-12-09 with `grok` at `~/.local/bin/grok`. A headless run of `grok -p 'Reply with the single word pong.' --output-format stream-json --no-memory --no-plan --permission-mode bypassPermissions` printed NDJSON and exited. The lines were `system`, `user`, `thinking`, `assistant`, and `result`. The `assistant` line uses the same `message.content` text blocks as Claude. The `result` usage object uses `inputTokens` and `outputTokens`. Claude's parser reads `input_tokens` and `output_tokens`. The init line said `"permissionMode":"default"` even though the command passed `bypassPermissions`.

`stamp.Processor` picks a parser from the line's `type`. `system`, `user`, `assistant`, and `result` already map to Claude. `thinking` does not map to either provider, and today that becomes a canonical error event.

## Landing order

1. `provider-table` branches from trunk.
2. `grok-cook` waits for `provider-table`.

`grok-cook` changes how a cook edits files. It waits for your review before merge. `provider-table` does not, as long as its argv check matches trunk.

## provider-table

- [x] Depends on trunk.
- [x] Files it may touch are `dispatcher/command.go`, `dispatcher/process_dispatcher.go`, `dispatcher/types.go`, `config/parse.go`, `config/diagnostics.go`, `main.go`, and `loop/builtin_bootstrap.go`, plus the tests next to those files.
- [x] One change. Replace the Claude and Codex switches with one agent record. The record holds the binary name, the config field, the repair model, the history directory, whether stdin is closed after the prompt, and the function that builds argv. Config's allowlist and the dispatcher both read that record. A test fails when a name exists on only one side.
- [x] Result you see. Claude and Codex argv are unchanged. Before the grok record, `routing.defaults.provider = "grok"` was rejected.
- [x] Unit. `go test ./dispatcher/ ./parse/ ./config/ ./stamp/` passes, and a test prints the Claude argv and the Codex argv from the record.
- [x] Live. `TestBuildCmdDefaultArgv` calls `buildCmd` for Claude and Codex. Claude is `claude --output-format stream-json --verbose --permission-mode bypassPermissions --input-format stream-json`. Codex is `codex exec --dangerously-bypass-approvals-and-sandbox --skip-git-repo-check --json`.
- [x] Perf. After the change, warm `go test -count=1` was dispatcher 0.542s, parse 0.199s, config 0.021s, stamp 0.782s. Each is under twice the trunk baseline.

## grok-cook

- [x] Depends on `provider-table`.
- [x] Files it may touch are the agent record, `parse/grok.go`, `parse/registry.go`, `stamp/processor.go`, `dispatcher/session_base.go`, `config` allowlist through the record, and a fixture under the parse fixtures directory.
- [x] One change. Add the `grok` record and parse a real `stream-json` log with the session's provider, not by guessing from `type`.
- [x] The record's argv is `grok -p --output-format stream-json --no-memory --no-plan --permission-mode bypassPermissions --always-approve`, then `--model` only when the stage sets one, `--max-turns` when set, `--effort` when set, and `--rules` when there is a system preamble. The prompt is written to stdin and stdin is closed. `cmd.Dir` is the stage worktree. Do not pass `--worktree`. The controller is the noop controller. An empty repair model omits `--model` so the CLI picks its own default.
- [x] First save a fixture from one real run that writes a file. Every line in that fixture parses. A `tool_call` line with `subtype` `started` becomes one action, `tool:` plus `tool_call.function.name`. A `completed` line becomes no event. A `thinking` line becomes no event. A `result` line becomes a result, and token counts come from `inputTokens` and `outputTokens`. A later unknown line type becomes no event, not a routing error.
- [x] Result you see. A stage with `provider = "grok"` writes a file in its worktree and the process exits.
- [x] Unit. The fixture test fails if a line in the fixture returns an error or if the `result` line reports zero tokens.
- [x] Live. On 2026-12-09, in `/tmp/grok-pong-cook`, the same argv wrote `pong.txt` containing `pong` and exited 0. Nobody answered a prompt. The init line still said `permissionMode` `default`, and the file was written.
- [x] Perf. Parser time on that fixture, in the unit test, fails if it exceeds 50ms. The CLI's own 12.7s on the text probe is the model call, not this parser, so it is not the gate.

## Out

Sprites, Cursor, live steering, and a Grok HTTP client are out. `grok -p` exits, so there is no open stdin session to steer.
