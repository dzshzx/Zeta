package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.conv.AllowAll
import com.dzshzx.zeta.core.conv.ComposerModelChoice
import com.dzshzx.zeta.core.conv.ComposerModelMenu
import com.dzshzx.zeta.shots.Fixtures
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 中枢推来的聊天页怎么解：新旧版本间可选字段缺失按缺省处理；有这个字段但格式不对时报错（[HubFormatException]），不当成没有； 条目增量和这边对不上时不再往下套，等整份。 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class HubChatDecoderTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private fun delta(chat: String): HubDelta {
        val raw =
            ZetaHubProtocol.parseObject("""{"seq":5,"base_seq":4,"full":false,"chat":$chat}""")
        return ZetaHubProtocol.decodeDelta(raw)
    }

    private fun answer(id: String, text: String) = """{"kind":"answer","id":"$id","text":"$text"}"""

    private fun chat(vararg changes: String) =
        HubChatDecoder.decodeDelta(
                delta(
                    """{"conv_id":"r1/w1","backend":"r1","key":"c1","items":[${changes.joinToString(",")}]}""",
                ),
            )
            .chat!!

    @Test
    fun optionalFieldsMissingDecodeToDefaults() {
        val patch = HubChatDecoder.decodeDelta(delta("""{"conv_id":"r1/w1","backend":"r1"}"""))
        val chat = patch.chat!!
        assertTrue(patch.hasChat)
        assertEquals("r1/w1", chat.convId)
        assertTrue(chat.itemChanges.isEmpty())
        assertNull(chat.state.model)
        assertTrue(chat.state.prompts.isEmpty())
    }

    /** 输入栏的模式清单、按钮文案和本对话全部放行照中枢给的解出来；Claude Code 对话没有 allow_all，是 null；allow_all 不是对象时报错。 */
    @Test
    fun composerModesAndAllowAll() {
        val agy =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w1","composer":{"mode":"plan","mode_label":"计划模式",""" +
                            """"modes":[{"value":"default","name":"逐项确认"},{"value":"plan","name":"计划模式"}],""" +
                            """"allow_all":{"on":true,"locked":true}}}""",
                    ),
                )
                .chat!!
                .state
        assertEquals(listOf("default" to "逐项确认", "plan" to "计划模式"), agy.modes)
        assertEquals(AllowAll(on = true, locked = true), agy.allowAll)
        assertEquals("plan", agy.mode.shown)
        assertEquals("计划模式", agy.modeLabel)

        val agyUnset =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w1","composer":{"mode":"","mode_label":"默认模式","modes":[]}}""",
                    ),
                )
                .chat!!
                .state
        assertEquals("", agyUnset.mode.shown)
        assertEquals("默认模式", agyUnset.modeLabel)

        val claude =
            HubChatDecoder.decodeDelta(
                    delta("""{"conv_id":"r1/w1","composer":{"mode":"default","modes":[]}}"""),
                )
                .chat!!
                .state
        assertNull(claude.allowAll)
        assertTrue(claude.modes.isEmpty())
        assertEquals("", claude.modeLabel)

        assertThrows(HubFormatException::class.java) {
            HubChatDecoder.decodeDelta(
                delta("""{"conv_id":"r1/w1","composer":{"allow_all":true}}"""),
            )
        }
    }

    /** 中枢推送的 `composer.model`、`composer.effort_levels` 与 `composer.usage.model` 完整解码；格式不对报错。 */
    @Test
    fun composerModelEffortLevelsAndUsageLabel() {
        val state =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w1","composer":{""" +
                            """"model":{"available":true,"harness":true,"chosen":"opus","chosen_name":"Opus 5.5",""" +
                            """"in_use":"Opus 5.5","in_use_default":true,""" +
                            """"orchestrators":[{"value":"orch-a","name":"Neon"}],""" +
                            """"latest":[{"value":"opus","name":"Opus 5.5"}],""" +
                            """"older":[{"value":"claude-opus-4-6","name":"Opus 4.6"}]},""" +
                            """"effort_levels":["low","medium","high"],""" +
                            """"usage":{"model":"Opus 5.5"}}}""",
                    ),
                )
                .chat!!
                .state
        assertEquals(
            ComposerModelMenu(
                available = true,
                harness = true,
                chosen = "opus",
                chosenName = "Opus 5.5",
                inUse = "Opus 5.5",
                inUseDefault = true,
                orchestrators = listOf(ComposerModelChoice("orch-a", "Neon")),
                latest = listOf(ComposerModelChoice("opus", "Opus 5.5")),
                older = listOf(ComposerModelChoice("claude-opus-4-6", "Opus 4.6")),
            ),
            state.composerModel,
        )
        assertEquals("opus", state.model)
        assertEquals(listOf("low", "medium", "high"), state.effortLevels)
        assertEquals("Opus 5.5", state.usageModelLabel)

        // 空数组 effort_levels:[] 代表不可调思考强度（与缺失时的 null 区分）
        val locked =
            HubChatDecoder.decodeDelta(
                    delta("""{"conv_id":"r1/w1","composer":{"effort_levels":[]}}"""),
                )
                .chat!!
                .state
        assertEquals(emptyList<String>(), locked.effortLevels)
        assertNull(locked.usageModelLabel)

        assertThrows(HubFormatException::class.java) {
            HubChatDecoder.decodeDelta(
                delta("""{"conv_id":"r1/w1","composer":{"model":"bad"}}"""),
            )
        }
        assertThrows(HubFormatException::class.java) {
            HubChatDecoder.decodeDelta(
                delta("""{"conv_id":"r1/w1","composer":{"effort_levels":"high"}}"""),
            )
        }
    }

    @Test
    fun malformedChatOrItemsAreErrorsNotEmpty() {
        assertThrows(HubFormatException::class.java) {
            HubChatDecoder.decodeDelta(delta(""""坏了""""))
        }
        assertThrows(HubFormatException::class.java) {
            HubChatDecoder.decodeDelta(delta("""{"conv_id":"r1/w1","items":{"full":true}}"""))
        }
        // 丢掉一项就整串错位：变化里有一项不是对象时整份报错，不跳过
        assertThrows(HubFormatException::class.java) {
            HubChatDecoder.decodeDelta(
                delta(
                    """{"conv_id":"r1/w1","items":[{"full":true,"items":[${answer("a1", "x")},"坏了"]}]}""",
                ),
            )
        }
        assertThrows(HubFormatException::class.java) {
            HubChatDecoder.decodeDelta(delta("""{"conv_id":"r1/w1","items":[7]}"""))
        }
    }

    @Test
    fun mismatchedSpliceWaitsForFullItems() {
        val conv =
            Conversation(Fixtures.readyHub(app), "/workspace/claude", null, "", historyFile = null)
        val full = chat("""{"full":true,"items":[${answer("a1", "一")},${answer("a2", "二")}]}""")
        assertTrue(conv.applyHubProjection(full))
        assertEquals(listOf("一", "二"), conv.items.filterIsInstance<AnswerItem>().map { it.text })

        // 越界的增量：不套，留着现有条目
        val outOfRange = chat("""{"at":5,"remove":0,"items":[${answer("a9", "九")}]}""")
        assertFalse(conv.applyHubProjection(outOfRange))
        assertEquals(listOf("一", "二"), conv.items.filterIsInstance<AnswerItem>().map { it.text })

        // 对不上以后，套得上的增量也不套（会套错位置），直到整份来
        val fitting = chat("""{"at":0,"remove":1,"items":[${answer("a1", "改")}]}""")
        assertFalse(conv.applyHubProjection(fitting))
        assertEquals(listOf("一", "二"), conv.items.filterIsInstance<AnswerItem>().map { it.text })

        val again =
            chat(
                """{"full":true,"items":[${answer("a1", "一")},${answer("a2", "二")},${answer("a3", "三")}]}""",
                """{"at":2,"remove":1,"items":[${answer("a3", "叁")}]}""",
            )
        assertTrue(conv.applyHubProjection(again))
        assertEquals(
            listOf("一", "二", "叁"),
            conv.items.filterIsInstance<AnswerItem>().map { it.text },
        )
    }
}
