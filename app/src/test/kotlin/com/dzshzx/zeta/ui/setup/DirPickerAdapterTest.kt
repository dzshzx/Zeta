package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.snapshots.Snapshot
import com.dzshzx.zeta.core.hub.HubDevicesDecoder
import com.dzshzx.zeta.core.hub.RemoteDirConfirmOutcome
import com.dzshzx.zeta.core.hub.RemoteDirEntry
import com.dzshzx.zeta.core.hub.RemoteDirPickerMode
import com.dzshzx.zeta.core.hub.RemoteDirPickerSnapshot
import com.dzshzx.zeta.core.hub.RemoteDirPickerStatus
import com.dzshzx.zeta.core.hub.RemoteDirShortcutKind
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.async
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class DirPickerAdapterTest {
    @Test
    fun syncObservesOpeningAndRetriesUnconfirmedChangesOnReload() = runBlocking {
        val adapter = DirPickerAdapter(RemoteDirPickerMode.NewChat, "/home/u/work")
        val sent =
            async(start = CoroutineStart.UNDISPATCHED) {
                snapshotFlow { adapter.pendingSync() }.filterNotNull().first()
            }
        adapter.toggleShowHidden()
        adapter.applySnapshot(ready(seq = 1L))
        Snapshot.sendApplyNotifications()
        val expected = DirPickerAdapter.SyncRequest("dp-1", null, true)
        assertEquals(expected, withTimeout(5_000) { sent.await() })
        adapter.applyTransportFailure(IllegalStateException("offline"))
        assertEquals(expected, adapter.pendingSync())
        adapter.toggleShowHidden()
        assertNull(adapter.pendingSync())
        adapter.toggleShowHidden()
        assertEquals(expected, adapter.pendingSync())
        adapter.beginGo()
        adapter.applySnapshot(ready(seq = 2L))
        assertEquals(expected, adapter.pendingSync())
        adapter.applySnapshot(ready(seq = 3L).copy(showHidden = true), fromSync = true)
        assertNull(adapter.pendingSync())
    }

    @Test
    fun navigationFollowsPendingEditAndIgnoresItsLateSnapshot() = runBlocking {
        val adapter = DirPickerAdapter(RemoteDirPickerMode.NewChat, "/home/u/work")
        adapter.applySnapshot(ready(seq = 1L))
        adapter.updateInput("/draft")
        val editing = CompletableDeferred<Unit>()
        val finishEdit = CountDownLatch(1)
        val order = java.util.concurrent.ConcurrentLinkedQueue<String>()
        val edit = async {
            adapter.request {
                editing.complete(Unit)
                check(finishEdit.await(5, TimeUnit.SECONDS))
                order.add("set")
                Result.success(ready(seq = 2L, path = "/draft"))
            }
        }
        editing.await()
        adapter.beginGo()
        val go =
            async(start = CoroutineStart.UNDISPATCHED) {
                adapter.request {
                    order.add("go")
                    Result.success(ready(seq = 3L, path = "/home/u/work/src"))
                }
            }
        finishEdit.countDown()
        assertFalse(adapter.applySnapshot(edit.await().getOrThrow(), fromSync = true))
        assertTrue(adapter.loading)
        assertTrue(adapter.applySnapshot(go.await().getOrThrow()))
        assertEquals(listOf("set", "go"), order.toList())
        assertEquals("/home/u/work/src", adapter.input)
        assertNull(adapter.pendingSync())
    }

    @Test
    fun seqDedupStaleClosedAndDismissGuard() {
        val adapter = DirPickerAdapter(RemoteDirPickerMode.NewChat, "/home/u")
        assertTrue(
            adapter.applySnapshot(
                RemoteDirPickerSnapshot(
                    pickerId = "dp-1",
                    stateSeq = 1L,
                    path = "/home/u",
                    parent = "/home",
                    input = "/home/u",
                    loading = true,
                    canConfirm = false,
                ),
            ),
        )
        assertTrue(
            adapter.applySnapshot(
                RemoteDirPickerSnapshot(
                    pickerId = "dp-1",
                    stateSeq = 3L,
                    path = "/home/u/work",
                    parent = "/home/u",
                    input = "/home/u/work",
                    entries = listOf(RemoteDirEntry("Zeta")),
                    canConfirm = true,
                ),
            ),
        )
        assertEquals(listOf("Zeta"), adapter.visibleEntries.map { it.name })
        adapter.toggleShowHidden()
        assertTrue(adapter.showHidden)
        val req = adapter.pendingSync()!!
        assertEquals(DirPickerAdapter.SyncRequest("dp-1", null, true), req)
        assertTrue(
            adapter.applySnapshot(
                RemoteDirPickerSnapshot(
                    pickerId = "dp-1",
                    stateSeq = 3L,
                    path = "/home/u/work",
                    input = "/home/u/work",
                    entries = listOf(RemoteDirEntry(".git"), RemoteDirEntry("Zeta")),
                    showHidden = true,
                    canConfirm = true,
                ),
                fromSync = true,
            ),
        )
        assertEquals(listOf(".git", "Zeta"), adapter.visibleEntries.map { it.name })
        assertNull(adapter.pendingSync())

        assertFalse(
            adapter.applySnapshot(
                RemoteDirPickerSnapshot(
                    pickerId = "dp-1",
                    stateSeq = 2L,
                    path = "/old",
                    unreachable = "timeout",
                ),
            ),
        )
        assertFalse(
            adapter.applySnapshot(
                RemoteDirPickerSnapshot(pickerId = "dp-1", stateSeq = 4L, stale = true),
            ),
        )
        assertFalse(
            adapter.applySnapshot(
                RemoteDirPickerSnapshot(pickerId = "dp-1", stateSeq = 5L, closed = true),
            ),
        )
        assertEquals("/home/u/work", adapter.snapshot.path)
        assertFalse(adapter.isUnreachable)

        assertEquals("dp-1", adapter.dismiss())
        assertNull(adapter.dismiss())
        assertFalse(
            adapter.applySnapshot(
                RemoteDirPickerSnapshot(pickerId = "dp-1", stateSeq = 6L, path = "/later"),
            ),
        )
        adapter.applyTransportFailure(IllegalStateException("late fail"))
        assertFalse(adapter.isUnreachable)
    }

    @Test
    fun dirtyDimAndConfirmComeFromHubSnapshot() {
        val adapter = DirPickerAdapter(RemoteDirPickerMode.NewChat, "/home/u/work")
        adapter.updateInput("/home/u/typed")
        assertNull(adapter.pendingSync())
        assertFalse(adapter.canConfirm)
        adapter.applySnapshot(ready(seq = 2L))
        assertEquals("/home/u/typed", adapter.input)
        assertEquals("/home/u/typed", adapter.pendingSync()?.input)
        adapter.updateInput("/home/u/work")
        assertTrue(adapter.canConfirm)
        assertFalse(adapter.dimList)
        assertNull(adapter.pendingSync())

        adapter.updateInput("/srv/other")
        val req = adapter.pendingSync()
        assertEquals(DirPickerAdapter.SyncRequest("dp-1", "/srv/other", null), req)
        adapter.updateInput("/srv/other2")
        adapter.applySnapshot(
            ready(seq = 3L)
                .copy(
                    input = "/srv/other",
                    status = RemoteDirPickerStatus.Editing,
                    dirty = true,
                    dimList = true,
                    canConfirm = false,
                ),
            fromSync = true,
        )
        assertEquals("/srv/other2", adapter.input)
        assertTrue(adapter.dirty)
        assertTrue(adapter.dimList)
        assertFalse(adapter.canConfirm)
        assertEquals("/srv/other2", adapter.pendingSync()?.input)

        assertEquals("dp-1", adapter.beginGo())
        assertNull(adapter.pendingSync())
        adapter.applySnapshot(ready(seq = 4L, path = "/srv/other2"))
        assertEquals("/srv/other2", adapter.input)
        assertFalse(adapter.dirty)

        adapter.beginGo()
        adapter.updateInput("/opt")
        adapter.applySnapshot(ready(seq = 5L, path = "/srv"))
        assertEquals("/opt", adapter.input)
        assertEquals("/opt", adapter.pendingSync()?.input)
    }

    @Test
    fun confirmCarriesLatestInputAndTransportFailureFallsBackToInput() {
        val adapter = DirPickerAdapter(RemoteDirPickerMode.NewChat, "/home/u/work")
        adapter.applySnapshot(
            ready(seq = 2L)
                .copy(
                    status = RemoteDirPickerStatus.Unreachable,
                    unreachable = "offline",
                    canConfirm = true,
                ),
        )
        adapter.updateInput("~/next")
        assertFalse(adapter.dimList)
        assertEquals("dp-1" to "~/next", adapter.beginConfirm())
        assertNull(adapter.pendingSync())

        adapter.applySnapshot(
            ready(seq = 3L, path = "/home/u/next")
                .copy(
                    status = RemoteDirPickerStatus.Problem,
                    problem = "denied",
                    canConfirm = false,
                    confirmOutcome = RemoteDirConfirmOutcome.Blocked,
                ),
        )
        assertEquals("/home/u/next", adapter.input)
        assertFalse(adapter.canConfirm)

        adapter.applyTransportFailure(IllegalStateException("hub gone"))
        assertTrue(adapter.isUnreachable)
        assertTrue(adapter.canConfirm)
        adapter.updateInput("  ")
        assertFalse(adapter.canConfirm)
    }

    private fun ready(seq: Long, path: String = "/home/u/work") =
        RemoteDirPickerSnapshot(
            pickerId = "dp-1",
            stateSeq = seq,
            path = path,
            parent = "/home/u",
            input = path,
            canConfirm = true,
        )

    @Test
    fun decodesSnapshotJson() {
        val raw =
            """
            {
              "picker_id": "dp-9",
              "state_seq": 4,
              "path": "/home/u/work",
              "parent": "/home/u",
              "input": "/home/u/work",
              "status": "unreachable",
              "loading": false,
              "checking": false,
              "entries": [{"name": "notes", "target": "/mnt/notes"}],
              "total": 2500,
              "truncated": true,
              "unreachable": "timeout",
              "shortcuts": [{"kind": "recent", "path": "/home/u/Zeta", "label": "Zeta"}],
              "can_confirm": true,
              "dirty": true,
              "dim_list": false,
              "show_hidden": true,
              "confirm_outcome": "ask_save",
              "confirm_path": "/home/u/work",
              "unchecked_reason": "timeout",
              "off": true
            }
            """
                .trimIndent()
        val snap =
            HubDevicesDecoder.decodeDirPickerSnapshot(Json.parseToJsonElement(raw).jsonObject)
        assertEquals("dp-9", snap.pickerId)
        assertEquals(4L, snap.stateSeq)
        assertEquals(RemoteDirPickerStatus.Unreachable, snap.status)
        assertTrue(snap.truncated)
        assertEquals(2500, snap.total)
        assertEquals("/mnt/notes", snap.entries.single().target)
        assertEquals(RemoteDirShortcutKind.Recent, snap.shortcuts.single().kind)
        assertEquals(RemoteDirConfirmOutcome.AskSave, snap.confirmOutcome)
        assertTrue(snap.dirty)
        assertFalse(snap.dimList)
        assertTrue(snap.showHidden)
        assertTrue(snap.off)
    }
}
