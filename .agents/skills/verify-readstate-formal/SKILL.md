---
name: verify-readstate-formal
description: "Run TLA+ formal verification (TLC) on Zeta's cross-device conversation read-state synchronization state machine (helper/internal/readstate, helper/conv, hub/readstate.go, hub/chat/conv.go, hub/chat.go). Use whenever editing read watermarks, auto-mark-read gates, WatchSessions/chatConn reconnect sync, pending-read retry logic, or conv.state/conv.items ordering."
---

# Verify Zeta Read-State Sync (Formal TLA+ Model)

This skill checks Zeta's cross-device conversation read-state protocol with exhaustive TLC model checking (`formal/readstate/ReadStateSync.tla`) so race conditions across `WatchSessions`, `chatConn`, NTP clock rollback, and offline reconnects are caught across every interleaving within the model's bounds.

## Coverage Record

- **Sync commit:** `13c6714a58ea49a1c6d83070851eb124d3edc2c3`
- **Model files:**
  - `formal/readstate/ReadStateSync.tla` (state machine + safety/liveness properties)
  - `formal/readstate/ReadStateSync.cfg` (full strict spec with all properties enabled)
  - `formal/readstate/ReadStateSync_CoreMultiDevice.cfg` (2 clients, 1 turn, 1 disconnect/reconnect)
  - `formal/readstate/ReadStateSync_CoreMultiTurn.cfg` (1 client, 2 turns, 1 disconnect/reconnect, NTP clock rollback)
  - `formal/readstate/ReadStateSync_StrictItems.cfg` (`NoReadBeforeItemsDelivered`)
  - `formal/readstate/ReadStateSync_StrictMono.cfg` (`MonotonicWatermarks`)
  - `formal/readstate/ReadStateSync_StrictTransient.cfg` (transient RPC failure without disconnect)
  - `formal/readstate/ReadStateSync_Chart.cfg` (compact single-client config for full state-graph visualization)
  - `formal/readstate/ReadStateSync.view.mjs` (plain-language state and step labels)
  - `formal/readstate/check.sh` (pinned `tla2tools.jar v1.7.4` one-command runner)

### Covered Code

| File | Functions / Symbols Modeled |
| --- | --- |
| `helper/internal/readstate/store.go` | `Store.RecordTurnFinish`, `Store.markRead`, `Store.Request` (`readstate.watch`, `readstate.mark_read`), `Store.mutate`, `Store.broadcast`, `MergeEntry`, `sendMu` serialization |
| `helper/conv/events.go` | `Conversation.turnFinished` (non-stopped vs `outcomeStopped` isolation) |
| `helper/conv/conv.go` | `Conversation.pushClientDelta` (`conv.state` sent before `conv.items`) |
| `helper/conv/sync.go` | `Conversation.applySyncStateFields` (`conv.state` sent before `conv.items`) |
| `hub/readstate.go` | `readStateReceived` (`Full` snapshot & delta merge), `mergeReadStateEntry`, `maybeAutoMarkRead`, `MarkSeen`, `markReadUpTo`, `sendPendingRead`, `finishMarkRead`, `flushPendingReads`, `SetWindowFocused`, `SetReadingAtBottom` |
| `hub/chat/conv.go` | `Conversation.applyState`, `Conversation.applyItems`, `Conversation.markOpened`, `Conversation.disconnected`, `Conversation.ReadyForRead`, `Conversation.ObservedTurnEnd` |
| `hub/chat.go` | `chatConn.runConnected` (`flushPendingReads` + `maybeAutoMarkRead`) |
| `hub/hostname.go` | `Hub.greeted` (`flushPendingReads` on `WatchSessions` reconnect) |

## Step 1: Check Whether Your Change Touches Covered Code

Run from the Zeta repository root:

```bash
git diff --name-only 13c6714a58ea49a1c6d83070851eb124d3edc2c3..HEAD -- \
  helper/internal/readstate/store.go \
  helper/conv/events.go \
  helper/conv/conv.go \
  helper/conv/sync.go \
  hub/readstate.go \
  hub/chat/conv.go \
  hub/chat.go \
  hub/hostname.go
```

Also check uncommitted changes with `git status --short` and `git diff --name-only`. If any covered file changed since the sync commit, inspect the diff against `formal/readstate/ReadStateSync.tla` before trusting a pass: a passing run on a stale model does not cover new code paths.

## Step 2: Run the Verification

From the Zeta repository root:

```bash
bash formal/readstate/check.sh
```

Useful modes:
- `bash formal/readstate/check.sh` — runs both the core baseline suite (`core-multi-device` + `core-multi-turn-rollback`) and all three strict checks (`strict-items-before-read`, `strict-monotonic-full`, `strict-transient-rpc`). Exits non-zero if any check fails (~20s total).
- `bash formal/readstate/check.sh --core` — runs only the currently-passing core regression checks (~15s).
- `bash formal/readstate/check.sh --strict` — runs only the strict checks (~5s).

`check.sh` pins TLC to `tla2tools.jar v1.7.4` (`sha256: 936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`), downloads and verifies it into `${XDG_CACHE_HOME:-$HOME/.cache}/gate-tools/` if absent, and runs TLC inside a temporary directory so no `states/` folder is left in the repo.

## Step 3: Read Results with `/statechart`

Read every TLC result with the `/statechart` skill instead of hand-parsing raw TLC dumps. Pass `formal/readstate/ReadStateSync.view.mjs` as the view module so states and counterexample paths appear in plain words without TLA+ variable names.

- When a check fails, `/statechart` prints the shortest counterexample path in plain language.
- When visualizing normal transitions as a complete Mermaid graph, use `formal/readstate/ReadStateSync_Chart.cfg` (65 TLC states, 8 chart states, 14 arrows) so the run stays within `/statechart`'s full-graph budget.

## Verified Properties (Plain Language)

| Property | Promise | User Harm Prevented |
| --- | --- | --- |
| `HostWatermarkBounds` | Host `SeenAt` never exceeds host `TurnEnd`. | A future real reply cannot be pre-acknowledged before it finishes. |
| `NoReadWithoutViewingOrManual` | No turn is marked read unless a client was actively viewing a ready conversation at bottom or the user clicked manual mark-seen. | Unfocused windows, scrolled-up views, delayed `mark_read(T1)` RPCs, stopped turns, or NTP clock rollbacks cannot swallow a new unread reply. |
| `NoReadBeforeItemsDelivered` (strict) | Auto-mark-read never marks a turn read before its `conv.items` content arrives on the client. | Dropping connection right after `conv.state` cannot clear unread badges across devices for a reply the user never saw on screen. |
| `QuiescentAgreement` | Once channels are online, watch queues drain, and no read RPC is pending/in-flight, every client matches the host on `TurnEnd`, `SeenAt`, and unread state. | Devices cannot silently disagree on whether a conversation is unread after traffic settles. |
| `MonotonicWatermarks` (strict) | Host `TurnEnd`, host `SeenAt`, and live client `SeenAt` never move backward. | Confirmed-read conversations cannot flicker back to unread when an older reconnect snapshot overtakes a faster RPC reply. |
| `PendingReadEventuallyDrains` | Any locally recorded `pendingRead` eventually reaches the host and clears once channels recover. | A read action on one device cannot stay trapped locally while other devices remain permanently unread. |
| `ClientsEventuallyMatchHost` | Any client behind the host on `TurnEnd` or `SeenAt` eventually converges to the host's state once links recover. | Offline devices always catch up after reconnecting. |

## Known Open Findings at Sync Commit `13c6714a5`

At `13c6714a58ea49a1c6d83070851eb124d3edc2c3`, `--core` passes completely (57,680 distinct states across both core configs), while `--strict` (and default `check.sh`) exits `1` on three real-code bugs confirmed by live Go replay tests:

1. **`NoReadBeforeItemsDelivered` (`strict-items-before-read`):** `helper/conv/conv.go:pushClientDelta` sends `conv.state` (carrying the new `turn_end`) before `conv.items`. On an already-open conversation where `itemsSynced` is still `true`, `hub/chat/conv.go:applyState` advances `observedTurnEnd` and fires `OnState`, causing `hub/readstate.go:maybeAutoMarkRead` to send `readstate.mark_read` before Turn N's `conv.items` arrives.
2. **`MonotonicWatermarks` (`strict-monotonic-full`):** `hub/readstate.go:readStateReceived` replaces `h.readState[backend]` wholesale on `u.Full` instead of preserving `max(prev.SeenAt, e.SeenAt)` for surviving entries. When `WatchSessions` reconnects and queues an older `Full` snapshot (`SeenAt=0`) while a parallel `chatConn` `readstate.mark_read` RPC finishes first (`SeenAt=1`, clearing `pendingRead`), applying the `Full` snapshot rolls `SeenAt` back to `0` and flashes the conversation back to unread until the trailing delta arrives.
3. **`PendingReadEventuallyDrains` (`strict-transient-rpc`):** `hub/readstate.go:finishMarkRead` only retries on `err != nil` when `readNeedsResend[key]` is set. If `MarkSessionRead` fails transiently (timeout or host filelock error) on a steady-state connected `chatConn` with no disconnect, `readInFlight` clears while `pendingRead` remains stuck; local UI stays optimistically read (blocking future `maybeAutoMarkRead` and `MarkSeen`) while the host and other devices stay unread indefinitely.

Do not weaken any property or model transition to hide these findings. When product code fixes one or more of them, update the corresponding TLA+ transition to match the fixed code and confirm the previously failing strict check now passes.

## Step 4: Tell a Real Bug from a Modeling Error

Whenever TLC reports a counterexample:

1. Read the numbered plain-language path with `/statechart`.
2. Map each step directly to its Go function in the coverage table above.
3. Replay the exact step sequence against real Go code (for example via a targeted test using `hub/hubtest` or `helper/conv`'s test harness).
4. Decide:
   - **If the real Go code exhibits the same violation:** it is a **real bug**. Fix the Go code (or report the finding if you were not asked to fix it). Never weaken an invariant to pass.
   - **If a step in the trace is impossible in the real Go code** (for example because a real mutex, guard, or wire ordering forbids that transition): it is a **modeling error**. Tighten the TLA+ action to match the real Go code, cite the exact file and line in a TLA+ comment, and rerun `bash formal/readstate/check.sh`.

## Step 5: Update the Model for Intentional Code Changes

When you intentionally change covered Go code:

1. Update the affected actions and comments in `formal/readstate/ReadStateSync.tla` (and labels in `formal/readstate/ReadStateSync.view.mjs` if new states or actions are added) so every atomic step still corresponds 1-to-1 to an atomic step in Go.
2. Prove every new or modified passing property can fail by temporarily breaking the corresponding guard in a scratch copy and observing TLC report the counterexample.
3. Run `bash formal/readstate/check.sh` and inspect the result with `/statechart`.
4. **Only after confirming the TLA+ spec matches the new code**, update the **Sync commit** hash at the top of this file (and in `formal/readstate/ReadStateSync.tla`'s header comment) to the new commit.

## Scope, Bounds, and What Is Not Covered

- **Checked bounds:**
  - `core-multi-device`: 2 clients (`c1`, `c2`), 1 finished turn, up to 1 disconnect/reconnect (`watch` or `chat`), 0 transient RPC errors (47,577 distinct states).
  - `core-multi-turn-rollback`: 1 client (`c1`), 2 finished turns with NTP clock rollback (`now: 2 -> 1`), up to 1 disconnect/reconnect, 0 transient RPC errors (10,103 distinct states).
  - `strict-*`: targeted bounds (`1–2` clients, `1` turn, `0–1` disconnects, `0–1` transient RPC errors) sufficient to expose every known protocol race.
- **Fairness assumptions:** Weak fairness on host mark-read handling, watch message delivery, RPC completion, and channel reconnect (`WatchSessions` and `chatConn` eventually come back online).
- **Not covered by this TLA+ model:**
  - Android (`app/`) and Windows (`windows/`) UI occlusion, window focus, and scroll-to-bottom detection (verified separately by Kotlin/Go UI tests and `/verify-zeta`).
  - Disk persistence, atomic file rename, JSON corruption recovery, and cross-process OS `filelock` semantics in `helper/internal/readstate/store.go`.
  - Multi-session map interactions (`Archive`, `Forget`, `/clear` `conversation_reset`, `AlertFinished` deduplication across `conv.activity` and `readstate.update`).
  - Scenarios requiring 3+ concurrent clients, 3+ sequential turns, or 2+ simultaneous channel drops.
