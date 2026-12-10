package com.dzshzx.zeta.ui.chat

import com.dzshzx.zeta.core.ActionConfirm
import com.dzshzx.zeta.core.CodeRewind
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.Turn
import com.dzshzx.zeta.core.UserItem
import kotlinx.serialization.json.JsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** 聊天页顶层密封流转态（[ChatFlowState]）与消息操作确认决议（[PendingConfirm]）的纯 JVM 状态机单元测试。 */
class ChatFlowStateTest {
    private fun prompt(id: String) =
        PermissionRequest(requestId = id, toolName = "Bash", input = JsonObject(emptyMap()))

    private fun turn(id: String = "u1", laterTurns: Int = 0) =
        Turn(user = UserItem(id = id, text = "你好", rewindable = true), laterTurns = laterTurns)

    @Test
    fun overlaysAreMutuallyExclusiveOnEveryTransition() {
        val state = ChatFlowState()
        assertEquals(ChatOverlay.None, state.overlay)

        state.openMcp()
        assertEquals(ChatOverlay.McpPanel, state.overlay)

        state.openLaunch()
        assertEquals(ChatOverlay.LaunchOptions, state.overlay)

        val endConfirm = ActionConfirm("结束这个对话？", "结束确认说明", "结束")
        state.openEndConfirm(endConfirm)
        assertEquals(ChatOverlay.EndConfirm(endConfirm), state.overlay)

        val key1 = state.openRemoteDirPicker()
        assertEquals(1, key1)
        assertEquals(ChatOverlay.RemoteDirPicker(1), state.overlay)
        assertEquals(1, state.remoteCwdOpenKey)

        state.openUsage()
        assertEquals(ChatOverlay.Usage, state.overlay)

        state.openHostCpu()
        assertEquals(ChatOverlay.HostCpu, state.overlay)

        state.openLocalCwd("/workspace")
        assertEquals(ChatOverlay.LocalCwd("/workspace"), state.overlay)

        state.openRelogin()
        assertEquals(ChatOverlay.Relogin, state.overlay)

        state.dismiss()
        assertEquals(ChatOverlay.None, state.overlay)
    }

    @Test
    fun usageToReloginTransitionIsProtectedFromStaleUsageDismiss() {
        val state = ChatFlowState()
        state.openUsage()
        assertEquals(ChatOverlay.Usage, state.overlay)

        // 用量弹窗内点击「重新登录」直接原子切换为登录页
        state.openRelogin()
        assertEquals(ChatOverlay.Relogin, state.overlay)

        // 旧用量弹窗退场时触发的 dismissIf 不得误关新切入的登录页
        state.dismissIf<ChatOverlay.Usage>()
        assertEquals(ChatOverlay.Relogin, state.overlay)

        state.dismissIf<ChatOverlay.Relogin>()
        assertEquals(ChatOverlay.None, state.overlay)
    }

    @Test
    fun localCwdDraftUpdatesOnlyWhenLocalCwdOverlayIsActive() {
        val state = ChatFlowState()
        state.openUsage()
        state.updateLocalCwdDraft("/tmp")
        assertEquals(ChatOverlay.Usage, state.overlay)

        state.openLocalCwd("/workspace")
        state.updateLocalCwdDraft("/workspace/app")
        assertEquals(ChatOverlay.LocalCwd("/workspace/app"), state.overlay)

        state.dismissIf<ChatOverlay.LocalCwd>()
        assertEquals(ChatOverlay.None, state.overlay)
    }

    @Test
    fun remoteDirPickerOpenKeyStaysMonotonicAcrossResetAndConversationSwitch() {
        val counter = RemoteCwdKeyCounter()
        val firstConv = ChatFlowState(counter)

        assertEquals(1, firstConv.openRemoteDirPicker())
        firstConv.dismiss()
        assertEquals(1, firstConv.remoteCwdOpenKey)

        firstConv.resetForConversation()
        assertEquals(ChatOverlay.None, firstConv.overlay)
        assertEquals(2, firstConv.openRemoteDirPicker())

        // 切到下一个对话新建 ChatFlowState，仍共享递增序号，不回退为 0 或复用 1
        val secondConv = ChatFlowState(counter)
        assertEquals(ChatOverlay.None, secondConv.overlay)
        assertEquals(2, secondConv.remoteCwdOpenKey)
        assertEquals(3, secondConv.openRemoteDirPicker())
        assertEquals(ChatOverlay.RemoteDirPicker(3), secondConv.overlay)
    }

    @Test
    fun resetForConversationClearsOverlayAndPromptMinimize() {
        val state = ChatFlowState()
        val req = prompt("req-1")
        state.openEndConfirm(ActionConfirm("结束这个对话？", "确认结束", "结束"))
        state.minimizePrompt(req)

        assertTrue(state.isPromptMinimized(req))
        assertFalse(state.isPromptOpen(req))

        state.resetForConversation()
        assertEquals(ChatOverlay.None, state.overlay)
        assertFalse(state.isPromptMinimized(req))
        assertTrue(state.isPromptOpen(req))
    }

    @Test
    fun promptMinimizeTracksOnlyMatchingRequestId() {
        val state = ChatFlowState()
        val first = prompt("req-1")
        val second = prompt("req-2")

        assertTrue(state.isPromptOpen(first))
        state.minimizePrompt(first)
        assertTrue(state.isPromptMinimized(first))
        assertFalse(state.isPromptOpen(first))

        // 新请求到来（requestId 改变）自动视为未收起
        assertFalse(state.isPromptMinimized(second))
        assertTrue(state.isPromptOpen(second))

        state.expandPrompt()
        assertFalse(state.isPromptMinimized(first))
        assertTrue(state.isPromptOpen(first))
    }

    @Test
    fun hasOverlayOpenRespectsAvailabilityHasItemsAndPromptState() {
        val state = ChatFlowState()
        val req = prompt("req-1")

        assertFalse(
            state.hasOverlayOpen(
                paneOpen = false,
                pending = null,
                usable = true,
                hasItems = false,
                mcpAvailable = true,
            ),
        )
        assertTrue(
            state.hasOverlayOpen(
                paneOpen = true,
                pending = null,
                usable = true,
                hasItems = false,
                mcpAvailable = true,
            ),
        )
        assertTrue(
            state.hasOverlayOpen(
                paneOpen = false,
                pending = req,
                usable = true,
                hasItems = false,
                mcpAvailable = true,
            ),
        )

        state.minimizePrompt(req)
        assertFalse(
            state.hasOverlayOpen(
                paneOpen = false,
                pending = req,
                usable = true,
                hasItems = false,
                mcpAvailable = true,
            ),
        )

        state.openMcp()
        assertFalse(state.isMcpOpen(mcpAvailable = false))
        assertFalse(
            state.hasOverlayOpen(
                paneOpen = false,
                pending = req,
                usable = true,
                hasItems = false,
                mcpAvailable = false,
            ),
        )
        assertTrue(state.isMcpOpen(mcpAvailable = true))
        assertTrue(
            state.hasOverlayOpen(
                paneOpen = false,
                pending = req,
                usable = true,
                hasItems = false,
                mcpAvailable = true,
            ),
        )

        state.openLaunch()
        assertFalse(state.isLaunchOpen(usable = false))
        assertFalse(
            state.hasOverlayOpen(
                paneOpen = false,
                pending = req,
                usable = false,
                hasItems = false,
                mcpAvailable = true,
            ),
        )
        assertTrue(state.isLaunchOpen(usable = true))
        assertTrue(
            state.hasOverlayOpen(
                paneOpen = false,
                pending = req,
                usable = true,
                hasItems = false,
                mcpAvailable = false,
            ),
        )

        state.openLocalCwd("/workspace")
        assertFalse(
            state.hasOverlayOpen(
                paneOpen = false,
                pending = req,
                usable = true,
                hasItems = true,
                mcpAvailable = true,
            ),
        )
        assertFalse(
            state.hasOverlayOpen(
                paneOpen = false,
                pending = req,
                usable = false,
                hasItems = false,
                mcpAvailable = true,
            ),
        )
        assertTrue(
            state.hasOverlayOpen(
                paneOpen = false,
                pending = req,
                usable = true,
                hasItems = false,
                mcpAvailable = false,
            ),
        )
    }

    @Test
    fun pendingConfirmResolvesRegenerateAndDeleteScopesDeterministically() {
        val changes = CodeRewind.Changes(files = listOf("a.kt"), insertions = 3, deletions = 1)

        // 重新生成：无代码改动时即使勾选也不还原代码；有改动时按勾选决定
        val regen = PendingConfirm(turn(), RewindConfirmKind.Regenerate(restoreCode = true))
        assertTrue(regen.isRegenerate)
        assertEquals(RewindResolution.Regenerate(restoreCode = false), regen.resolve())

        regen.changes = changes
        assertEquals(RewindResolution.Regenerate(restoreCode = true), regen.resolve())

        regen.kind = RewindConfirmKind.Regenerate(restoreCode = false)
        assertEquals(RewindResolution.Regenerate(restoreCode = false), regen.resolve())

        // 删除：无代码改动时所有范围都退化为仅删对话
        val delete = PendingConfirm(turn(), RewindConfirmKind.Delete(DeleteScope.CodeOnly))
        assertFalse(delete.isRegenerate)
        assertEquals(RewindResolution.DeleteConversation(restoreCode = false), delete.resolve())

        // 删除：有代码改动时严格区分三选一
        delete.changes = changes
        assertEquals(RewindResolution.RestoreCodeOnly, delete.resolve())

        delete.kind = RewindConfirmKind.Delete(DeleteScope.ConversationAndCode)
        assertEquals(RewindResolution.DeleteConversation(restoreCode = true), delete.resolve())

        delete.kind = RewindConfirmKind.Delete(DeleteScope.ConversationOnly)
        assertEquals(RewindResolution.DeleteConversation(restoreCode = false), delete.resolve())
    }

    @Test
    fun visibleOverlaySuppressesStatusSheetAndAgentDisplayViewerWhenPromptOpenOrPaneOpen() {
        val state = ChatFlowState()
        val req = prompt("req-1")

        state.openStatusSheet(StatusSheetTab.Todos)
        assertEquals(
            ChatOverlay.StatusSheet(StatusSheetTab.Todos),
            state.visibleOverlay(usable = true, hasItems = true, mcpAvailable = true),
        )
        assertEquals(
            ChatOverlay.None,
            state.visibleOverlay(
                usable = true,
                hasItems = true,
                mcpAvailable = true,
                paneOpen = true,
            ),
        )
        assertEquals(
            ChatOverlay.None,
            state.visibleOverlay(
                usable = true,
                hasItems = true,
                mcpAvailable = true,
                pending = req,
            ),
        )
        state.minimizePrompt(req)
        assertEquals(
            ChatOverlay.StatusSheet(StatusSheetTab.Todos),
            state.visibleOverlay(
                usable = true,
                hasItems = true,
                mcpAvailable = true,
                pending = req,
            ),
        )

        state.openAgentDisplayViewer()
        val nextReq = prompt("req-2")
        assertEquals(
            ChatOverlay.None,
            state.visibleOverlay(
                usable = true,
                hasItems = true,
                mcpAvailable = true,
                pending = nextReq,
            ),
        )
        assertEquals(
            ChatOverlay.None,
            state.visibleOverlay(
                usable = true,
                hasItems = true,
                mcpAvailable = true,
                paneOpen = true,
            ),
        )
        assertEquals(
            ChatOverlay.AgentDisplayViewer,
            state.visibleOverlay(usable = true, hasItems = true, mcpAvailable = true),
        )
    }
}
