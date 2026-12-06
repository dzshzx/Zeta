package com.dzshzx.zeta.ui.setup

import com.dzshzx.zeta.core.hub.HubDevicesDecoder
import com.dzshzx.zeta.core.hub.RemoteDirConfirmOutcome
import com.dzshzx.zeta.core.hub.RemoteDirEntry
import com.dzshzx.zeta.core.hub.RemoteDirPickerMode
import com.dzshzx.zeta.core.hub.RemoteDirPickerSnapshot
import com.dzshzx.zeta.core.hub.RemoteDirPickerStatus
import com.dzshzx.zeta.core.hub.RemoteDirShortcutKind
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class DirPickerAdapterTest {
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
        // 隐藏文件夹由中枢按开关过滤：本地只记勾选并同步，列表等回包
        adapter.toggleShowHidden()
        assertTrue(adapter.showHidden)
        val req = adapter.pendingSync()!!
        assertEquals(DirPickerAdapter.SyncRequest("dp-1", null, true), req)
        adapter.markSyncing(req)
        assertNull(adapter.pendingSync())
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

        // 乱序旧序号与 stale / closed 回包被丢弃，不覆盖当前状态也不误落 unreachable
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

        // dismiss 后拒绝后续快照与错误回写，并返回待关闭 pickerId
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
        // 会话还没开：不同步、不能确认；开好后保留用户先输入的文本并补发同步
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

        // 键入只改本地文本，要同步的改动发出后不重复发；判断等中枢回包
        adapter.updateInput("/srv/other")
        val req = adapter.pendingSync()
        assertEquals(DirPickerAdapter.SyncRequest("dp-1", "/srv/other", null), req)
        adapter.markSyncing(req!!)
        assertNull(adapter.pendingSync())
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
        // set 回包不覆盖用户之后又键入的文本，并接着同步最新一份
        assertEquals("/srv/other2", adapter.input)
        assertTrue(adapter.dirty)
        assertTrue(adapter.dimList)
        assertFalse(adapter.canConfirm)
        assertEquals("/srv/other2", adapter.pendingSync()?.input)

        // 前往：中枢重设路径栏后输入框对齐到它
        assertEquals("dp-1", adapter.beginGo())
        assertNull(adapter.pendingSync())
        adapter.applySnapshot(ready(seq = 4L, path = "/srv/other2"))
        assertEquals("/srv/other2", adapter.input)
        assertFalse(adapter.dirty)

        // 前往途中又改了输入框：旧回包不盖掉正在输的内容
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

        // 核对被拒：中枢改回路径栏，输入框跟着对齐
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

        // 中枢本身连不上时问不到它，按输入是否为空决定能否确认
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
