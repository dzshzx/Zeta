package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onAllNodesWithText
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ThoughtItem
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.conv.ItemAppend
import com.dzshzx.zeta.core.conv.ItemsChange
import com.dzshzx.zeta.core.coreItems
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import org.junit.Assert.assertFalse
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

abstract class AnswerRevealHarness(motionScale: Float) : ComposeUiTest(motionScale) {
    protected val cache = StreamingMarkdownStateCache()
    protected var item by mutableStateOf(AnswerItem("a1", "先看一下", streaming = true))

    protected fun frame() {
        compose.waitForIdle()
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
    }

    /**
     * 等 Dispatchers.Default 上的 Markdown 解析把 [text] 的结果交回流式状态（不拨时钟，显现不会往前走）。 解析不算在 Compose
     * 的空闲判断里，按真实时间设截止。
     */
    protected fun awaitParsed(text: String, complete: Boolean) {
        val deadline = System.currentTimeMillis() + TIMEOUT_MS
        while (true) {
            compose.waitForIdle()
            val state = cache.states["a1"]
            assertTrue("流式状态在显现收尾之前就删掉了", state != null)
            val snapshot = state!!.snapshot
            if (snapshot?.originalSource == text && snapshot.isComplete == complete) return
            check(System.currentTimeMillis() < deadline) { "等了 ${TIMEOUT_MS / 1000} 秒还没解析完：$text" }
            Thread.sleep(5)
        }
    }

    protected fun framesUntil(what: String, done: () -> Boolean) {
        val deadline = System.currentTimeMillis() + TIMEOUT_MS
        while (!done()) {
            check(System.currentTimeMillis() < deadline) { "等了 ${TIMEOUT_MS / 1000} 秒还没等到：$what" }
            frame()
        }
    }

    protected fun streamThenFinishWithTail() {
        val runtime = Fixtures.readyRuntime(app)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    val streamingIds = setOfNotNull(item.id.takeIf { item.streaming })
                    LaunchedEffect(streamingIds) { cache.discardWhenUnused(streamingIds) }
                    AnswerBlock(item, cache)
                }
            }
        }
        awaitParsed("先看一下", complete = false)
        repeat(3) { frame() }
        val tail = "改好了：构建命令换成了 tools/gradle，顺手把 CLAUDE.md 里过期的两句也删了。".repeat(6)
        compose.runOnUiThread { item = item.copy(text = item.text + tail, streaming = false) }
        frame()
        awaitParsed(item.text, complete = true)
    }

    private companion object {
        const val TIMEOUT_MS = 20_000L
    }
}

class AnswerRevealTest : AnswerRevealHarness(motionScale = 1f) {
    @Test
    fun streamingStateOutlivesTheStreamUntilRevealDrains() {
        streamThenFinishWithTail()
        repeat(3) { frame() }
        val state = cache.states["a1"]
        assertTrue("回答结束、显现收尾之前，流式状态要留着", state != null)
        assertFalse("这时尾部的字还在显现", state!!.revealCoordinator.drained.value)

        framesUntil("流式状态删掉") { !cache.states.containsKey("a1") }
    }

    @Test
    fun oversizedAnswerHandOffNeverFlashesRawMarkdown() {
        val runtime = Fixtures.readyRuntime(app)
        // 超过 StaticMarkdownDocumentCache 128 KB 上限，静态缓存不会收纳；验证交接给 StaticMarkdown 时直用已解析快照而不闪原始
        // Markdown。
        val bigText = "**粗体校验标记**\n\n" + "a".repeat(130 * 1024)
        item = AnswerItem("a1", bigText, streaming = true)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    val streamingIds = setOfNotNull(item.id.takeIf { item.streaming })
                    LaunchedEffect(streamingIds) { cache.discardWhenUnused(streamingIds) }
                    AnswerBlock(item, cache)
                }
            }
        }
        awaitParsed(bigText, complete = false)
        repeat(2) { frame() }
        compose.runOnUiThread { item = item.copy(streaming = false) }
        frame()
        awaitParsed(bigText, complete = true)

        framesUntil("流式状态交接完成") {
            assertTrue(
                "交接期间不应闪出未解析的原始 Markdown",
                compose
                    .onAllNodesWithText("**粗体校验标记**", substring = true)
                    .fetchSemanticsNodes()
                    .isEmpty(),
            )
            !cache.states.containsKey("a1")
        }
        repeat(3) {
            frame()
            assertTrue(
                "交接后不应闪出未解析的原始 Markdown",
                compose
                    .onAllNodesWithText("**粗体校验标记**", substring = true)
                    .fetchSemanticsNodes()
                    .isEmpty(),
            )
            assertTrue(
                "交接后应保持已排版文本",
                compose
                    .onAllNodesWithText("粗体校验标记", substring = true)
                    .fetchSemanticsNodes()
                    .isNotEmpty(),
            )
        }
    }

    @Test
    fun rapidSnapshotsStillExitCatchingUp() {
        val runtime = Fixtures.readyRuntime(app)
        item = AnswerItem("a1", "第一段", streaming = true)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme { AnswerBlock(item, cache) }
            }
        }
        awaitParsed("第一段", complete = false)
        // 每帧连续到达新快照时，catchingUp 不应被新快照反复取消重启而永久卡在 true。
        var text = "第一段"
        repeat(4) { i ->
            text += "追加$i"
            compose.runOnUiThread { item = item.copy(text = text) }
            frame()
            awaitParsed(text, complete = false)
        }
        frame()
        val state = checkNotNull(cache.states["a1"])
        assertFalse("高速连续推送新快照时 catchingUp 应正常退出", state.revealCoordinator.catchingUp)
    }
}

class AnswerRevealNoMotionTest : AnswerRevealHarness(motionScale = 0f) {
    @Test
    fun visibleRowsReceiveNewTextWithoutRebuildingTheConversation() {
        val runtime = Fixtures.readyRuntime(app)
        val conversation = runtime.conversations.current
        val user = UserItem("u", "问题")
        runtime.showChat(
            "对话",
            listOf(user, ThoughtItem("t", "准备", true), AnswerItem("a", "第一段", true)),
        )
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
        awaitNodes(hasText("第一段"))
        fun append(index: Int, id: String, text: String) {
            compose.runOnUiThread {
                val change =
                    ItemsChange(false, index, 0, emptyList(), append = ItemAppend(id, text = text))
                conversation.coreItems(checkNotNull(change.applyTo(conversation.items)))
            }
        }
        val rows = conversation.messageRows
        append(2, "a", "继续")
        awaitNodes(hasText("第一段继续"))
        assertSame(rows, conversation.messageRows)
        append(1, "t", "完成")
        awaitNodes(hasText("准备完成"))
        append(1, "t", "，继续")
        awaitNodes(hasText("准备完成，继续"))
        compose.runOnUiThread {
            conversation.coreItems(listOf(user, AnswerItem("a", "最后一段", false)))
        }
        awaitNodes(hasText("最后一段"))
        awaitNodes(hasText("第一段继续"), present = false)
    }

    @Test
    fun newTextIsShownAtOnce() {
        streamThenFinishWithTail()
        val reveal = cache.states.getValue("a1").revealCoordinator
        framesUntil("流式状态删掉") {
            assertTrue("倍率为 0 时新到的字一排上版就显示完，不该有积压", reveal.drained.value)
            !cache.states.containsKey("a1")
        }
    }
}
