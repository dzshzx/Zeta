package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasStateDescription
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.HandoffCard
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class BackToBottomAndEdgeBarTest : ComposeUiTest() {
    @Test
    fun backToBottomOverlayHidesWithoutClearingUnreadWhenSpaceIsCrampedAndRestores() {
        val state =
            BackToBottomOverlayState().apply {
                visible = true
                unreadCount = 7
                hasPendingApproval = true
            }
        val containerHeight = 400.dp
        val topClearance = 80.dp
        val roomyAnchor = 100.dp
        val crampedAnchor = 290.dp
        var density: Density? = null
        var usable by mutableStateOf(true)

        compose.setContent {
            density = LocalDensity.current
            ZetaTheme {
                Box(Modifier.size(width = 360.dp, height = containerHeight).testTag("host")) {
                    BackToBottomOverlay(
                        usable = usable,
                        state = state,
                        topClearance = topClearance,
                    )
                }
            }
        }
        compose.waitForIdle()
        val d = checkNotNull(density)
        val roomyAnchorPx = with(d) { roomyAnchor.roundToPx() }
        val crampedAnchorPx = with(d) { crampedAnchor.roundToPx() }

        compose.runOnUiThread { state.anchorBottomBarHeightPx = roomyAnchorPx }
        advanceUi()

        val hostBounds = compose.onNodeWithTag("host").getBoundsInRoot()
        val buttonNode = compose.onNodeWithContentDescription(Strings.chatScrollToBottom())
        buttonNode.assertExists().assertIsDisplayed()
        buttonNode.assert(hasStateDescription(Strings.coreStepNeedsApproval()))
        compose.onNodeWithText("7").assertExists()

        val buttonBounds = buttonNode.getBoundsInRoot()
        assertTrue(
            "回底按钮顶缘应不高于顶栏下缘：top=${buttonBounds.top}, min=${hostBounds.top + topClearance}",
            buttonBounds.top >= hostBounds.top + topClearance - 0.5.dp,
        )
        assertTrue(
            "回底按钮底缘应不压入锚定底栏：bottom=${buttonBounds.bottom}, max=${hostBounds.bottom - roomyAnchor}",
            buttonBounds.bottom <= hostBounds.bottom - roomyAnchor + 0.5.dp,
        )

        // 增大底栏锚定高度，使顶栏与底栏间剩余空间不足 36dp
        compose.runOnUiThread { state.anchorBottomBarHeightPx = crampedAnchorPx }
        advanceUi()

        compose.onNodeWithContentDescription(Strings.chatScrollToBottom()).assertDoesNotExist()
        compose.onNodeWithText("7").assertDoesNotExist()
        assertTrue("空间不足隐藏时不应篡改 state.visible", state.visible)
        assertEquals("空间不足隐藏时不得清空未读计数", 7, state.unreadCount)
        assertTrue("空间不足隐藏时不得清空待审批标记", state.hasPendingApproval)

        // 空间恢复后按钮携原未读角标与待审批状态重现
        compose.runOnUiThread { state.anchorBottomBarHeightPx = roomyAnchorPx }
        advanceUi()

        val restoredNode = compose.onNodeWithContentDescription(Strings.chatScrollToBottom())
        restoredNode.assertExists().assertIsDisplayed()
        restoredNode.assert(hasStateDescription(Strings.coreStepNeedsApproval()))
        compose.onNodeWithText("7").assertExists()

        val restoredBounds = restoredNode.getBoundsInRoot()
        assertTrue(
            "恢复后按钮顶缘应不高于顶栏下缘：top=${restoredBounds.top}",
            restoredBounds.top >= hostBounds.top + topClearance - 0.5.dp,
        )
        assertTrue(
            "恢复后按钮底缘应不压入锚定底栏：bottom=${restoredBounds.bottom}",
            restoredBounds.bottom <= hostBounds.bottom - roomyAnchor + 0.5.dp,
        )
    }

    @Test
    fun externalSessionNoticeKeepsActionButtonVisibleAndClickableWhenCramped() {
        val runtime = Fixtures.readyRuntime(app)
        val conversation = runtime.conversations.current
        val longSummary =
            (1..12).joinToString("\n") { idx ->
                "第 $idx 行：该会话正在另一台设备上的终端进程中持续占用，请确认那边已空闲后再一键接管到本地继续对话。"
            }
        conversation.core {
            it.copy(
                blocked = true,
                handoff =
                    HandoffCard(
                        title = "对话正在别处运行",
                        summary = longSummary,
                        button = "接管对话",
                        enabled = true,
                    ),
            )
        }
        assertFalse(conversation.handoff.handing)

        compose.setContent {
            ZetaTheme {
                Box(Modifier.size(width = 360.dp, height = 140.dp).testTag("notice-host")) {
                    ExternalSessionNotice(conversation = conversation)
                }
            }
        }
        compose.waitForIdle()

        val hostBounds = compose.onNodeWithTag("notice-host").getBoundsInRoot()
        val actionNode = compose.onNodeWithText("接管对话")
        actionNode.assertExists().assertIsDisplayed().assertIsEnabled()

        val buttonBounds = actionNode.getBoundsInRoot()
        assertTrue(
            "紧缩高度下操作按钮顶缘应在卡片容器内：top=${buttonBounds.top}, hostTop=${hostBounds.top}",
            buttonBounds.top >= hostBounds.top - 0.5.dp,
        )
        assertTrue(
            "紧缩高度下操作按钮底缘不应被裁出容器：bottom=${buttonBounds.bottom}, hostBottom=${hostBounds.bottom}",
            buttonBounds.bottom <= hostBounds.bottom + 0.5.dp,
        )

        actionNode.performClick()
        compose.waitForIdle()
        assertTrue("点击紧缩态操作按钮后应触发接管", conversation.handoff.handing)
    }

    @Test
    fun externalSessionNoticeRendersAndClicksInsideUnboundedVerticalScroll() {
        val runtime = Fixtures.readyRuntime(app)
        val conversation = runtime.conversations.current
        val longSummary =
            (1..20).joinToString("\n") { idx ->
                "第 $idx 行：外层无界垂直滚动容器下说明正文必须受最大高度约束，既不能抛出无限约束异常，也不能把整屏撑爆。"
            }
        conversation.core {
            it.copy(
                blocked = true,
                handoff =
                    HandoffCard(
                        title = "对话正在别处运行",
                        summary = longSummary,
                        button = "接管对话",
                        enabled = true,
                    ),
            )
        }
        assertFalse(conversation.handoff.handing)

        compose.setContent {
            ZetaTheme {
                Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState())) {
                    ExternalSessionNotice(conversation = conversation)
                }
            }
        }
        compose.waitForIdle()

        compose.onNodeWithText("对话正在别处运行").assertExists().assertIsDisplayed()
        val actionNode = compose.onNodeWithText("接管对话")
        actionNode.assertExists().assertIsDisplayed().assertIsEnabled()

        actionNode.performClick()
        compose.waitForIdle()
        assertTrue("无界滚动容器内点击底部操作按钮后应触发接管", conversation.handoff.handing)
    }
}
