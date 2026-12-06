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
                    entries = listOf(RemoteDirEntry(".git"), RemoteDirEntry("Zeta")),
                    canConfirm = true,
                ),
            ),
        )
        assertEquals(listOf("Zeta"), adapter.visibleEntries.map { it.name })
        adapter.toggleShowHidden()
        assertEquals(listOf(".git", "Zeta"), adapter.visibleEntries.map { it.name })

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
    fun localDirtyProblemInvalidAndUnreachableConfirmOverlay() {
        val adapter = DirPickerAdapter(RemoteDirPickerMode.NewChat, "/home/u/work")
        adapter.applySnapshot(
            RemoteDirPickerSnapshot(
                pickerId = "dp-1",
                stateSeq = 2L,
                path = "/home/u/work",
                parent = "/home/u",
                input = "/home/u/work",
                canConfirm = true,
            ),
        )
        assertTrue(adapter.canConfirm)
        assertFalse(adapter.dimList)

        // 编辑输入标脏：列表变淡且禁用确认
        adapter.updateInput("/srv/other")
        assertTrue(adapter.dirty)
        assertTrue(adapter.dimList)
        assertFalse(adapter.canConfirm)

        // 改回当前路径恢复可确认
        adapter.updateInput("/home/u/work")
        assertFalse(adapter.dirty)
        assertFalse(adapter.dimList)
        assertTrue(adapter.canConfirm)

        // ProblemInvalid 回包后，改回旧路径仍标脏以允许再次点「前往」
        adapter.applySnapshot(
            RemoteDirPickerSnapshot(
                pickerId = "dp-1",
                stateSeq = 3L,
                path = "/home/u/work",
                parent = "/home/u",
                input = "relative",
                status = RemoteDirPickerStatus.Problem,
                problemKind = "invalid",
                problem = "not absolute",
                canConfirm = false,
            ),
        )
        assertFalse(adapter.dirty)
        assertFalse(adapter.canConfirm)
        adapter.updateInput("/home/u/work")
        assertTrue(adapter.dirty)
        assertFalse(adapter.canConfirm)

        // Unreachable 下编辑输入允许确认且 beginConfirm 携带本地最新输入
        adapter.applySnapshot(
            RemoteDirPickerSnapshot(
                pickerId = "dp-1",
                stateSeq = 4L,
                path = "/home/u/work",
                parent = "/home/u",
                input = "/home/u/work",
                status = RemoteDirPickerStatus.Unreachable,
                unreachable = "offline",
                canConfirm = true,
            ),
        )
        assertTrue(adapter.canConfirm)
        adapter.updateInput("~/next")
        assertTrue(adapter.dirty)
        assertFalse(adapter.dimList)
        assertTrue(adapter.canConfirm)
        assertEquals("dp-1" to "~/next", adapter.beginConfirm())
    }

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
        assertTrue(snap.off)
    }
}
