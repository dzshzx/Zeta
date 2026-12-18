package com.dzshzx.zeta.ui.voice

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.click
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import com.dzshzx.zeta.core.voice.SpeechEngine
import com.dzshzx.zeta.core.voice.SpeechInputError
import com.dzshzx.zeta.core.voice.SpeechPhase
import com.dzshzx.zeta.core.voice.SpeechState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.chat.BarButton
import com.dzshzx.zeta.ui.chat.Composer
import com.dzshzx.zeta.ui.chat.LocalComposerNarrow
import com.dzshzx.zeta.ui.chat.composerToolGap
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** 麦克风键：轻点听写进草稿、按住松手直发、移开取消，读屏的动作，和状态条。 */
class TalkTest : ComposeUiTest() {
    private class FakeEngine : SpeechEngine {
        override val state = MutableStateFlow(SpeechState())
        var starts = 0
        var autoEnd = false
        var finishes = 0
        var cancels = 0
        lateinit var deliver: (String) -> Unit
        lateinit var fail: (SpeechInputError) -> Unit

        override fun start(
            autoEnd: Boolean,
            onResult: (String) -> Unit,
            onError: (SpeechInputError) -> Unit,
        ) {
            starts++
            this.autoEnd = autoEnd
            state.value = SpeechState(SpeechPhase.Listening)
            deliver = {
                state.value = SpeechState()
                onResult(it)
            }
            fail = {
                state.value = SpeechState()
                onError(it)
            }
        }

        override fun finish() {
            finishes++
            state.value = state.value.copy(phase = SpeechPhase.Finishing)
        }

        override fun cancel() {
            cancels++
            state.value = SpeechState()
        }
    }

    private val engine = FakeEngine()
    private val talk = Talk(engine)
    private val draft = TextFieldState()
    private val sent = mutableListOf<String>()

    private fun showComposer() {
        compose.setContent {
            ZetaTheme {
                androidx.compose.foundation.layout.Column {
                    TalkBar(talk)
                    Composer(
                        state = draft,
                        busy = false,
                        enabled = true,
                        attachments = emptyList(),
                        files = emptyList(),
                        onPickImages = {},
                        onTakePhoto = {},
                        onPickFiles = {},
                        onEnterPath = {},
                        onOpenPrompts = {},
                        onRemoveAttachment = {},
                        onRemoveFile = {},
                        onSend = { sent += it },
                        onStop = {},
                        talk = talk,
                    )
                }
            }
        }
        compose.waitForIdle()
    }

    private fun mic(description: String = Strings.composerStartVoiceInput()) =
        compose.onNodeWithContentDescription(description)

    @Test
    fun tapDictatesIntoTheDraft() {
        showComposer()
        compose.runOnIdle { draft.edit { append("已有的字") } }
        mic().performTouchInput { click() }
        compose.waitForIdle()
        assertEquals(1, engine.starts)
        compose.runOnIdle { engine.state.value = SpeechState(SpeechPhase.Listening, "加上这句") }
        compose.onNodeWithText("加上这句").assertExists()
        compose.onNodeWithText(Strings.commonDone()).performClick()
        compose.waitForIdle()
        assertEquals(1, engine.finishes)
        compose.runOnIdle { engine.deliver("加上这句。") }
        assertEquals("已有的字加上这句。", draft.text.toString())
        assertTrue("听写不自动发", sent.isEmpty())
    }

    @Test
    fun sendWhileDictatingSendsWithTheLastWords() {
        showComposer()
        mic().performTouchInput { click() }
        compose.waitForIdle()
        compose.onNodeWithContentDescription(Strings.composerSend()).performClick()
        compose.waitForIdle()
        compose.runOnIdle { engine.deliver("直接发") }
        assertEquals(listOf("直接发"), sent)
        assertEquals("", draft.text.toString())
    }

    private fun hold(ms: Long = 600) {
        mic().performTouchInput { down(center) }
        // 时间走的是虚拟时钟，按够了才算按住
        compose.mainClock.advanceTimeBy(ms)
        compose.waitForIdle()
    }

    private fun node(description: String) = compose.onNodeWithContentDescription(description)

    @Test
    fun holdSendsOnRelease() {
        showComposer()
        hold()
        assertTrue(talk.holding)
        compose.onNodeWithText(Strings.composerTalkReleaseSend()).assertExists()
        node(Strings.composerFinishVoiceInput()).performTouchInput {
            advanceEventTime(500)
            up()
        }
        compose.waitForIdle()
        assertEquals(1, engine.finishes)
        compose.runOnIdle { engine.deliver("跑一下测试") }
        assertEquals(listOf("跑一下测试"), sent)
    }

    @Test
    fun slidingAwayCancels() {
        showComposer()
        hold()
        node(Strings.composerFinishVoiceInput()).performTouchInput {
            moveBy(androidx.compose.ui.geometry.Offset(0f, -height * 4f))
        }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.composerTalkReleaseCancel()).assertExists()
        node(Strings.composerFinishVoiceInput()).performTouchInput { up() }
        compose.waitForIdle()
        assertEquals(1, engine.cancels)
        assertEquals(0, engine.finishes)
    }

    @Test
    fun quickPressKeepsDictating() {
        showComposer()
        hold(ms = 200)
        assertTrue(talk.holding)
        node(Strings.composerFinishVoiceInput()).performTouchInput { up() }
        compose.waitForIdle()
        assertEquals("短短一按当轻点", false, talk.holding)
        assertTrue(engine.state.value.active)
        assertEquals(0, engine.finishes)
    }

    /** 还没松手就录满了：只进草稿，不替用户发出去。 */
    @Test
    fun endingBeforeReleaseGoesToTheDraft() {
        showComposer()
        hold()
        compose.runOnIdle { engine.deliver("说了很久") }
        assertEquals("说了很久", draft.text.toString())
        assertTrue(sent.isEmpty())
    }

    @Test
    fun problemsShowInTheBarWithAWayToSettings() {
        showComposer()
        compose.runOnIdle {
            talk.tap()
            engine.fail(SpeechInputError(SpeechInputError.CLOUD, "连不上语音识别服务"))
        }
        compose.waitForIdle()
        compose.onNodeWithText("连不上语音识别服务").assertExists()
        compose.onNodeWithText(Strings.voiceOpenSettings()).assertExists()
        node(Strings.commonClose()).performClick()
        compose.waitForIdle()
        assertEquals(null, talk.problem)
        compose.runOnIdle {
            talk.tap()
            engine.deliver(" ")
        }
        assertEquals(Strings.composerNoSpeechHeard(), talk.problem?.message)
    }

    @Test
    fun screenReaderStartsFinishesAndCancels() {
        showComposer()
        mic().performSemantics()
        assertEquals(1, engine.starts)
        val actions =
            node(Strings.composerFinishVoiceInput())
                .fetchSemanticsNode()
                .config
                .getOrNull(SemanticsActions.CustomActions)
        val cancel = actions!!.single { it.label == Strings.composerCancelVoiceInput() }
        compose.runOnIdle { assertTrue(cancel.action()) }
        assertEquals(1, engine.cancels)
        mic().performSemantics()
        node(Strings.composerFinishVoiceInput()).performSemantics()
        assertEquals(1, engine.finishes)
    }

    private fun androidx.compose.ui.test.SemanticsNodeInteraction.performSemantics() {
        val click = fetchSemanticsNode().config.getOrNull(SemanticsActions.OnClick)
        compose.runOnIdle { click!!.action!!.invoke() }
        compose.waitForIdle()
    }

    /** 助理浮窗：点一下说完就发，不用再点。 */
    @Test
    fun autoSendFinishesAndSendsByItself() {
        val direct = Talk(engine, autoSend = true)
        val got = mutableListOf<Pair<String, Boolean>>()
        direct.onText = { text, send -> got += text to send }
        direct.tap()
        assertTrue(engine.autoEnd)
        engine.deliver("几点了")
        assertTrue(direct.hold())
        assertEquals(false, engine.autoEnd)
        direct.release()
        engine.deliver("明天呢")
        assertEquals(listOf("几点了" to true, "明天呢" to true), got)
    }

    @Test
    fun spokenTextReplacesTheSelection() {
        val state = TextFieldState("run tests now", TextRange(4, 9))
        state.insertSpoken("the build")
        assertEquals("run the build now", state.text.toString())
        assertEquals(TextRange(13), state.selection)
        val word = TextFieldState("open", TextRange(4))
        word.insertSpoken("settings")
        assertEquals("open settings", word.text.toString())
        val start = TextFieldState("设置", TextRange(0))
        start.insertSpoken("打开 Zeta")
        assertEquals("打开 Zeta设置", start.text.toString())
    }

    @Test
    fun talkBarHeightStaysStableFromDictatingToFinishing() {
        compose.setContent {
            ZetaTheme {
                Column {
                    TalkBar(talk, Modifier.testTag("talk-bar"))
                }
            }
        }
        compose.runOnIdle {
            talk.tap()
            engine.state.value = SpeechState(SpeechPhase.Listening, "正在听写")
        }
        compose.waitForIdle()
        val dictatingHeight = compose.onNodeWithTag("talk-bar").getBoundsInRoot().height

        compose.runOnIdle { talk.finish() }
        compose.waitForIdle()
        val finishingHeight = compose.onNodeWithTag("talk-bar").getBoundsInRoot().height

        assertEquals(40.dp.value, dictatingHeight.value, 0.5f)
        assertEquals(dictatingHeight.value, finishingHeight.value, 0.5f)
    }

    @Test
    fun composerToolGapUsesVisibleButtonCount() {
        assertNotNull(composerToolGap(270.dp, buttons = 1))
        assertNotNull("7 个按钮在 270dp 可放下", composerToolGap(270.dp, buttons = 7))
        assertNull("8 个按钮在 270dp 才需进窄屏模式", composerToolGap(270.dp, buttons = 8))

        // Composer 内边距：ChatPanelContentPadding 左右各需扣除，这里给足 270dp 以上内容宽但不到 8 个按钮的宽度
        compose.setContent {
            ZetaTheme {
                Box(Modifier.width(300.dp)) {
                    Composer(
                        state = draft,
                        busy = false,
                        enabled = true,
                        attachments = emptyList(),
                        files = emptyList(),
                        onPickImages = {},
                        onTakePhoto = {},
                        onPickFiles = {},
                        onEnterPath = {},
                        onOpenPrompts = {},
                        onRemoveAttachment = {},
                        onRemoveFile = {},
                        onSend = {},
                        onStop = {},
                        talk = talk,
                        tools = {
                            repeat(3) { i ->
                                BarButton("工具$i", onClick = {}) {}
                            }
                            if (!LocalComposerNarrow.current) {
                                BarButton("负载", onClick = {}) {}
                            }
                        },
                    )
                }
            }
        }
        compose.waitForIdle()
        // 3 个工具 + 1 个负载 + 附件 + 麦克风 + 发送 = 7 个按钮，不应被误判为窄屏而隐藏「负载」
        compose.onNodeWithContentDescription("负载").assertExists()
    }
}
