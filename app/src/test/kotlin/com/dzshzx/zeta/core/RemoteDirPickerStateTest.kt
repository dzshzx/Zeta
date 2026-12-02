package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.hub.HubDevicesDecoder
import com.dzshzx.zeta.core.hub.RemoteCwdCheck
import com.dzshzx.zeta.core.hub.RemoteDirEntry
import com.dzshzx.zeta.core.hub.RemoteDirListing
import com.dzshzx.zeta.core.hub.RemoteDirShortcut
import com.dzshzx.zeta.core.hub.RemoteDirShortcutKind
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class RemoteDirPickerStateTest {
    private fun newState(
        mode: RemoteDirPickerMode = RemoteDirPickerMode.NewChat,
        current: String = "/home/ubuntu/workspace",
        defaultCwd: String = "/home/ubuntu/workspace",
        home: String = "/home/ubuntu",
    ) = RemoteDirPickerState(mode, current, defaultCwd, home)

    @Test
    fun normalEditingProblemUnreachableAndTruncatedStates() {
        val state = newState()
        assertFalse(state.showHidden)
        assertEquals("/home/ubuntu/workspace", state.path)
        assertEquals("/home/ubuntu", state.parent)

        val load1 = checkNotNull(state.beginLoad(state.path))
        assertTrue(state.loading)
        assertFalse(state.canConfirm)

        state.applyList(
            load1.seq,
            Result.success(
                RemoteDirListing(
                    path = "/home/ubuntu/workspace",
                    parent = "/home/ubuntu",
                    entries =
                        listOf(
                            RemoteDirEntry(".git"),
                            RemoteDirEntry("Zeta"),
                            RemoteDirEntry("notes", target = "/mnt/data/notes"),
                        ),
                    total = 2500,
                    truncated = true,
                ),
            ),
        )
        assertEquals(RemoteDirStatus.Ready, state.status)
        assertTrue(state.canConfirm)
        assertTrue(state.truncated)
        assertEquals(listOf("Zeta", "notes"), state.visibleEntries.map { it.name })
        assertEquals("/mnt/data/notes", state.visibleEntries[1].target)

        // 切换隐藏文件夹仅影响本地过滤，不重新请求
        state.toggleShowHidden()
        assertTrue(state.showHidden)
        assertEquals(listOf(".git", "Zeta", "notes"), state.visibleEntries.map { it.name })

        // 编辑未提交：原列表变淡，按钮置灰
        state.updateInput("/srv/projects/sto")
        assertEquals(RemoteDirStatus.Editing, state.status)
        assertTrue(state.dimList)
        assertFalse(state.canConfirm)

        // 回到原路径恢复正常态
        state.updateInput("/home/ubuntu/workspace")
        assertEquals(RemoteDirStatus.Ready, state.status)
        assertFalse(state.dimList)
        assertTrue(state.canConfirm)

        // 进不去态：只留上级目录与原因，按钮置灰
        val load2 = checkNotNull(state.beginLoad("/srv/projects/stocktake"))
        state.applyList(
            load2.seq,
            Result.success(
                RemoteDirListing(
                    path = "/srv/projects/stocktake",
                    parent = "/srv/projects",
                    problemKind = "denied",
                    problem = "no permission",
                ),
            ),
        )
        assertEquals(RemoteDirStatus.Problem, state.status)
        assertEquals("/srv/projects", state.parent)
        assertFalse(state.canConfirm)

        // 连不上态：按钮仍可用，修改路径栏为有效路径后直接以修改后路径选定
        val load3 = checkNotNull(state.beginLoad("/home/ubuntu/workspace/Zeta"))
        state.applyList(
            load3.seq,
            Result.success(
                RemoteDirListing(
                    path = "/home/ubuntu/workspace/Zeta",
                    parent = "/home/ubuntu/workspace",
                    unreachable = "timeout",
                ),
            ),
        )
        assertEquals(RemoteDirStatus.Unreachable, state.status)
        assertTrue(state.canConfirm)
        assertEquals("/home/ubuntu/workspace/Zeta", state.confirmPath)

        state.updateInput("~/other")
        assertEquals(RemoteDirStatus.Unreachable, state.status)
        assertTrue(state.canConfirm)
        assertEquals("/home/ubuntu/other", state.confirmPath)

        state.updateInput("relative/path")
        assertFalse(state.canConfirm)
        assertNull(state.confirmPath)
    }

    @Test
    fun rootHasNoParentAndInvalidInputShowsProblem() {
        val state = newState(current = "/")
        assertNull(state.parent)
        assertNull(state.goUp())

        state.updateInput("not-absolute")
        assertNull(state.submitInput())
        assertEquals(RemoteDirStatus.Problem, state.status)
        assertFalse(state.canConfirm)
        assertTrue(state.problem.isNotEmpty())

        // 提交无效路径后改回旧路径，应重新标记为未提交并允许再次前往
        state.updateInput("/")
        assertTrue(state.dirty)
        assertEquals(RemoteDirStatus.Editing, state.status)
        val retry = checkNotNull(state.submitInput())
        assertEquals("/", retry.path)
    }

    @Test
    fun confirmOutcomesDifferBetweenNewChatAndDefaultCwd() {
        // 新对话：进不去留在选择器，连不上放行
        val chat = newState(mode = RemoteDirPickerMode.NewChat)
        val req1 = checkNotNull(chat.beginCheck())
        val blocked =
            chat.applyCheck(
                req1.seq,
                req1.path,
                Result.success(RemoteCwdCheck(path = req1.path, problem = "denied")),
            )
        assertEquals(RemoteDirConfirmOutcome.Blocked, blocked)
        assertEquals(RemoteDirStatus.Problem, chat.status)
        assertFalse(chat.canConfirm)

        val chatUnreachable = newState(mode = RemoteDirPickerMode.NewChat)
        val req2 = checkNotNull(chatUnreachable.beginCheck())
        val accepted =
            chatUnreachable.applyCheck(
                req2.seq,
                req2.path,
                Result.success(RemoteCwdCheck(path = req2.path, unchecked = "timeout")),
            )
        assertEquals(RemoteDirConfirmOutcome.Accepted(req2.path), accepted)

        // 默认工作目录：连不上或 off 时弹窗问仍然保存
        val cwd = newState(mode = RemoteDirPickerMode.DefaultCwd)
        val req3 = checkNotNull(cwd.beginCheck())
        val ask =
            cwd.applyCheck(
                req3.seq,
                req3.path,
                Result.success(
                    RemoteCwdCheck(path = req3.path, unchecked = "timeout", off = false),
                ),
            )
        assertEquals(
            RemoteDirConfirmOutcome.AskSaveAnyway(req3.path, "timeout", off = false),
            ask,
        )

        val req4 = checkNotNull(cwd.beginCheck())
        val askOff =
            cwd.applyCheck(
                req4.seq,
                req4.path,
                Result.success(RemoteCwdCheck(path = req4.path, off = true)),
            )
        assertEquals(RemoteDirConfirmOutcome.AskSaveAnyway(req4.path, "", off = true), askOff)
    }

    @Test
    fun staleRepliesAreIgnored() {
        val state = newState()
        val first = checkNotNull(state.beginLoad("/a"))
        val second = checkNotNull(state.beginLoad("/b"))
        assertFalse(
            state.applyList(
                first.seq,
                Result.success(
                    RemoteDirListing(path = "/a", entries = listOf(RemoteDirEntry("x"))),
                ),
            ),
        )
        assertTrue(state.loading)
        assertTrue(
            state.applyList(
                second.seq,
                Result.success(
                    RemoteDirListing(path = "/b", entries = listOf(RemoteDirEntry("y"))),
                ),
            ),
        )
        assertEquals("/b", state.path)
        assertEquals(listOf("y"), state.visibleEntries.map { it.name })
    }

    @Test
    fun decodesHubMobileDirResponses() {
        val listJson =
            Json.parseToJsonElement(
                    """
                    {
                      "path": "/home/u/work",
                      "parent": "/home/u",
                      "entries": [
                        {"name": "Zeta"},
                        {"name": "notes", "target": "/mnt/data/notes"}
                      ],
                      "total": 2,
                      "truncated": false,
                      "problem_kind": "",
                      "problem": "",
                      "unreachable": "",
                      "off": false,
                      "shortcuts": [
                        {"kind": "default", "path": "/home/u/work"},
                        {"kind": "home", "path": "/home/u"},
                        {"kind": "root", "path": "/"},
                        {"kind": "recent", "path": "/home/u/work/Zeta", "label": "Zeta"}
                      ]
                    }
                    """
                        .trimIndent(),
                )
                .jsonObject
        val listing = HubDevicesDecoder.decodeDirList(listJson)
        assertEquals("/home/u/work", listing.path)
        assertEquals("/home/u", listing.parent)
        assertEquals(2, listing.entries.size)
        assertEquals("/mnt/data/notes", listing.entries[1].target)
        assertEquals(
            listOf(
                RemoteDirShortcut(RemoteDirShortcutKind.Default, "/home/u/work"),
                RemoteDirShortcut(RemoteDirShortcutKind.Home, "/home/u"),
                RemoteDirShortcut(RemoteDirShortcutKind.Root, "/"),
                RemoteDirShortcut(RemoteDirShortcutKind.Recent, "/home/u/work/Zeta", "Zeta"),
            ),
            listing.shortcuts,
        )

        val checkJson =
            Json.parseToJsonElement(
                    """{"path":"/opt","problem":"","unchecked":"timeout","off":true}""",
                )
                .jsonObject
        val check = HubDevicesDecoder.decodeCwdCheck(checkJson)
        assertNotNull(check)
        assertEquals("/opt", check.path)
        assertEquals("timeout", check.unchecked)
        assertTrue(check.off)
    }

    @Test
    fun cancelDropsInFlightListAndCheckCallbacks() {
        val state =
            RemoteDirPickerState(
                mode = RemoteDirPickerMode.NewChat,
                initialCurrent = "/home/u/work",
                defaultCwd = "/home/u/work",
                initialHome = "/home/u",
            )
        val loadReq = state.beginLoad("/home/u/work")!!
        state.cancel()
        assertFalse(state.loading)
        assertFalse(
            state.applyList(
                loadReq.seq,
                Result.success(RemoteDirListing(path = "/home/u/work")),
            ),
        )

        val loadReq2 = state.beginLoad("/home/u/work")!!
        assertTrue(
            state.applyList(
                loadReq2.seq,
                Result.success(RemoteDirListing(path = "/home/u/work")),
            ),
        )
        val checkReq = state.beginCheck()!!
        state.cancel()
        assertFalse(state.checking)
        assertNull(
            state.applyCheck(
                checkReq.seq,
                checkReq.path,
                Result.success(RemoteCwdCheck(path = "/home/u/work")),
            ),
        )
    }
}
