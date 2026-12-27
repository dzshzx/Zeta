package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.Compaction
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.NoticeCode
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.isVisibleOrTransitioning
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ChatOverlaysRegressionTest : ComposeUiTest(motionScale = 1f) {
    @Test
    fun compactionOpenedInChatScreenSurvivesOwnBlocksChatSheetsAndDefersPromptUntilExitEnds() {
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCall("notice.detail") {
                buildJsonObject {
                    put("available", true)
                    put("summary", "Compaction summary survives blocksChatSheets.")
                    put("truncated", false)
                    put("trigger", "auto")
                    put("pre_tokens", 128_000L)
                    put("post_tokens", 18_400L)
                    put("covered_turns", 6)
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conv = runtime.conversations.current
        conv.prepare()
        transport.awaitCall("new")
        runtime.bridge.flush()
        val notice =
            NoticeItem(
                id = "n-compact-live",
                text = "上下文已自动压缩（压缩前 128K）",
                error = false,
                code = NoticeCode.AUTO_COMPACTED_FROM,
                args = buildJsonObject { put("tokens", "128K") },
                compaction =
                    Compaction(
                        trigger = "auto",
                        preTokens = 128_000L,
                        postTokens = 18_400L,
                        coveredTurns = 6,
                        hasSummary = true,
                    ),
            )
        runtime.showChat("压缩详情回归", listOf(UserItem("u1", "hi"), notice))

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme { ChatScreen(onOpenPane = {}, onOpenSettings = {}) }
            }
        }
        advanceUi(800)

        compose.onNodeWithText("上下文已自动压缩（压缩前 128K）").performClick()
        advanceUi(800)
        awaitUi(5_000) {
            compose
                .onAllNodesWithText(
                    "Compaction summary survives blocksChatSheets.",
                    substring = true,
                )
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        compose.onNodeWithText(Strings.compactionSheetTitle()).assertIsDisplayed()
        compose.onNodeWithText("128K").assertIsDisplayed()

        // 审批到达压掉 Compaction 开始退场：退场动画尚未结束前，PromptSheet 必须受 blocksChatSheets 阻断不得叠加弹出
        val req =
            PermissionRequest(
                requestId = "req-after-compact",
                toolName = "Bash",
                input = buildJsonObject { put("command", "ls") },
                look = ToolLook("terminal", "ls"),
            )
        compose.mainClock.autoAdvance = false
        compose.runOnIdle { conv.core { it.copy(prompts = listOf(req)) } }
        compose.mainClock.advanceTimeBy(32)
        assertTrue(
            "Compaction 退场期间 PromptSheet 不得提前盖在上方",
            compose.onAllNodesWithText(Strings.composerDeny()).fetchSemanticsNodes().isEmpty(),
        )

        // Compaction 退场收尾后，blocksChatSheets 释放，PromptSheet 正常弹出
        compose.mainClock.autoAdvance = true
        advanceUi(1_200)
        awaitUi(5_000) {
            compose.onAllNodesWithText(Strings.composerDeny()).fetchSemanticsNodes().isNotEmpty()
        }
    }

    @Test
    fun remoteDirPickerOverlayRetainsOpenKeyAndInitialPathDuringExitAndReleasesAfterExit() {
        val openCalls = AtomicInteger(0)
        val openedCurrentPaths = CopyOnWriteArrayList<String>()
        val transport =
            InMemoryHubTransport()
                .onCall("dirpicker.open") { params ->
                    val seq = openCalls.incrementAndGet()
                    openedCurrentPaths += (params["current"] as? JsonPrimitive)?.content.orEmpty()
                    val path = if (seq == 1) "/workspace/alpha" else "/workspace/beta"
                    val entry = if (seq == 1) "alpha_dir" else "beta_dir"
                    Json.parseToJsonElement(
                        """
                        {
                          "picker_id": "p-$seq",
                          "state_seq": 1,
                          "path": "$path",
                          "input": "$path",
                          "parent": "/workspace",
                          "status": "ready",
                          "entries": [{"name": "$entry", "target": "$path/$entry"}],
                          "can_confirm": true
                        }
                        """
                            .trimIndent(),
                    )
                }
                .onCall("dirpicker.go") { params ->
                    val pickerId = (params["picker_id"] as? JsonPrimitive)?.content ?: "p-1"
                    val path = if (pickerId == "p-1") "/workspace/alpha" else "/workspace/beta"
                    val entry = if (pickerId == "p-1") "alpha_dir" else "beta_dir"
                    Json.parseToJsonElement(
                        """
                        {
                          "picker_id": "$pickerId",
                          "state_seq": 2,
                          "path": "$path",
                          "input": "$path",
                          "parent": "/workspace",
                          "status": "ready",
                          "entries": [{"name": "$entry", "target": "$path/$entry"}],
                          "can_confirm": true
                        }
                        """
                            .trimIndent(),
                    )
                }
                .onCall("dirpicker.close") { buildJsonObject {} }

        val runtime = Fixtures.readyRuntime(app, transport = transport)
        var conversation by
            mutableStateOf(
                Conversation(
                    store = runtime.conversations,
                    cwd = "/workspace/alpha",
                    sessionId = "s-alpha",
                    title = "Alpha",
                    backend = Fixtures.workstation.id,
                ),
            )
        val flow = ChatFlowState()
        val transition = MutableTransitionState(false)

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatRemoteDirPickerOverlay(
                        conversation = conversation,
                        flow = flow,
                        state = transition,
                    )
                }
            }
        }
        compose.runOnIdle { flow.openRemoteDirPicker() }
        advanceUi(800)
        awaitUi(5_000) {
            compose.onAllNodesWithText("alpha_dir").fetchSemanticsNodes().isNotEmpty()
        }
        assertEquals(1, openCalls.get())
        assertEquals(listOf("/workspace/alpha"), openedCurrentPaths)

        // 退场期间切换 conversation（backend/cwd 均变）：因 rememberRetainedWhile 锁存退场态，不得重建 DirPickerAdapter
        // 复发 RPC
        compose.mainClock.autoAdvance = false
        compose.runOnIdle {
            flow.dismissIf<ChatOverlay.RemoteDirPicker>()
            conversation =
                Conversation(
                    store = runtime.conversations,
                    cwd = "/workspace/beta",
                    sessionId = "s-beta",
                    title = "Beta",
                    backend = "other-host",
                )
        }
        compose.mainClock.advanceTimeBy(32)
        assertTrue(transition.isVisibleOrTransitioning)
        compose.onNodeWithText("alpha_dir").assertExists()
        assertEquals("退场期间不得用新会话上下文重发 dirpicker.open", 1, openCalls.get())

        // 退场收尾后清空锁存，再次打开时按新会话 initialPath 与新 openKey 发起请求
        compose.mainClock.autoAdvance = true
        advanceUi(1_200)
        assertFalse(transition.isVisibleOrTransitioning)
        assertEquals(1, openCalls.get())

        compose.runOnIdle {
            conversation =
                Conversation(
                    store = runtime.conversations,
                    cwd = "/workspace/beta",
                    sessionId = "s-beta-2",
                    title = "Beta2",
                    backend = Fixtures.workstation.id,
                )
            flow.openRemoteDirPicker()
        }
        advanceUi(800)
        awaitUi(5_000) {
            compose.onAllNodesWithText("beta_dir").fetchSemanticsNodes().isNotEmpty()
        }
        assertEquals(2, openCalls.get())
        assertEquals(listOf("/workspace/alpha", "/workspace/beta"), openedCurrentPaths)
    }
}
