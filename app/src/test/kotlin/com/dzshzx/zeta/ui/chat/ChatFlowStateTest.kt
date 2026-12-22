package com.dzshzx.zeta.ui.chat

import com.dzshzx.zeta.core.ActionConfirm
import com.dzshzx.zeta.core.PermissionRequest
import kotlinx.serialization.json.JsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ChatFlowStateTest {
    private fun prompt(id: String) =
        PermissionRequest(requestId = id, toolName = "Bash", input = JsonObject(emptyMap()))

    @Test
    fun overlaysAreMutuallyExclusiveOnEveryTransition() {
        val state = ChatFlowState()
        assertEquals(ChatOverlay.None, state.overlay)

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

        state.openRelogin()
        assertEquals(ChatOverlay.Relogin, state.overlay)

        state.dismissIf<ChatOverlay.Usage>()
        assertEquals(ChatOverlay.Relogin, state.overlay)

        state.dismissIf<ChatOverlay.Relogin>()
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

        assertFalse(state.isPromptMinimized(second))
        assertTrue(state.isPromptOpen(second))

        state.expandPrompt()
        assertFalse(state.isPromptMinimized(first))
        assertTrue(state.isPromptOpen(first))
    }

    @Test
    fun visibleOverlayRespectsAvailabilityGate() {
        val state = ChatFlowState()

        state.openLaunch()
        assertEquals(
            ChatOverlay.None,
            state.visibleOverlay(usable = false, hasItems = false),
        )
        assertEquals(
            ChatOverlay.LaunchOptions,
            state.visibleOverlay(usable = true, hasItems = false),
        )
    }

    @Test
    fun visibleOverlaySuppressesStatusSheetAndAgentDisplayViewerWhenPromptOpenOrPaneOpen() {
        val state = ChatFlowState()
        val req = prompt("req-1")

        state.openStatusSheet(StatusSheetTab.Todos)
        assertEquals(
            ChatOverlay.StatusSheet(StatusSheetTab.Todos),
            state.visibleOverlay(usable = true, hasItems = true),
        )
        assertEquals(
            ChatOverlay.None,
            state.visibleOverlay(
                usable = true,
                hasItems = true,
                paneOpen = true,
            ),
        )
        assertEquals(
            ChatOverlay.None,
            state.visibleOverlay(
                usable = true,
                hasItems = true,
                pending = req,
            ),
        )
        state.minimizePrompt(req)
        assertEquals(
            ChatOverlay.StatusSheet(StatusSheetTab.Todos),
            state.visibleOverlay(
                usable = true,
                hasItems = true,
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
                pending = nextReq,
            ),
        )
        assertEquals(
            ChatOverlay.None,
            state.visibleOverlay(
                usable = true,
                hasItems = true,
                paneOpen = true,
            ),
        )
        assertEquals(
            ChatOverlay.AgentDisplayViewer,
            state.visibleOverlay(usable = true, hasItems = true),
        )
    }

    @Test
    fun promptSheetAndOverlaysRespectPagesFullScreenPreviewAndFindBarGuards() {
        val state = ChatFlowState()
        val req = prompt("req-guard")

        assertTrue(state.canShowPromptSheet(req))
        assertTrue(state.isPromptSheetVisible(req))

        // 任一上层遮挡源打开时，PromptSheet 均不可穿透弹出（P1-06）
        assertFalse(state.canShowPromptSheet(req, paneOpen = true))
        assertFalse(state.canShowPromptSheet(req, pagesOpen = true))
        assertFalse(state.canShowPromptSheet(req, hasFullScreenPreview = true))
        assertFalse(state.canShowPromptSheet(req, findBarOpen = true))
        assertFalse(state.isPromptSheetVisible(req, pagesOpen = true))
        assertFalse(state.isPromptSheetVisible(req, hasFullScreenPreview = true))
        assertFalse(state.isPromptSheetVisible(req, findBarOpen = true))

        // 全屏预览或查找栏打开时，StatusSheet / AgentDisplayViewer 亦不可叠加穿透
        state.openStatusSheet(StatusSheetTab.Agents)
        assertEquals(
            ChatOverlay.None,
            state.visibleOverlay(
                usable = true,
                hasItems = true,
                hasFullScreenPreview = true,
            ),
        )
        assertEquals(
            ChatOverlay.None,
            state.visibleOverlay(
                usable = true,
                hasItems = true,
                findBarOpen = true,
            ),
        )
        // 所有遮挡源解除后，原状态立即恢复
        assertEquals(
            ChatOverlay.StatusSheet(StatusSheetTab.Agents),
            state.visibleOverlay(usable = true, hasItems = true),
        )
    }
}
