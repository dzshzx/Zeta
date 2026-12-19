package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Column
import androidx.compose.ui.test.assertHasClickAction
import androidx.compose.ui.test.assertHasNoClickAction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.Compaction
import com.dzshzx.zeta.core.NoticeCode
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class NoticeRowCompactionTest : ComposeUiTest() {
    @Test
    fun pureSuccessCompactionRendersClickableCapsuleWhileFailureFallsBackToNoticeBlock() {
        val succeeded =
            NoticeItem(
                id = "n-compact-ok",
                text = "上下文已自动压缩（压缩前 92K）",
                error = false,
                code = NoticeCode.AUTO_COMPACTED_FROM,
                args = buildJsonObject { put("tokens", "92K") },
                compaction = Compaction(trigger = "auto", preTokens = 92_000L, hasSummary = true),
            )
        val failed =
            NoticeItem(
                id = "n-compact-fail",
                text = "压缩上下文失败",
                error = true,
                code = "noticeCompactFailed",
            )
        val corruptedErrorWithCompaction =
            NoticeItem(
                id = "n-compact-err-meta",
                text = "压缩异常失败",
                error = true,
                code = NoticeCode.COMPACTED,
                compaction = Compaction(trigger = "manual", preTokens = 50_000L, hasSummary = true),
            )
        val plainNotice =
            NoticeItem(
                id = "n-stopped",
                text = "已停止",
                error = false,
                code = "noticeStopped",
            )
        var clicked: NoticeItem? = null

        compose.setContent {
            ZetaTheme {
                Column {
                    NoticeRow(succeeded, onOpenCompaction = { clicked = it })
                    NoticeRow(failed, onOpenCompaction = { clicked = it })
                    NoticeRow(corruptedErrorWithCompaction, onOpenCompaction = { clicked = it })
                    NoticeRow(plainNotice, onOpenCompaction = { clicked = it })
                }
            }
        }
        compose.waitForIdle()

        compose.onNodeWithText("上下文已自动压缩（压缩前 92K）").assertIsDisplayed().assertHasClickAction()
        compose.onNodeWithText("压缩上下文失败").assertIsDisplayed().assertHasNoClickAction()
        compose.onNodeWithText("上下文已压缩").assertIsDisplayed().assertHasNoClickAction()
        compose.onNodeWithText("已停止").assertIsDisplayed().assertHasNoClickAction()

        compose.onNodeWithText("上下文已自动压缩（压缩前 92K）").performClick()
        assertEquals(succeeded, clicked)
    }

    @Test
    fun chatFlowStateOpensCompactionOnlyForPureSuccessAndRespectsSuppression() {
        val state = ChatFlowState()
        val succeeded =
            NoticeItem(
                id = "n-ok",
                text = "上下文已压缩",
                error = false,
                code = NoticeCode.COMPACTED,
                compaction = Compaction(trigger = "manual", hasSummary = true),
            )
        val failed =
            NoticeItem(
                id = "n-fail",
                text = "压缩上下文失败",
                error = true,
                code = NoticeCode.COMPACTED,
                compaction = Compaction(trigger = "manual", hasSummary = true),
            )
        val plain = NoticeItem(id = "n-plain", text = "已停止", error = false, code = "noticeStopped")

        state.openCompaction(failed)
        assertEquals(ChatOverlay.None, state.overlay)

        state.openCompaction(plain)
        assertEquals(ChatOverlay.None, state.overlay)

        state.openCompaction(succeeded)
        assertEquals(ChatOverlay.Compaction(succeeded), state.overlay)
        assertEquals(
            ChatOverlay.Compaction(succeeded),
            state.visibleOverlay(usable = true, hasItems = true, mcpAvailable = false),
        )
        assertEquals(
            ChatOverlay.None,
            state.visibleOverlay(
                usable = true,
                hasItems = true,
                mcpAvailable = false,
                paneOpen = true,
            ),
        )
        val prompt =
            PermissionRequest(requestId = "p1", toolName = "Bash", input = JsonObject(emptyMap()))
        assertEquals(
            ChatOverlay.None,
            state.visibleOverlay(
                usable = true,
                hasItems = true,
                mcpAvailable = false,
                pending = prompt,
            ),
        )

        state.dismissIf<ChatOverlay.Usage>()
        assertEquals(ChatOverlay.Compaction(succeeded), state.overlay)

        state.dismissIf<ChatOverlay.Compaction>()
        assertEquals(ChatOverlay.None, state.overlay)
    }

    @Test
    fun clickingCompactionCapsuleInChatScreenLazyLoadsNoticeDetailAndPreservesContextRing() {
        val calls = AtomicInteger(0)
        val requestedConvId = AtomicReference<String?>(null)
        val requestedNoticeId = AtomicReference<String?>(null)
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCall("notice.detail") { params ->
                calls.incrementAndGet()
                requestedConvId.set((params["conv_id"] as? JsonPrimitive)?.content)
                requestedNoticeId.set((params["notice_id"] as? JsonPrimitive)?.content)
                buildJsonObject {
                    put("available", true)
                    put("summary", "### Compacted Summary\n\nKept key architecture decisions.")
                    put("truncated", false)
                    put("trigger", "auto")
                    put("pre_tokens", 128_000L)
                    put("post_tokens", 18_400L)
                    put("post_tokens_excludes_system", true)
                    put("covered_turns", 6)
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conv = runtime.conversations.current
        conv.prepare()
        transport.awaitCall("new")
        runtime.bridge.flush()
        val convId = runtime.bridge.convIdOf(conv)!!
        val succeeded =
            NoticeItem(
                id = "n-compact-1",
                text = "上下文已自动压缩（压缩前 128K）",
                error = false,
                code = NoticeCode.AUTO_COMPACTED_FROM,
                args = buildJsonObject { put("tokens", "128K") },
                compaction =
                    Compaction(
                        trigger = "auto",
                        preTokens = 128_000L,
                        postTokens = 18_400L,
                        postTokensExcludesSystem = true,
                        coveredTurns = 6,
                        hasSummary = true,
                    ),
            )
        val failed =
            NoticeItem(
                id = "n-compact-err",
                text = "压缩上下文失败",
                error = true,
                code = "noticeCompactFailed",
            )
        runtime.showChat("压缩测试", listOf(UserItem("u1", "hi"), succeeded, failed))
        conv.core {
            it.copy(
                usage =
                    UsageView(
                        fraction = 0.64f,
                        context = "128K / 200K",
                        contextKnown = true,
                        compactions = 1,
                    ),
            )
        }

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                    )
                }
            }
        }
        compose.waitForIdle()

        // Lazy: notice.detail must NOT be called before user clicks the capsule.
        assertEquals(0, calls.get())
        assertNull(requestedNoticeId.get())

        // Context ring is visible at 64% before opening the compaction sheet.
        compose
            .onNodeWithContentDescription(Strings.composerContextUsagePercent(64))
            .assertIsDisplayed()

        // Failed compaction renders as non-clickable NoticeBlock.
        compose.onNodeWithText("压缩上下文失败").assertIsDisplayed().assertHasNoClickAction()

        // Tap succeeded compaction capsule -> opens CompactionSheet and lazily fetches
        // notice.detail.
        compose.onNodeWithText("上下文已自动压缩（压缩前 128K）").performClick()

        awaitUi(10_000) {
            compose
                .onAllNodesWithText("Kept key architecture decisions.", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        assertEquals(1, calls.get())
        assertEquals(convId, requestedConvId.get())
        assertEquals("n-compact-1", requestedNoticeId.get())

        compose.onNodeWithText(Strings.compactionSheetTitle()).assertIsDisplayed()
        compose.onNodeWithText(Strings.compactionTriggerAuto()).assertIsDisplayed()
        compose.onNodeWithText(Strings.composerTurnCount(6)).assertIsDisplayed()
        compose.onNodeWithText("128K").assertIsDisplayed()
        compose.onNodeWithText("18.4K").assertIsDisplayed()
        compose.onNodeWithText(Strings.compactionPostExcludesSystem()).assertIsDisplayed()

        // Guardrail (531c4d6): bottom-bar context ring MUST remain intact (never wrongly cleared).
        assertEquals(0.64f, conv.usage.fraction)
        assertEquals(true, conv.usage.contextKnown)
        assertEquals("128K / 200K", conv.usage.context)
    }
}
