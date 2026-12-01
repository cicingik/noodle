# Finding: Noodle bug hunt, 2026-12-01

Status: open. Tracked as backlog todos #120–#125 in `brain/todos.md`.
Method: five parallel hunts, one per subsystem. A bug is listed only if it has a failing repro test, and each
one was re-run against `main` (82d2921). `go test -race` was clean in every package, so these are logic bugs.

## Repro tests

Copies live in `docs/findings/_bug-hunt-2026-12-01-repros/<package>/`. The leading `_` keeps them out of
`go test ./...`. To run one, copy it into the matching package and run:

```
go test ./<package>/ -run 'Bughunt|BugHunt|TestRepro' -count=1 -v
```

## Fix first (in this order)

1. **Errored final turn still hangs the session** (gap in this branch's stdin fix). Claude's `result`
   with `is_error` (max turns, budget cap, API error) parses as canonical `error` (`parse/claude.go:130`).
   The controller only ends a turn on `result`, so stdin stays open. The monitor only treats `result` as
   completed, so it never reaps the session either. `error` also comes from mid-turn lines
   (`parse/claude.go:78`, `:176`), so the parser has to mark the turn end explicitly.
   Repro: `dispatcher/TestBughuntControllerStuckAfterErrorResult`.
2. **Merge deletes uncommitted worktree changes** (`worktree/commands_merge.go:57-80`,
   `commands_cleanup.go:82`). Merge stashes, rebases, pops the changes back, merges, then runs
   `worktree remove --force`. Repro: `worktree/TestReproMergeDestroysUncommittedChanges`.
   Still fails with the `fix/runtime-watcher-self-trigger` work in progress.
3. **Final stdout lost when the child exits** (`dispatcher/process.go:70,112`). `cmd.Wait()` runs while
   `StdoutPipe` is still being read and closes it on exit. A trailing `result` is dropped, so the session
   is classified `failed: no turn completed` despite exit 0. Repros:
   `dispatcher/TestBughuntStdoutLostAfterExit`, `TestBughuntFinalResultLostWhenReaderLags`.
4. **Acknowledged control commands are lost** (`server/server.go:323-341` vs `loop/control.go:95-112`).
   The server appends to `control.ndjson` without `control.lock`, and the loop truncates the file after
   applying it. 1682 of 2000 concurrent commands were lost. Repros:
   `loop/TestBugHuntControlCommandAppendedDuringProcessingIsLost`, `TestBugHuntControlCommandConcurrentAppendLoss`.
5. **Removing an order while its cook runs crashes the loop** (`loop/pending_review.go:203`). This happens
   through `skip` (`control_orders.go:136`), steering the scheduler while it's idle (`cook_steer.go:53` →
   `schedule.go:363`), and orders-validation recovery (`loop_cycle_pipeline.go:354`). On completion,
   `Cycle` returns "canonical order missing" and `Loop.Run` exits, after the worktree was already merged.
   Repros: `loop/TestBugHuntSteerScheduleWhileCookRunningCrashesCycleOnCompletion`,
   `TestBugHuntSkipWhileCookingCrashesCycleOnCompletion`.
6. **Duplicate enqueue wipes the whole queue** (`loop/control_orders.go:57` → `loop_cycle_pipeline.go:354`).
   Repro: `loop/TestBugHuntDuplicateEnqueueWipesWholeQueue`.

## Other high-severity bugs

- **Crashed adopted session is merged as a success** (`loop/session_meta_repair.go:93`, `monitor/derive.go:41`).
  `claims.Failed` is never set, and `exited` maps to completed.
  Repro: `loop/TestBugHuntAdoptedSessionCrashMidWorkIsMergedAsSuccess`.
- **Silent sprites session marked exited, then killed and advanced** (`monitor/observer.go:58`). The
  heartbeat is event-driven with a 60s window. Repro: `monitor/TestBughuntSilentSpritesSessionMarkedExited`.
- **Monitor signals a reused PID's process group** (`monitor/pid_observer_unix.go:23`). It does not check
  process identity. Repro: `monitor/TestBughuntMonitorKillsUnrelatedProcessHoldingStalePID`.
- **Monitor kills a session working on its second turn** (`monitor/claims.go:89`). `Completed` stays set
  once any `result` appears. Repro: `monitor/TestBughuntMonitorKillsSessionWorkingOnSecondTurn`.

## Medium

- One malformed stdout line stops the reader. The child then blocks on a full pipe and the session never
  ends (`stamp/processor.go:72`). Repro: `dispatcher/TestBughuntMalformedLineStallsSession`.
- Stopping a non-steerable (codex) cook leaves its order stuck "running" (`loop/control.go:347`).
  Repro: `loop/TestBugHuntStopNonSteerableCookLeavesOrderStuckRunning`.
- An adopted session that dies after the monitor pass is never completed (`loop/reconcile.go:666`).
  Repro: `loop/TestBugHuntAdoptedSessionDyingAfterMonitorPassIsNeverCompleted`.
- `add-stage` on an in-flight order inserts the stage before the running one, so the completion is
  credited to the wrong stage (`loop/control_scheduler.go:100`).
  Repro: `loop/TestBugHuntAddStageBeforeRunningStageMisattributesCompletion`.
- The server rejects `add-stage` and `park-review`, which the loop supports (`server/ws_hub.go:354`).
  Repro: `server/TestBugHuntControlRejectsLoopSupportedActions`.
- A repeated id-less control command is dropped by its content-hash id (`loop/control.go:149`).
  Repro: `loop/TestBugHuntRepeatedIDlessCommandSilentlyDropped`.
- Same-group stages never run concurrently, though the schema says they do (`internal/dispatch/dispatch.go:44`).
  Repros: `internal/dispatch/TestBugHuntSameGroupStagesDispatchConcurrently`, `TestBugHuntSameGroupSiblingNotBlockedByRunningStage`.
- Snapshot never links a running stage to its live session (`internal/snapshot/snapshot_builder.go:112`).
  Repro: `internal/snapshot/TestBugHuntRunningStageGetsLiveSessionID`.
- The worktree hook fails open when `.noodle.toml` is broken, and `git -C`, `--no-pager` and `pwd && cd`
  forms bypass it (`root.go:54`, `worktree/hook.go:19`).
  Repros: `TestReproBrokenConfigDisablesWorktreeHook` (root), `worktree/TestReproHookBypasses`.
- A `---` inside a frontmatter value ends the frontmatter and drops `schedule:` (`skill/frontmatter.go:42`).
  Repro: `skill/TestReproFrontmatterDashesInValueDropSchedule`.
- A sync script failure containing "not found" is reported as a missing script, and the backlog comes back
  empty (`mise/builder.go:321`). Repro: `mise/TestReproSyncFailureMaskedAsMissingScript`.
- One torn line makes a session's event log return 500 (`event/reader.go:89`).
  Repro: `server/TestBugHuntSessionEventsTornLinePoisonsLog`.
- One corrupt canonical log aborts the monitor pass for every later session (`monitor/claims.go:66`).
  Repro: `monitor/TestBughuntOneCorruptCanonicalLogBlocksAllSessions`.

## Low

- Create corrupts `.gitignore` when it has no trailing newline (`worktree/commands.go:24`).
  Repro: `worktree/TestReproCreateCorruptsGitignoreWithoutTrailingNewline`.
- `backlog-add` to an existing section appends at the end of the file (`adapters/main.go:167`).
  Repro: `adapters/TestReproBacklogAddIgnoresExistingSection`.
- Sync strips `#123` issue refs from titles (`adapters/main.go:117`).
  Repro: `adapters/TestReproBacklogSyncStripsIssueNumbersFromTitle`.
- An order ID with whitespace padding survives normalization and is never dispatched (`internal/orderx/orders.go:192`).
  Repros: `internal/orderx/TestBughuntPaddedIDSurvivesPromotionPipeline`, `internal/dispatch/TestBughuntPaddedOrderKeyIsNeverDispatched`.
- A session id with `../` reads `events.ndjson` outside `sessions/` (`server/server.go:179`, localhost only).
  Repro: `server/TestBugHuntSessionEventsPathTraversal`.
- The 64 KiB scanner limit stops `readRecentEvents` at a long line (`mise/builder.go:184`).
  Repro: `mise/TestReproRecentEventsStopAtLongLine`.
- The skills watcher misses skills added after the path is created (`skill/watcher.go:44`). Flaky, 3 of 10 runs.
  Repro: `skill/TestReproWatcherMissesSkillsAddedAfterPathCreated`.
- The effect ledger grows without bound and is rewritten on every event (`internal/reducer/ledger.go`). Trace only.

## Already fixed on `fix/runtime-watcher-self-trigger` (uncommitted)

These fail on `main` and pass with that work in progress applied:

- The loop's own writes to `orders.json` and `control.ndjson` re-trigger cycles: 18,932 cycles in 3s on
  `main`, 3 with the fix.
- A dirty-worktree rebase conflict returned an untyped error, which led to a forced cleanup and `branch -D`.
- Non-force cleanup deleted an unmerged branch on a `master` repo. The swallowed `git cherry` error in
  `countUnmergedCommits` remains, but the trigger is gone.
