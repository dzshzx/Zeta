package com.dzshzx.zeta.ui.chat

import com.dzshzx.zeta.core.Compaction
import com.dzshzx.zeta.core.NoticeCode
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.PermissionRequest
import kotlinx.serialization.json.JsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ChatOverlayGuardsTest {
    private val compactionNotice =
        NoticeItem(
            id = "n-compact",
            text = "上下文已压缩",
            error = false,
            code = NoticeCode.COMPACTED,
            compaction = Compaction(trigger = "auto", hasSummary = true),
        )

    private val prompt =
        PermissionRequest(requestId = "req-1", toolName = "Bash", input = JsonObject(emptyMap()))

    @Test
    fun compactionTransitionNeverEntersHasFullScreenPreviewYetStillBlocksChatSheets() {
        val flow = ChatFlowState()
        flow.openCompaction(compactionNotice)

        // Compaction 打开且动画可见/过渡中：hasFullScreenPreview 必须为 false（绝不能自我杀死）
        val hasFullScreenPreview =
            hasFullScreenChatOverlay(
                filePreviewVisible = false,
                overlay = flow.overlay,
                remoteDirVisibleOrTransitioning = false,
                reloginVisibleOrTransitioning = false,
            )
        assertFalse(hasFullScreenPreview)

        val visibleCompaction =
            (flow.visibleOverlay(
                    usable = true,
                    hasItems = true,
                    hasFullScreenPreview = hasFullScreenPreview,
                ) as? ChatOverlay.Compaction)
                ?.notice
        assertEquals(compactionNotice, visibleCompaction)

        // blocksChatSheets 在 Compaction 打开与退场过渡期均为 true，阻断 PromptSheet 与其他弹层
        assertTrue(
            shouldBlockChatSheets(
                hasFullScreenPreview = hasFullScreenPreview,
                compactionVisible = visibleCompaction != null,
                compactionVisibleOrTransitioning = true,
            ),
        )
        assertTrue(
            shouldBlockChatSheets(
                hasFullScreenPreview = false,
                compactionVisible = false,
                compactionVisibleOrTransitioning = true,
            ),
        )
        assertFalse(
            flow.canShowPromptSheet(
                pending = prompt,
                hasFullScreenPreview =
                    shouldBlockChatSheets(
                        hasFullScreenPreview = false,
                        compactionVisible = false,
                        compactionVisibleOrTransitioning = true,
                    ),
            ),
        )
    }

    @Test
    fun remoteDirAndReloginExitTransitionsKeepFullScreenPreviewAndSheetBlockingActive() {
        val remoteDirExiting =
            hasFullScreenChatOverlay(
                filePreviewVisible = false,
                overlay = ChatOverlay.None,
                remoteDirVisibleOrTransitioning = true,
                reloginVisibleOrTransitioning = false,
            )
        assertTrue(remoteDirExiting)
        assertTrue(
            shouldBlockChatSheets(
                hasFullScreenPreview = remoteDirExiting,
                compactionVisible = false,
                compactionVisibleOrTransitioning = false,
            ),
        )

        val reloginExiting =
            hasFullScreenChatOverlay(
                filePreviewVisible = false,
                overlay = ChatOverlay.None,
                remoteDirVisibleOrTransitioning = false,
                reloginVisibleOrTransitioning = true,
            )
        assertTrue(reloginExiting)
        assertTrue(
            shouldBlockChatSheets(
                hasFullScreenPreview = reloginExiting,
                compactionVisible = false,
                compactionVisibleOrTransitioning = false,
            ),
        )

        val allIdle =
            hasFullScreenChatOverlay(
                filePreviewVisible = false,
                overlay = ChatOverlay.None,
                remoteDirVisibleOrTransitioning = false,
                reloginVisibleOrTransitioning = false,
            )
        assertFalse(allIdle)
        assertFalse(
            shouldBlockChatSheets(
                hasFullScreenPreview = allIdle,
                compactionVisible = false,
                compactionVisibleOrTransitioning = false,
            ),
        )
    }
}
