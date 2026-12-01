# Claude Stream-JSON Input Exits Only on Stdin EOF

- With `--input-format stream-json`, Claude CLI emits `result` at the end of a turn and then waits for the next user message. It exits only when stdin closes.
- Measured 2026-12-01 (CLI 2.1.333): stdin held open → `result` at ~4s, exit at 60s when stdin closed. Stdin closed after the prompt → exit at 4s.
- Symptom when Noodle forgot this: every Claude session lingered after its result. Cooks were reaped by the monitor's terminal-claims repair, but the scheduler is exempt from it, so it stayed "running" and blocked every later schedule pass. New todos never became orders.
- Fix: `claudeController` closes stdin when a normal turn's `result` arrives with no queued prompt (state `turnClosed`, `Steerable() == false`). A `result` that answers an interrupt keeps stdin open, because the steer sends the next prompt.
- Regression tests: `TestProcessSessionClaudeExitsAfterTurnCompletes`, `TestClaudeControllerResultClosesStdinAfterFinalTurn`, `TestClaudeControllerResultAfterInterruptKeepsStdinOpen`.

See also [[codebase/claude-code-ndjson-protocol]], [[codebase/scheduler-steer-alias-prefers-live-session]], [[principles/fix-root-causes]]
