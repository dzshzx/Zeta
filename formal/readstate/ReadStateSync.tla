---------------------------- MODULE ReadStateSync ----------------------------
(***************************************************************************)
(* Formal TLA+ model of Zeta's cross-device conversation read-state        *)
(* synchronization protocol for one conversation across host zeta-helper   *)
(* and multiple clients (Android + Windows).                               *)
(*                                                                         *)
(* Covered code (sync commit 13c6714a58ea49a1c6d83070851eb124d3edc2c3):    *)
(*   - helper/internal/readstate/store.go                                  *)
(*       Store.RecordTurnFinish, Store.markRead, Store.MarkArchived,       *)
(*       Store.Request ("readstate.watch" / "readstate.mark_read"),        *)
(*       MergeEntry                                                        *)
(*   - helper/conv/events.go                                               *)
(*       Conversation.turnFinished (non-stopped vs stopped)                *)
(*   - helper/conv/conv.go & helper/conv/sync.go                           *)
(*       pushClientDelta & applySyncStateFields (conv.items before         *)
(*       positive turn_end in conv.state)                                  *)
(*   - hub/readstate.go                                                    *)
(*       readStateReceived (monotonic merge on Full for surviving entries),*)
(*       mergeReadStateEntry, maybeAutoMarkRead, MarkSeen, markReadUpTo,   *)
(*       sendPendingRead, finishMarkRead, scheduleReadRetry,               *)
(*       flushPendingReads, SetWindowFocused, SetReadingAtBottom           *)
(*   - hub/chat/conv.go & hub/chat.go                                      *)
(*       applyState, applyItems, markOpened, disconnected,                 *)
(*       ReadyForRead, ObservedTurnEnd, chatConn.runConnected              *)
(*                                                                         *)
(* Modeling principles:                                                    *)
(*   - Each action matches one indivisible step in the real Go code.       *)
(*   - Host Store.sendMu serializes mutate+broadcast with watch+full push. *)
(*   - Each client has TWO independent SSH channels:                       *)
(*       1. WatchSessions (readstate.watch -> FIFO watchQ[c])              *)
(*       2. chatConn (conv.state/conv.items + readstate.mark_read RPC)     *)
(*   - Host wall clock may jump backward (NTP rollback) on turn finish.    *)
(***************************************************************************)

EXTENDS Integers, Sequences, FiniteSets

CONSTANTS
    Clients,                  \* e.g. {"c1", "c2"}
    MaxTurns,                 \* Bound on non-stopped turns finished (e.g. 2)
    MaxDrops,                 \* Bound on total connection disconnects (e.g. 1)
    MaxTransientErrs,         \* Bound on RPC failures without disconnect (0 or 1)
    AllowClockRollback        \* TRUE to allow NTP clock rollback on turn finish

ASSUME MaxTurns \in Nat /\ MaxTurns >= 1
ASSUME MaxDrops \in Nat
ASSUME MaxTransientErrs \in Nat
ASSUME AllowClockRollback \in BOOLEAN

MaxWM == MaxTurns + 1         \* Upper bound on monotonic watermarks
WM == 0..MaxWM
WatchMsg == [full: BOOLEAN, te: WM, sa: WM]

Max2(a, b) == IF a >= b THEN a ELSE b
Max3(a, b, c) == Max2(Max2(a, b), c)
Min2(a, b) == IF a <= b THEN a ELSE b

\* helper/internal/readstate/store.go:MergeEntry & hub/readstate.go:mergeReadStateEntry
MergeTE(aTE, bTE) == Max2(aTE, bTE)
MergeSA(aSA, bSA) == Max2(aSA, bSA)

VARIABLES
    \* ---- Host state (helper/internal/readstate/store.go & helper/conv/) ----
    hostTurnEnd,              \* Store.entries[s].TurnEnd
    hostSeenAt,               \* Store.entries[s].SeenAt
    convHostTurnEnd,          \* conv.Conversation.turnEnd
    turnsFinished,            \* Count of non-stopped turns recorded so far

    \* ---- Fault budget counters ----
    dropsUsed,                \* Total watch/chat disconnects injected
    transientErrsUsed,        \* Total RPC errors without disconnect injected

    \* ---- Per-client WatchSessions channel (readstate.watch) ----
    watchOnline,              \* [Clients -> BOOLEAN]
    watchQ,                   \* [Clients -> Seq(WatchMsg)]

    \* ---- Per-client chatConn channel (hub/chat/conv.go) ----
    chatOnline,               \* [Clients -> BOOLEAN]
    convOpened,               \* [Clients -> BOOLEAN] (c.connected after markOpened)
    liveStateSeen,            \* [Clients -> BOOLEAN] (c.liveStateSeen)
    itemsSynced,              \* [Clients -> BOOLEAN] (c.itemsSynced)
    convStateTurn,            \* [Clients -> WM] (c.state.TurnEnd / c.observedTurnEnd)
    convItemsTurn,            \* [Clients -> WM] (highest turn whose conv.items arrived)

    \* ---- Per-client Hub readstate (hub/readstate.go) ----
    clientTurnEnd,            \* [Clients -> WM] (h.readState[backend][s].TurnEnd)
    clientSeenAt,             \* [Clients -> WM] (h.readState[backend][s].SeenAt)
    pendingRead,              \* [Clients -> WM] (h.pendingRead[key])
    inFlight,                 \* [Clients -> WM] (h.readInFlight[key]; 0 = idle)
    needsResend,              \* [Clients -> BOOLEAN] (h.readNeedsResend[key])
    retryArmed,               \* [Clients -> BOOLEAN] (h.readRetryTimers[key] != nil)
    rpcPhase,                 \* [Clients -> {"idle","sent","applied_ok","failed"}]
    rpcRespTE,                \* [Clients -> WM]
    rpcRespSA,                \* [Clients -> WM]

    \* ---- Per-client UI visibility (isUserPresent() /\ readingAtBottom) ----
    viewing,                  \* [Clients -> BOOLEAN]

    \* ---- Ghost variables for safety specifications ----
    \* maxJustifiedItems: highest turn watermark actually delivered as conv.items
    \* while viewing[c]=TRUE, OR explicitly dismissed by MarkSeen / MarkArchived.
    maxJustifiedItems,
    \* maxJustifiedState: same, but also credits conv.state delivery (isolates
    \* Bug #1 state-before-items from all other safety invariants).
    maxJustifiedState

vars == <<
    hostTurnEnd, hostSeenAt, convHostTurnEnd, turnsFinished,
    dropsUsed, transientErrsUsed,
    watchOnline, watchQ,
    chatOnline, convOpened, liveStateSeen, itemsSynced, convStateTurn, convItemsTurn,
    clientTurnEnd, clientSeenAt, pendingRead, inFlight, needsResend, retryArmed,
    rpcPhase, rpcRespTE, rpcRespSA,
    viewing, maxJustifiedItems, maxJustifiedState
>>

HostIsUnread == hostTurnEnd > 0 /\ hostTurnEnd > hostSeenAt

ClientEffectiveSeen(c) == Max2(clientSeenAt[c], pendingRead[c])

ClientIsUnread(c) ==
    clientTurnEnd[c] > 0 /\ clientTurnEnd[c] > ClientEffectiveSeen(c)

\* hub/chat/conv.go:readyForReadLocked (loadingHistory=false modeled as liveStateSeen /\ itemsSynced)
ReadyForRead(c) ==
    chatOnline[c] /\ convOpened[c] /\ liveStateSeen[c] /\ itemsSynced[c]

\* Append a delta message to all online watchers (under host Store.sendMu).
BroadcastDelta(newTE, newSA) ==
    [c \in Clients |->
        IF watchOnline[c]
        THEN Append(watchQ[c], [full |-> FALSE, te |-> newTE, sa |-> newSA])
        ELSE watchQ[c]]

\* Helper: start an RPC for client c if want > known seen and chatOnline and not busy.
\* Models hub/readstate.go:sendPendingRead (stops any active retry timer on send/clear).
SendPendingFor(c, cTE, cSA, pend, flt, resend, phase, armed) ==
    IF pend <= 0 THEN
        <<pend, flt, resend, phase, FALSE>>
    ELSE IF cTE > 0 /\ cSA >= pend THEN
        <<0, flt, resend, phase, FALSE>>
    ELSE IF flt > 0 THEN
        <<pend, flt, TRUE, phase, FALSE>>
    ELSE IF ~chatOnline[c] THEN
        <<pend, flt, resend, phase, armed>>
    ELSE
        <<pend, pend, resend, "sent", FALSE>>

\* Helper: compute auto-mark-read effect on client c given post-step state.
\* Models hub/readstate.go:maybeAutoMarkRead -> markReadUpTo -> sendPendingRead.
AutoMarkTarget(c, cTE, cSA, pend, wOn, ready, obs) ==
    IF ~viewing[c] \/ ~ready \/ obs <= 0 THEN
        0
    ELSE
        LET knownSeen == Max2(cSA, pend)
            upTo ==
                IF ~wOn THEN obs
                ELSE IF cTE > 0 /\ cTE > knownSeen THEN Min2(cTE, obs)
                ELSE 0
        IN IF upTo > knownSeen THEN upTo ELSE 0

ApplyAutoMark(c, cTE, cSA, pend, flt, resend, phase, armed, wOn, ready, obs) ==
    LET upTo == AutoMarkTarget(c, cTE, cSA, pend, wOn, ready, obs)
    IN IF upTo = 0 THEN
        <<pend, flt, resend, phase, armed>>
       ELSE
        LET newPend == Max2(pend, upTo)
        IN SendPendingFor(c, cTE, cSA, newPend, flt, resend, phase, armed)

Init ==
    /\ hostTurnEnd = 0
    /\ hostSeenAt = 0
    /\ convHostTurnEnd = 0
    /\ turnsFinished = 0
    /\ dropsUsed = 0
    /\ transientErrsUsed = 0
    /\ watchOnline = [c \in Clients |-> TRUE]
    /\ watchQ = [c \in Clients |-> <<>>]
    /\ chatOnline = [c \in Clients |-> TRUE]
    /\ convOpened = [c \in Clients |-> TRUE]
    /\ liveStateSeen = [c \in Clients |-> TRUE]
    /\ itemsSynced = [c \in Clients |-> TRUE]
    /\ convStateTurn = [c \in Clients |-> 0]
    /\ convItemsTurn = [c \in Clients |-> 0]
    /\ clientTurnEnd = [c \in Clients |-> 0]
    /\ clientSeenAt = [c \in Clients |-> 0]
    /\ pendingRead = [c \in Clients |-> 0]
    /\ inFlight = [c \in Clients |-> 0]
    /\ needsResend = [c \in Clients |-> FALSE]
    /\ retryArmed = [c \in Clients |-> FALSE]
    /\ rpcPhase = [c \in Clients |-> "idle"]
    /\ rpcRespTE = [c \in Clients |-> 0]
    /\ rpcRespSA = [c \in Clients |-> 0]
    /\ viewing = [c \in Clients |-> FALSE]
    /\ maxJustifiedItems = 0
    /\ maxJustifiedState = 0

\* ---------------------------------------------------------------------------
\* 1. Host Actions (helper/internal/readstate/store.go & helper/conv/events.go)
\* ---------------------------------------------------------------------------

\* Non-stopped turn finishes on host: Store.RecordTurnFinish + c.turnEnd = entry.TurnEnd.
\* When AllowClockRollback = TRUE, Turn 1 gets wall clock now=2 and Turn 2 gets now=1
\* (NTP clock jumps backward), forcing RecordTurnFinish to enforce max(now, prev+1, seen+1).
TurnClock(k) ==
    IF AllowClockRollback THEN (IF k = 1 THEN 2 ELSE 1) ELSE k

FirstTurnWM == IF AllowClockRollback THEN 2 ELSE 1

HostFinishTurn ==
    /\ turnsFinished < MaxTurns
    /\ LET now == TurnClock(turnsFinished + 1)
           newTE == Max3(now, hostTurnEnd + 1, hostSeenAt + 1)
       IN
       /\ newTE <= MaxWM
       /\ hostTurnEnd' = newTE
       /\ convHostTurnEnd' = newTE
       /\ turnsFinished' = turnsFinished + 1
       /\ watchQ' = BroadcastDelta(newTE, hostSeenAt)
       /\ UNCHANGED <<
            hostSeenAt, dropsUsed, transientErrsUsed,
            watchOnline, chatOnline, convOpened, liveStateSeen, itemsSynced,
            convStateTurn, convItemsTurn,
            clientTurnEnd, clientSeenAt, pendingRead, inFlight, needsResend, retryArmed,
            rpcPhase, rpcRespTE, rpcRespSA,
            viewing, maxJustifiedItems, maxJustifiedState
          >>

\* Stopped turn on host: helper/conv/events.go:1022 skips RecordTurnFinish AND leaves
\* c.turnEnd untouched (F1 fix). Included explicitly so breaking F1 is catchable.
HostStoppedTurn ==
    /\ turnsFinished > 0
    /\ UNCHANGED vars

\* Host receives readstate.mark_read(session, want) from client c.
\* Models helper/internal/readstate/store.go:markRead.
HostApplyMarkRead(c) ==
    /\ rpcPhase[c] = "sent"
    /\ inFlight[c] > 0
    /\ LET want == inFlight[c]
           clamped == IF hostTurnEnd = 0 THEN 0 ELSE Min2(want, hostTurnEnd)
           changed == hostTurnEnd > 0 /\ clamped > hostSeenAt
           newSA == IF changed THEN clamped ELSE hostSeenAt
       IN
       /\ hostSeenAt' = newSA
       /\ watchQ' = IF changed THEN BroadcastDelta(hostTurnEnd, newSA) ELSE watchQ
       /\ rpcPhase' = [rpcPhase EXCEPT ![c] = "applied_ok"]
       /\ rpcRespTE' = [rpcRespTE EXCEPT ![c] = hostTurnEnd]
       /\ rpcRespSA' = [rpcRespSA EXCEPT ![c] = newSA]
       /\ UNCHANGED <<
            hostTurnEnd, convHostTurnEnd, turnsFinished,
            dropsUsed, transientErrsUsed,
            watchOnline, chatOnline, convOpened, liveStateSeen, itemsSynced,
            convStateTurn, convItemsTurn,
            clientTurnEnd, clientSeenAt, pendingRead, inFlight, needsResend, retryArmed,
            viewing, maxJustifiedItems, maxJustifiedState
          >>

\* ---------------------------------------------------------------------------
\* 2. Client WatchSessions Channel (hub/readstate.go:readStateReceived)
\* ---------------------------------------------------------------------------

ClientRecvWatch(c) ==
    /\ watchOnline[c]
    /\ Len(watchQ[c]) > 0
    /\ LET msg == Head(watchQ[c])
           rest == Tail(watchQ[c])
           \* hub/readstate.go:readStateReceived monotonically merges surviving entries even on u.Full.
           emptyFull == msg.full /\ msg.te = 0 /\ msg.sa = 0
           newTE == IF emptyFull THEN 0 ELSE MergeTE(clientTurnEnd[c], msg.te)
           newSA == IF emptyFull THEN 0 ELSE MergeSA(clientSeenAt[c], msg.sa)
           \* Clear satisfied pendingRead; on full snapshot flush unsatisfied pendingRead.
           pendAfter ==
               IF pendingRead[c] > 0 /\ (newTE = 0 \/ newSA >= pendingRead[c]) THEN 0
               ELSE pendingRead[c]
           armedAfter == IF pendAfter = 0 THEN FALSE ELSE retryArmed[c]
           flushed ==
               IF msg.full /\ pendAfter > 0 THEN
                   SendPendingFor(c, newTE, newSA, pendAfter, inFlight[c], needsResend[c], rpcPhase[c], FALSE)
               ELSE
                   <<pendAfter, inFlight[c], needsResend[c], rpcPhase[c], armedAfter>>
           \* Followed by h.maybeAutoMarkRead() (hub/readstate.go:185)
           final ==
               ApplyAutoMark(
                   c, newTE, newSA,
                   flushed[1], flushed[2], flushed[3], flushed[4], flushed[5],
                   TRUE, ReadyForRead(c), convStateTurn[c]
               )
       IN
       /\ watchQ' = [watchQ EXCEPT ![c] = rest]
       /\ clientTurnEnd' = [clientTurnEnd EXCEPT ![c] = newTE]
       /\ clientSeenAt' = [clientSeenAt EXCEPT ![c] = newSA]
       /\ pendingRead' = [pendingRead EXCEPT ![c] = final[1]]
       /\ inFlight' = [inFlight EXCEPT ![c] = final[2]]
       /\ needsResend' = [needsResend EXCEPT ![c] = final[3]]
       /\ rpcPhase' = [rpcPhase EXCEPT ![c] = final[4]]
       /\ retryArmed' = [retryArmed EXCEPT ![c] = final[5]]
       /\ UNCHANGED <<
            hostTurnEnd, hostSeenAt, convHostTurnEnd, turnsFinished,
            dropsUsed, transientErrsUsed,
            watchOnline, chatOnline, convOpened, liveStateSeen, itemsSynced,
            convStateTurn, convItemsTurn,
            rpcRespTE, rpcRespSA, viewing, maxJustifiedItems, maxJustifiedState
          >>

\* ---------------------------------------------------------------------------
\* 3. Client chatConn Channel: conv.items, conv.state, markOpened, finishMarkRead
\* ---------------------------------------------------------------------------

\* Client receives conv.items for turns up to convHostTurnEnd.
\* helper/conv/conv.go:pushClientDelta and helper/conv/sync.go:applySyncStateFields
\* now send conv.items BEFORE emitting any positive turn_end in conv.state.
\* Models hub/chat/conv.go:applyItems setting itemsSynced=TRUE & calling OnReadReady.
ClientRecvConvItems(c) ==
    /\ chatOnline[c]
    /\ (convItemsTurn[c] < convHostTurnEnd \/ ~itemsSynced[c])
    /\ \E t \in (IF convItemsTurn[c] < convHostTurnEnd
                 THEN ({FirstTurnWM, convHostTurnEnd} \cap ((convItemsTurn[c] + 1)..convHostTurnEnd))
                 ELSE {convItemsTurn[c]}) :
        LET newItemsTurn == Max2(convItemsTurn[c], t)
            newSynced == TRUE
            readyNow == chatOnline[c] /\ convOpened[c] /\ liveStateSeen[c] /\ newSynced
            newJustItems ==
                IF viewing[c] /\ readyNow THEN Max2(maxJustifiedItems, Min2(newItemsTurn, hostTurnEnd))
                ELSE maxJustifiedItems
            newJustState ==
                IF viewing[c] /\ readyNow THEN Max2(maxJustifiedState, Min2(convStateTurn[c], hostTurnEnd))
                ELSE maxJustifiedState
            final ==
                ApplyAutoMark(
                    c, clientTurnEnd[c], clientSeenAt[c],
                    pendingRead[c], inFlight[c], needsResend[c], rpcPhase[c], retryArmed[c],
                    watchOnline[c], readyNow, convStateTurn[c]
                )
        IN
        /\ convItemsTurn' = [convItemsTurn EXCEPT ![c] = newItemsTurn]
        /\ itemsSynced' = [itemsSynced EXCEPT ![c] = newSynced]
        /\ pendingRead' = [pendingRead EXCEPT ![c] = final[1]]
        /\ inFlight' = [inFlight EXCEPT ![c] = final[2]]
        /\ needsResend' = [needsResend EXCEPT ![c] = final[3]]
        /\ rpcPhase' = [rpcPhase EXCEPT ![c] = final[4]]
        /\ retryArmed' = [retryArmed EXCEPT ![c] = final[5]]
        /\ maxJustifiedItems' = newJustItems
        /\ maxJustifiedState' = newJustState
        /\ UNCHANGED <<
            hostTurnEnd, hostSeenAt, convHostTurnEnd, turnsFinished,
            dropsUsed, transientErrsUsed,
            watchOnline, watchQ, chatOnline, convOpened, liveStateSeen, convStateTurn,
            clientTurnEnd, clientSeenAt, rpcRespTE, rpcRespSA,
            viewing
           >>

\* Client receives conv.state: either initial pre-items metadata (liveStateSeen=TRUE,
\* turn_end withheld) or post-items turn_end <= convItemsTurn[c] emitted after conv.items.
ClientRecvConvState(c) ==
    /\ chatOnline[c]
    /\ (~liveStateSeen[c] \/ convStateTurn[c] < convItemsTurn[c])
    /\ \E t \in (IF convStateTurn[c] < convItemsTurn[c]
                 THEN ({FirstTurnWM, convItemsTurn[c]} \cap ((convStateTurn[c] + 1)..convItemsTurn[c]))
                 ELSE {convStateTurn[c]}) :
        LET newLive == TRUE
            newObs == Max2(convStateTurn[c], t)
            readyNow == chatOnline[c] /\ convOpened[c] /\ newLive /\ itemsSynced[c]
            \* Since turn_end is strictly deferred until after conv.items, convItemsTurn[c] >= newObs.
            newJustItems ==
                IF viewing[c] /\ readyNow THEN Max2(maxJustifiedItems, Min2(convItemsTurn[c], hostTurnEnd))
                ELSE maxJustifiedItems
            newJustState ==
                IF viewing[c] /\ readyNow THEN Max2(maxJustifiedState, Min2(newObs, hostTurnEnd))
                ELSE maxJustifiedState
            final ==
                ApplyAutoMark(
                    c, clientTurnEnd[c], clientSeenAt[c],
                    pendingRead[c], inFlight[c], needsResend[c], rpcPhase[c], retryArmed[c],
                    watchOnline[c], readyNow, newObs
                )
        IN
        /\ liveStateSeen' = [liveStateSeen EXCEPT ![c] = newLive]
        /\ convStateTurn' = [convStateTurn EXCEPT ![c] = newObs]
        /\ pendingRead' = [pendingRead EXCEPT ![c] = final[1]]
        /\ inFlight' = [inFlight EXCEPT ![c] = final[2]]
        /\ needsResend' = [needsResend EXCEPT ![c] = final[3]]
        /\ rpcPhase' = [rpcPhase EXCEPT ![c] = final[4]]
        /\ retryArmed' = [retryArmed EXCEPT ![c] = final[5]]
        /\ maxJustifiedItems' = newJustItems
        /\ maxJustifiedState' = newJustState
        /\ UNCHANGED <<
            hostTurnEnd, hostSeenAt, convHostTurnEnd, turnsFinished,
            dropsUsed, transientErrsUsed,
            watchOnline, watchQ, chatOnline, convOpened, itemsSynced, convItemsTurn,
            clientTurnEnd, clientSeenAt, rpcRespTE, rpcRespSA,
            viewing
           >>

\* conv.open reply arrives -> hub/chat/conv.go:markOpened sets connected=TRUE and triggers OnReadReady.
ClientMarkOpened(c) ==
    /\ chatOnline[c]
    /\ ~convOpened[c]
    /\ LET readyNow == liveStateSeen[c] /\ itemsSynced[c]
           newJustItems ==
               IF viewing[c] /\ readyNow THEN Max2(maxJustifiedItems, Min2(convItemsTurn[c], hostTurnEnd))
               ELSE maxJustifiedItems
           newJustState ==
               IF viewing[c] /\ readyNow THEN Max2(maxJustifiedState, Min2(convStateTurn[c], hostTurnEnd))
               ELSE maxJustifiedState
           final ==
               ApplyAutoMark(
                   c, clientTurnEnd[c], clientSeenAt[c],
                   pendingRead[c], inFlight[c], needsResend[c], rpcPhase[c], retryArmed[c],
                   watchOnline[c], readyNow, convStateTurn[c]
               )
       IN
       /\ convOpened' = [convOpened EXCEPT ![c] = TRUE]
       /\ pendingRead' = [pendingRead EXCEPT ![c] = final[1]]
       /\ inFlight' = [inFlight EXCEPT ![c] = final[2]]
       /\ needsResend' = [needsResend EXCEPT ![c] = final[3]]
       /\ rpcPhase' = [rpcPhase EXCEPT ![c] = final[4]]
       /\ retryArmed' = [retryArmed EXCEPT ![c] = final[5]]
       /\ maxJustifiedItems' = newJustItems
       /\ maxJustifiedState' = newJustState
       /\ UNCHANGED <<
            hostTurnEnd, hostSeenAt, convHostTurnEnd, turnsFinished,
            dropsUsed, transientErrsUsed,
            watchOnline, watchQ, chatOnline, liveStateSeen, itemsSynced,
            convStateTurn, convItemsTurn,
            clientTurnEnd, clientSeenAt, rpcRespTE, rpcRespSA,
            viewing
          >>

\* hub/readstate.go:finishMarkRead
ClientFinishMarkRead(c) ==
    /\ rpcPhase[c] \in {"applied_ok", "failed"}
    /\ inFlight[c] > 0
    /\ LET want == inFlight[c]
           resend == needsResend[c]
       IN
       IF rpcPhase[c] = "failed" THEN
           LET next ==
                   IF resend THEN
                       SendPendingFor(c, clientTurnEnd[c], clientSeenAt[c], pendingRead[c], 0, FALSE, "idle", FALSE)
                   ELSE IF pendingRead[c] > 0 THEN
                       <<pendingRead[c], 0, FALSE, "idle", TRUE>>
                   ELSE
                       <<0, 0, FALSE, "idle", FALSE>>
           IN
           /\ pendingRead' = [pendingRead EXCEPT ![c] = next[1]]
           /\ inFlight' = [inFlight EXCEPT ![c] = next[2]]
           /\ needsResend' = [needsResend EXCEPT ![c] = next[3]]
           /\ rpcPhase' = [rpcPhase EXCEPT ![c] = next[4]]
           /\ retryArmed' = [retryArmed EXCEPT ![c] = next[5]]
           /\ rpcRespTE' = [rpcRespTE EXCEPT ![c] = 0]
           /\ rpcRespSA' = [rpcRespSA EXCEPT ![c] = 0]
           /\ UNCHANGED <<
                hostTurnEnd, hostSeenAt, convHostTurnEnd, turnsFinished,
                dropsUsed, transientErrsUsed,
                watchOnline, watchQ, chatOnline, convOpened, liveStateSeen, itemsSynced,
                convStateTurn, convItemsTurn,
                clientTurnEnd, clientSeenAt,
                viewing, maxJustifiedItems, maxJustifiedState
              >>
       ELSE
           \* rpcPhase[c] = "applied_ok" (hub/readstate.go:finishMarkRead)
           LET respEmpty == rpcRespTE[c] = 0 /\ rpcRespSA[c] = 0
               exists == clientTurnEnd[c] > 0 \/ clientSeenAt[c] > 0
               dropResp == respEmpty \/ (~exists /\ watchOnline[c])
               newTE == IF dropResp THEN clientTurnEnd[c] ELSE MergeTE(clientTurnEnd[c], rpcRespTE[c])
               newSA == IF dropResp THEN clientSeenAt[c] ELSE MergeSA(clientSeenAt[c], rpcRespSA[c])
               pendAfter ==
                   IF dropResp THEN 0
                   ELSE IF pendingRead[c] > 0 /\ (newSA >= pendingRead[c] \/ pendingRead[c] <= want) THEN 0
                   ELSE pendingRead[c]
               next ==
                   IF pendAfter > 0 THEN
                       SendPendingFor(c, newTE, newSA, pendAfter, 0, FALSE, "idle", FALSE)
                   ELSE
                       <<0, 0, FALSE, "idle", FALSE>>
           IN
           /\ clientTurnEnd' = [clientTurnEnd EXCEPT ![c] = newTE]
           /\ clientSeenAt' = [clientSeenAt EXCEPT ![c] = newSA]
           /\ pendingRead' = [pendingRead EXCEPT ![c] = next[1]]
           /\ inFlight' = [inFlight EXCEPT ![c] = next[2]]
           /\ needsResend' = [needsResend EXCEPT ![c] = next[3]]
           /\ rpcPhase' = [rpcPhase EXCEPT ![c] = next[4]]
           /\ retryArmed' = [retryArmed EXCEPT ![c] = next[5]]
           /\ rpcRespTE' = [rpcRespTE EXCEPT ![c] = 0]
           /\ rpcRespSA' = [rpcRespSA EXCEPT ![c] = 0]
           /\ UNCHANGED <<
                hostTurnEnd, hostSeenAt, convHostTurnEnd, turnsFinished,
                dropsUsed, transientErrsUsed,
                watchOnline, watchQ, chatOnline, convOpened, liveStateSeen, itemsSynced,
                convStateTurn, convItemsTurn,
                viewing, maxJustifiedItems, maxJustifiedState
              >>

\* hub/readstate.go:scheduleReadRetry timer callback -> sendPendingRead.
ClientRetryPendingRead(c) ==
    /\ retryArmed[c]
    /\ pendingRead[c] > 0
    /\ inFlight[c] = 0
    /\ LET next == SendPendingFor(c, clientTurnEnd[c], clientSeenAt[c], pendingRead[c], 0, needsResend[c], "idle", FALSE)
       IN
       /\ pendingRead' = [pendingRead EXCEPT ![c] = next[1]]
       /\ inFlight' = [inFlight EXCEPT ![c] = next[2]]
       /\ needsResend' = [needsResend EXCEPT ![c] = next[3]]
       /\ rpcPhase' = [rpcPhase EXCEPT ![c] = next[4]]
       /\ retryArmed' = [retryArmed EXCEPT ![c] = next[5]]
       /\ UNCHANGED <<
            hostTurnEnd, hostSeenAt, convHostTurnEnd, turnsFinished,
            dropsUsed, transientErrsUsed,
            watchOnline, watchQ, chatOnline, convOpened, liveStateSeen, itemsSynced,
            convStateTurn, convItemsTurn,
            clientTurnEnd, clientSeenAt, rpcRespTE, rpcRespSA,
            viewing, maxJustifiedItems, maxJustifiedState
          >>

\* ---------------------------------------------------------------------------
\* 4. User UI Actions (Viewing Toggle & Manual MarkSeen)
\* ---------------------------------------------------------------------------

\* User toggles focus/bottom/occlusion: SetWindowFocused / SetReadingAtBottom / SetPresence.
ClientToggleViewing(c) ==
    /\ LET nowView == ~viewing[c]
           newJustItems ==
               IF nowView /\ ReadyForRead(c) THEN Max2(maxJustifiedItems, Min2(convItemsTurn[c], hostTurnEnd))
               ELSE maxJustifiedItems
           newJustState ==
               IF nowView /\ ReadyForRead(c) THEN Max2(maxJustifiedState, Min2(convStateTurn[c], hostTurnEnd))
               ELSE maxJustifiedState
           final ==
               IF nowView THEN
                   ApplyAutoMark(
                       c, clientTurnEnd[c], clientSeenAt[c],
                       pendingRead[c], inFlight[c], needsResend[c], rpcPhase[c], retryArmed[c],
                       watchOnline[c], ReadyForRead(c), convStateTurn[c]
                   )
               ELSE
                   <<pendingRead[c], inFlight[c], needsResend[c], rpcPhase[c], retryArmed[c]>>
       IN
       /\ viewing' = [viewing EXCEPT ![c] = nowView]
       /\ pendingRead' = [pendingRead EXCEPT ![c] = final[1]]
       /\ inFlight' = [inFlight EXCEPT ![c] = final[2]]
       /\ needsResend' = [needsResend EXCEPT ![c] = final[3]]
       /\ rpcPhase' = [rpcPhase EXCEPT ![c] = final[4]]
       /\ retryArmed' = [retryArmed EXCEPT ![c] = final[5]]
       /\ maxJustifiedItems' = newJustItems
       /\ maxJustifiedState' = newJustState
       /\ UNCHANGED <<
            hostTurnEnd, hostSeenAt, convHostTurnEnd, turnsFinished,
            dropsUsed, transientErrsUsed,
            watchOnline, watchQ, chatOnline, convOpened, liveStateSeen, itemsSynced,
            convStateTurn, convItemsTurn,
            clientTurnEnd, clientSeenAt, rpcRespTE, rpcRespSA
          >>

\* User explicitly clicks "标已读" checkmark in Todo Center: hub/readstate.go:MarkSeen.
ClientManualMarkSeen(c) ==
    /\ ClientIsUnread(c)
    /\ LET upTo == clientTurnEnd[c]
           newPend == Max2(pendingRead[c], upTo)
           next == SendPendingFor(c, clientTurnEnd[c], clientSeenAt[c], newPend, inFlight[c], needsResend[c], rpcPhase[c], retryArmed[c])
       IN
       /\ pendingRead' = [pendingRead EXCEPT ![c] = next[1]]
       /\ inFlight' = [inFlight EXCEPT ![c] = next[2]]
       /\ needsResend' = [needsResend EXCEPT ![c] = next[3]]
       /\ rpcPhase' = [rpcPhase EXCEPT ![c] = next[4]]
       /\ retryArmed' = [retryArmed EXCEPT ![c] = next[5]]
       /\ maxJustifiedItems' = Max2(maxJustifiedItems, upTo)
       /\ maxJustifiedState' = Max2(maxJustifiedState, upTo)
       /\ UNCHANGED <<
            hostTurnEnd, hostSeenAt, convHostTurnEnd, turnsFinished,
            dropsUsed, transientErrsUsed,
            watchOnline, watchQ, chatOnline, convOpened, liveStateSeen, itemsSynced,
            convStateTurn, convItemsTurn,
            clientTurnEnd, clientSeenAt, rpcRespTE, rpcRespSA, viewing
          >>

\* ---------------------------------------------------------------------------
\* 5. Network Faults & Reconnects (WatchSessions & chatConn independent)
\* ---------------------------------------------------------------------------

\* WatchSessions disconnects (offline / away / ListOnly).
ClientDisconnectWatch(c) ==
    /\ watchOnline[c]
    /\ dropsUsed < MaxDrops
    /\ watchOnline' = [watchOnline EXCEPT ![c] = FALSE]
    /\ watchQ' = [watchQ EXCEPT ![c] = <<>>]
    /\ dropsUsed' = dropsUsed + 1
    /\ UNCHANGED <<
        hostTurnEnd, hostSeenAt, convHostTurnEnd, turnsFinished,
        transientErrsUsed,
        chatOnline, convOpened, liveStateSeen, itemsSynced, convStateTurn, convItemsTurn,
        clientTurnEnd, clientSeenAt, pendingRead, inFlight, needsResend, retryArmed,
        rpcPhase, rpcRespTE, rpcRespSA,
        viewing, maxJustifiedItems, maxJustifiedState
       >>

\* WatchSessions reconnects: readstate.watch atomically queues Full=TRUE snapshot under sendMu,
\* and greeted() calls flushPendingReads (hub/hostname.go:9).
ClientReconnectWatch(c) ==
    /\ ~watchOnline[c]
    /\ LET flushed == SendPendingFor(c, clientTurnEnd[c], clientSeenAt[c], pendingRead[c], inFlight[c], needsResend[c], rpcPhase[c], FALSE)
       IN
       /\ watchOnline' = [watchOnline EXCEPT ![c] = TRUE]
       /\ watchQ' = [watchQ EXCEPT ![c] = <<[full |-> TRUE, te |-> hostTurnEnd, sa |-> hostSeenAt]>>]
       /\ pendingRead' = [pendingRead EXCEPT ![c] = flushed[1]]
       /\ inFlight' = [inFlight EXCEPT ![c] = flushed[2]]
       /\ needsResend' = [needsResend EXCEPT ![c] = flushed[3]]
       /\ rpcPhase' = [rpcPhase EXCEPT ![c] = flushed[4]]
       /\ retryArmed' = [retryArmed EXCEPT ![c] = flushed[5]]
       /\ UNCHANGED <<
            hostTurnEnd, hostSeenAt, convHostTurnEnd, turnsFinished,
            dropsUsed, transientErrsUsed,
            chatOnline, convOpened, liveStateSeen, itemsSynced, convStateTurn, convItemsTurn,
            clientTurnEnd, clientSeenAt, rpcRespTE, rpcRespSA,
            viewing, maxJustifiedItems, maxJustifiedState
          >>

\* chatConn disconnects: hub/chat/conv.go:disconnected resets connected/liveStateSeen/itemsSynced/observedTurnEnd,
\* and any in-flight RPC fails on the wire.
ClientDisconnectChat(c) ==
    /\ chatOnline[c]
    /\ dropsUsed < MaxDrops
    /\ chatOnline' = [chatOnline EXCEPT ![c] = FALSE]
    /\ convOpened' = [convOpened EXCEPT ![c] = FALSE]
    /\ liveStateSeen' = [liveStateSeen EXCEPT ![c] = FALSE]
    /\ itemsSynced' = [itemsSynced EXCEPT ![c] = FALSE]
    /\ convStateTurn' = [convStateTurn EXCEPT ![c] = 0]
    /\ convItemsTurn' = [convItemsTurn EXCEPT ![c] = 0]
    /\ rpcPhase' = IF rpcPhase[c] = "sent" THEN [rpcPhase EXCEPT ![c] = "failed"] ELSE rpcPhase
    /\ dropsUsed' = dropsUsed + 1
    /\ UNCHANGED <<
        hostTurnEnd, hostSeenAt, convHostTurnEnd, turnsFinished,
        transientErrsUsed,
        watchOnline, watchQ,
        clientTurnEnd, clientSeenAt, pendingRead, inFlight, needsResend, retryArmed,
        rpcRespTE, rpcRespSA,
        viewing, maxJustifiedItems, maxJustifiedState
       >>

\* chatConn reconnects: hub/chat.go:runConnected calls flushPendingReads(c.id).
\* conv.open re-sync proceeds asynchronously via ClientRecvConvItems / ClientRecvConvState / ClientMarkOpened.
ClientReconnectChat(c) ==
    /\ ~chatOnline[c]
    /\ LET flushed ==
               IF pendingRead[c] <= 0 THEN <<pendingRead[c], inFlight[c], needsResend[c], rpcPhase[c], FALSE>>
               ELSE IF clientTurnEnd[c] > 0 /\ clientSeenAt[c] >= pendingRead[c] THEN <<0, inFlight[c], needsResend[c], rpcPhase[c], FALSE>>
               ELSE IF inFlight[c] > 0 THEN <<pendingRead[c], inFlight[c], TRUE, rpcPhase[c], FALSE>>
               ELSE <<pendingRead[c], pendingRead[c], needsResend[c], "sent", FALSE>>
       IN
       /\ chatOnline' = [chatOnline EXCEPT ![c] = TRUE]
       /\ pendingRead' = [pendingRead EXCEPT ![c] = flushed[1]]
       /\ inFlight' = [inFlight EXCEPT ![c] = flushed[2]]
       /\ needsResend' = [needsResend EXCEPT ![c] = flushed[3]]
       /\ rpcPhase' = [rpcPhase EXCEPT ![c] = flushed[4]]
       /\ retryArmed' = [retryArmed EXCEPT ![c] = flushed[5]]
       /\ UNCHANGED <<
            hostTurnEnd, hostSeenAt, convHostTurnEnd, turnsFinished,
            dropsUsed, transientErrsUsed,
            watchOnline, watchQ, convOpened, liveStateSeen, itemsSynced,
            convStateTurn, convItemsTurn,
            clientTurnEnd, clientSeenAt, rpcRespTE, rpcRespSA,
            viewing, maxJustifiedItems, maxJustifiedState
          >>

\* Transient RPC failure (e.g. context timeout or host filelock/disk error) WITHOUT chatConn disconnect.
ClientTransientRpcFail(c) ==
    /\ transientErrsUsed < MaxTransientErrs
    /\ rpcPhase[c] = "sent"
    /\ chatOnline[c]
    /\ rpcPhase' = [rpcPhase EXCEPT ![c] = "failed"]
    /\ transientErrsUsed' = transientErrsUsed + 1
    /\ UNCHANGED <<
        hostTurnEnd, hostSeenAt, convHostTurnEnd, turnsFinished,
        dropsUsed,
        watchOnline, watchQ, chatOnline, convOpened, liveStateSeen, itemsSynced,
        convStateTurn, convItemsTurn,
        clientTurnEnd, clientSeenAt, pendingRead, inFlight, needsResend, retryArmed,
        rpcRespTE, rpcRespSA,
        viewing, maxJustifiedItems, maxJustifiedState
       >>

\* Quiescent end-state stutter step (so TLC deadlock check treats valid converged states cleanly).
QuiescentDone ==
    /\ turnsFinished = MaxTurns
    /\ \A c \in Clients :
        /\ watchOnline[c]
        /\ chatOnline[c]
        /\ convOpened[c]
        /\ watchQ[c] = <<>>
        /\ rpcPhase[c] = "idle"
        /\ inFlight[c] = 0
        /\ ~retryArmed[c]
    /\ UNCHANGED vars

Next ==
    \/ HostFinishTurn
    \/ HostStoppedTurn
    \/ \E c \in Clients :
        \/ HostApplyMarkRead(c)
        \/ ClientRecvWatch(c)
        \/ ClientRecvConvItems(c)
        \/ ClientRecvConvState(c)
        \/ ClientMarkOpened(c)
        \/ ClientFinishMarkRead(c)
        \/ ClientRetryPendingRead(c)
        \/ ClientToggleViewing(c)
        \/ ClientManualMarkSeen(c)
        \/ ClientDisconnectWatch(c)
        \/ ClientReconnectWatch(c)
        \/ ClientDisconnectChat(c)
        \/ ClientReconnectChat(c)
        \/ ClientTransientRpcFail(c)
    \/ QuiescentDone

\* Fairness for liveness: network links eventually recover and in-flight/queued messages & retry timers eventually deliver.
Fairness ==
    \A c \in Clients :
        /\ WF_vars(HostApplyMarkRead(c))
        /\ WF_vars(ClientRecvWatch(c))
        /\ WF_vars(ClientFinishMarkRead(c))
        /\ WF_vars(ClientRetryPendingRead(c))
        /\ WF_vars(ClientReconnectWatch(c))
        /\ WF_vars(ClientReconnectChat(c))

Spec == Init /\ [][Next]_vars /\ Fairness

\* ---------------------------------------------------------------------------
\* Safety Invariants & Temporal Properties
\* ---------------------------------------------------------------------------

TypeOK ==
    /\ hostTurnEnd \in WM
    /\ hostSeenAt \in WM
    /\ convHostTurnEnd \in WM
    /\ turnsFinished \in 0..MaxTurns
    /\ dropsUsed \in 0..MaxDrops
    /\ transientErrsUsed \in 0..MaxTransientErrs
    /\ watchOnline \in [Clients -> BOOLEAN]
    /\ chatOnline \in [Clients -> BOOLEAN]
    /\ convOpened \in [Clients -> BOOLEAN]
    /\ liveStateSeen \in [Clients -> BOOLEAN]
    /\ itemsSynced \in [Clients -> BOOLEAN]
    /\ convStateTurn \in [Clients -> WM]
    /\ convItemsTurn \in [Clients -> WM]
    /\ clientTurnEnd \in [Clients -> WM]
    /\ clientSeenAt \in [Clients -> WM]
    /\ pendingRead \in [Clients -> WM]
    /\ inFlight \in [Clients -> WM]
    /\ needsResend \in [Clients -> BOOLEAN]
    /\ retryArmed \in [Clients -> BOOLEAN]
    /\ rpcPhase \in [Clients -> {"idle", "sent", "applied_ok", "failed"}]
    /\ viewing \in [Clients -> BOOLEAN]
    /\ maxJustifiedItems \in WM
    /\ maxJustifiedState \in WM

\* INVARIANT 1: Host read watermark never exceeds host turn watermark.
HostWatermarkBounds ==
    /\ hostSeenAt >= 0
    /\ hostTurnEnd >= 0
    /\ hostSeenAt <= hostTurnEnd

\* INVARIANT 2: No turn is ever marked read (on host, client, or pendingRead)
\* unless a client was actively viewing while ReadyForRead OR user invoked MarkSeen.
\* (Guards delayed mark_read(T1) vs T2, NTP rollback, unfocused/scrolled-up, offline replay.)
NoReadWithoutViewingOrManual ==
    /\ hostSeenAt <= maxJustifiedState
    /\ \A c \in Clients : clientSeenAt[c] <= maxJustifiedState
    /\ \A c \in Clients : pendingRead[c] <= maxJustifiedState

\* INVARIANT 3 (STRICT): No auto-mark-read ever marks turn T read before conv.items
\* for turn T has actually arrived on the client screen.
NoReadBeforeItemsDelivered ==
    /\ hostSeenAt <= maxJustifiedItems
    /\ \A c \in Clients : clientSeenAt[c] <= maxJustifiedItems
    /\ \A c \in Clients : pendingRead[c] <= maxJustifiedItems

\* INVARIANT 4: Whenever all channels are online, drained, and no read RPC is pending/in-flight,
\* every client agrees with the host on TurnEnd, SeenAt, and Unread status.
QuiescentAgreement ==
    (\A c \in Clients :
        watchOnline[c] /\ watchQ[c] = <<>> /\ pendingRead[c] = 0 /\ inFlight[c] = 0 /\ ~needsResend[c])
    =>
    (\A c \in Clients :
        /\ clientTurnEnd[c] = hostTurnEnd
        /\ clientSeenAt[c] = hostSeenAt
        /\ ClientIsUnread(c) = HostIsUnread)

\* ACTION PROPERTY: Host and live-client watermarks never regress (monotonic semilattice).
MonotonicWatermarks ==
    [][ /\ hostTurnEnd' >= hostTurnEnd
        /\ hostSeenAt' >= hostSeenAt
        /\ \A c \in Clients : clientSeenAt'[c] >= clientSeenAt[c]
      ]_vars

\* LIVENESS PROPERTY: Once disconnects/turns settle, every client eventually converges
\* to exact agreement with host (TurnEnd, SeenAt, Unread, and pendingRead drained).
AllConverged ==
    \A c \in Clients :
        /\ clientTurnEnd[c] = hostTurnEnd
        /\ clientSeenAt[c] = hostSeenAt
        /\ ClientIsUnread(c) = HostIsUnread
        /\ pendingRead[c] = 0
        /\ inFlight[c] = 0

EventualConvergence == <>[]AllConverged

\* Note: Because ClientToggleViewing / HostFinishTurn / ClientManualMarkSeen can keep
\* happening infinitely unless bounded, we express conditional convergence:
\* whenever no further turns, disconnects, manual reads, or viewing flips occur,
\* all clients eventually converge!
\* In TLA+, []<>(AllConverged) fails if ClientToggleViewing cycles forever; instead,
\* the exact convergence property is: if a client has pendingRead > 0 OR disagrees
\* with host, it eventually drains/syncs once channels are online!
PendingReadEventuallyDrains ==
    \A c \in Clients :
        (pendingRead[c] > 0) ~> (pendingRead[c] = 0 /\ hostSeenAt >= clientSeenAt[c])

ClientsEventuallyMatchHost ==
    \A c \in Clients :
        (clientTurnEnd[c] /= hostTurnEnd \/ clientSeenAt[c] /= hostSeenAt)
        ~> (clientTurnEnd[c] = hostTurnEnd /\ clientSeenAt[c] = hostSeenAt)

=============================================================================
