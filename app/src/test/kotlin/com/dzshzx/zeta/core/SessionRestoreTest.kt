package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.conv.ComposerModelMenu
import com.dzshzx.zeta.shots.Fixtures
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * 顶栏的模型名直接取中枢推送的 `composer.model`（优先 `chosenName`，其次 `inUse`，都没有时写「默认」）。
 * 接着已有会话时恢复哪个模型、思考强度由核心定（helper/conv，行为由 ClaudeResumeContractTest 固定）； 这里只看这边怎么显示、分支怎么交给核心。新对话的默认值见
 * [ClaudeDefaultsTest]。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class SessionRestoreTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private fun hub(): ConversationHub = Fixtures.readyHub(app)

    @Test
    fun shownModelFollowsComposerMenuFromHub() {
        val hub = hub()
        val conversation = hub.current
        assertNull(conversation.model)
        assertFalse(conversation.modelFromSession)
        // 中枢还没推来模型名时写「默认」
        assertEquals("默认", conversation.shownModelName)
        assertNull(conversation.usageModelLabel)
        // 中枢报了在用的具体模型
        conversation.core {
            it.copy(
                composerModel =
                    ComposerModelMenu(
                        available = true,
                        canOpen = true,
                        harness = true,
                        inUse = "Opus 5.5",
                        inUseDefault = true,
                    ),
                usageModelLabel = "Opus 5.5",
                effortLevels = listOf("low", "medium", "high"),
            )
        }
        assertEquals("Opus 5.5", conversation.shownModelName)
        assertEquals("Opus 5.5", conversation.usageModelLabel)
        assertEquals(listOf("low", "medium", "high"), conversation.effortLevels)
        // 对话里选了的模型优先于 inUse
        conversation.core {
            it.copy(
                model = "fable",
                composerModel =
                    it.composerModel.copy(
                        chosen = "fable",
                        chosenName = "Fable 5.2",
                        inUse = "Sonnet 5.5",
                    ),
            )
        }
        assertEquals("Fable 5.2", conversation.shownModelName)
    }

    /** 分支：在原对话的请求队列里发 conv.fork（从哪一条之后），新对话由核心那边建好，这边还没有会话号。 */
    @Test
    fun branchForksInTheCore() {
        val hub = hub()
        val core = FakeCore().install(hub)
        hub.open(SessionSummary("s-old", "", "/workspace/claude", "旧对话", "", 0))
        val source = hub.current
        val opened = core.next("conv.open").conv
        core.push(
            """{"type":"conv.items","conv":"$opened","full":true,"items":[""" +
                """{"kind":"user","id":"u1","text":"你好","uuid":"uuid-1"},{"kind":"answer","id":"a1","text":"你好！"}]}""",
        )
        core.state(opened) { it.copy(canRewind = true) }
        awaitCore { source.canRewind && source.items.size == 2 }
        hub.branch("a1")
        val branch = hub.current
        assertTrue(branch !== source)
        assertNull(branch.sessionId)
        val fork = core.next("conv.fork")
        assertEquals(opened, fork.conv)
        assertEquals("a1", fork.str("last"))
    }

    @Test
    fun modelIdsReadLikeTheirNames() {
        assertEquals("Opus 5.5", readableModelId("claude-opus-5-5"))
        assertEquals("Haiku 4.5", readableModelId("claude-haiku-4-5-20251001"))
        assertEquals("Opus 5.5 (1M)", readableModelId("claude-opus-5-5[1m]"))
        assertEquals("gpt-6-astra", readableModelId("gpt-6-astra"))
    }
}
