# Finding: Noodle scheduler session never exits, blocks new orders

Reported: 2026-12-01 (engineer agent, via Telegram). Owner: Noodle maintainers (not nimbus code).
Status: cause fixed on `main` (b7d1f48, 50c4e71, merged 2026-12-04; not pushed). Cause was A.
Noodle never closed Claude's stdin, and Claude in stream-json input mode exits only on stdin EOF.
The controller now closes stdin after the final turn. No change is needed on our side.
Still open: the two defense-in-depth fixes below (end on final result with a kill timeout, flag stale
heartbeats). Without them, a session that hangs for another reason still blocks scheduling silently.

## Symptom
New todos are not scheduled. Todo #1 (added 11:51) was not picked up until Noodle was restarted at 12:28.

## Evidence
- Scheduler session `.noodle/sessions/schedule-20261201-045044-6105e5/` logged a final "completed"/"success"
  result at 11:50:59 (end of raw.ndjson), then the process never exited (PID 3825879).
- Noodle kept showing it as "active", "alive", "not stuck", "health green" for 36+ minutes, even though the
  heartbeat file stopped updating at 11:50:59 (expected refresh every 30s).
- Only one scheduler runs at a time, so no new scheduling pass started.
- It happened again: `schedule-20261201-052817-d326e5` logged "completed" at 12:28:32 and stayed "running"
  with a frozen heartbeat (PID 3928882).
- Timing made it worse: #1 was added one minute after the scheduler read an empty backlog.
- `.noodle.toml` has no setting for timeouts, heartbeats or session end, so our config does not cause it.
- Claude finished cleanly both times: no permission blocks, no background agents still running.

## Root cause (partly confirmed)
Confirmed in Noodle:
1. Noodle waits for the process to exit and ignores Claude's final result line.
2. The health check does not flag a heartbeat older than its 30s limit.

Unconfirmed: why the Claude process stays open. Two candidates:
- A. Noodle leaves Claude's stdin open after sending the prompt (Noodle bug).
- B. Something in our global Claude setup keeps it alive (the SessionStart hook, global MCP/plugin servers).

## How to tell A from B (about 5 min, on the machine)
1. `ps -o pid,etime,cmd -p <scheduler pid>` and check the input flags.
2. Run the same command by hand with `</dev/null`. If it exits, it's A.
3. If it still hangs, rerun with the hook and MCP servers off to find which one keeps it open (B).

## Suggested fixes
Noodle (the real fix, size S):
- End the session when the final "success" result appears; kill the process if it hasn't exited within about 10s.
- Mark a session stuck once its heartbeat is older than the 30s limit.
- Start a new scheduler run when docs/todos.md changes, even if one is already running.

Our side, only if B is confirmed:
- Give Noodle's Claude runs their own minimal settings file with no SessionStart hook and no global MCP servers.

## Workaround
Restart Noodle if a new todo doesn't show up as an order within about 2 minutes, and again after a build
finishes if QA doesn't start.
