package com.dzshzx.zeta.assistant

import android.app.Application
import android.content.ComponentName
import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.clearText
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.SoftwareKeyboardController
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.click
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToIndex
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipe
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.width
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.voice.SpeechEngine
import com.dzshzx.zeta.core.voice.SpeechInputError
import com.dzshzx.zeta.core.voice.SpeechPhase
import com.dzshzx.zeta.core.voice.SpeechState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.voice.Talk
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.rules.ExternalResource
import org.junit.rules.RuleChain
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class AssistantScreenTest {
    private val register =
        object : ExternalResource() {
            override fun before() {
                // 测试用的空 Activity 不在应用清单里，开测前登记给 Robolectric
                val app = ApplicationProvider.getApplicationContext<Application>()
                Shadows.shadowOf(app.packageManager)
                    .addActivityIfNotPresent(ComponentName(app, ComponentActivity::class.java))
            }
        }
    private val compose = createAndroidComposeRule<ComponentActivity>()

    @get:Rule val rules: RuleChain = RuleChain.outerRule(register).around(compose)

    private val sent = mutableListOf<String>()
    private var dismissed = 0
    private var opened = 0
    private var stopped = 0
    private var draftWhenSent: String? = null

    private fun show(
        draft: TextFieldState = TextFieldState(),
        reply: ReplyView? = null,
        sending: Boolean = false,
        suggestions: List<String> = listOf("这页讲了什么", "总结要点"),
    ) {
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                AssistantScreen(
                    screen = ScreenChip("设置", null, removed = false),
                    reply = reply,
                    draft = draft,
                    suggestions = suggestions,
                    sending = sending,
                    problem = null,
                    visible = true,
                    onSend = {
                        draftWhenSent = draft.text.toString()
                        sent += it
                    },
                    onToggleScreen = {},
                    onOpen = { opened++ },
                    onDismiss = { dismissed++ },
                    onStop = { stopped++ },
                )
            }
        }
        compose.waitForIdle()
    }

    private val sendKey = hasContentDescription("发送")

    @Test
    fun submitClearsTheDraftBeforeSending() {
        show(draft = TextFieldState(" 今天天气 "))
        compose.onNode(sendKey).performClick()
        assertEquals(listOf(" 今天天气 "), sent)
        assertEquals("交给调用方时草稿已经空了", "", draftWhenSent)
    }

    @Test
    fun emptyDraftCannotBeSent() {
        show()
        compose.onNode(sendKey).assertIsNotEnabled()
        compose.onAllNodes(sendKey).assertCountEquals(1)
    }

    @Test
    fun suggestionSendsItsTextAndKeepsTheDraft() {
        val draft = TextFieldState("草稿")
        show(draft = draft)
        compose.onNodeWithText("总结要点").performClick()
        assertEquals(listOf("总结要点"), sent)
        assertEquals("草稿", draft.text.toString())
    }

    @Test
    fun suggestionsDoNothingWhileSending() {
        show(sending = true)
        compose.onNodeWithText("总结要点").performClick()
        assertEquals(emptyList<String>(), sent)
    }

    @Test
    fun stopKeyWhileBusy() {
        val reply =
            AssistantReplies.view(listOf(UserItem("u1", "问")), busy = true, waitingFor = null)
        show(reply = reply)
        compose.onAllNodes(sendKey).assertCountEquals(0)
        compose.onNode(hasContentDescription("停止")).performClick()
        assertEquals(1, stopped)
    }

    @Test
    fun onlyTapsOutsideTheColumnDismiss() {
        show()
        compose.onNodeWithText("设置").performTouchInput { click(Offset(1f, 1f)) }
        assertEquals("点屏幕行不关", 0, dismissed)
        compose.onRoot().performTouchInput { click(Offset(centerX, 40f)) }
        assertEquals(1, dismissed)
    }

    private class CountingSuggestions(
        private val items: List<String>,
        private val reads: IntArray,
    ) : java.util.AbstractList<String>() {
        override val size: Int
            get() = items.size

        override fun get(index: Int): String = items[index]

        override fun isEmpty(): Boolean {
            reads[0]++
            return items.isEmpty()
        }
    }

    @Test
    fun streamingTheAnswerSkipsTheSuggestionRow() {
        val reads = IntArray(1)
        var answer by mutableStateOf("答")
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                AssistantScreen(
                    screen = ScreenChip("设置", null, removed = false),
                    reply =
                        AssistantReplies.view(
                            listOf(UserItem("u1", "问"), AnswerItem("a1", answer, streaming = true)),
                            busy = true,
                            waitingFor = null,
                        ),
                    draft = remember { TextFieldState() },
                    suggestions = CountingSuggestions(listOf("这页讲了什么", "总结要点"), reads),
                    sending = false,
                    problem = null,
                    visible = true,
                    onSend = {},
                    onToggleScreen = {},
                    onOpen = {},
                    onDismiss = {},
                )
            }
        }
        compose.waitForIdle()
        val before = reads[0]
        repeat(5) {
            answer += "字"
            compose.waitForIdle()
        }
        awaitMain {
            compose
                .onAllNodesWithText("答字字字字字", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        assertEquals("流式出字时建议行不重组", before, reads[0])
    }

    @Test
    fun idleDragThresholdFollowsDensityChanges() {
        var density by mutableStateOf(0.5f)
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalDensity provides Density(density)) {
                    AssistantScreen(
                        screen = ScreenChip("设置", null, removed = false),
                        reply = null,
                        draft = remember { TextFieldState() },
                        suggestions = emptyList(),
                        sending = false,
                        problem = null,
                        visible = true,
                        onSend = {},
                        onToggleScreen = {},
                        onOpen = { opened++ },
                        onDismiss = { dismissed++ },
                    )
                }
            }
        }
        compose.waitForIdle()
        density = 1f
        compose.waitForIdle()
        compose.onNodeWithText("设置").performTouchInput {
            swipe(center, center + Offset(0f, 70f), durationMillis = 300)
        }
        compose.waitForIdle()
        assertEquals(0, dismissed)
        compose.onNodeWithText("设置").performTouchInput {
            swipe(center, center + Offset(0f, 130f), durationMillis = 300)
        }
        compose.waitForIdle()
        assertEquals(1, dismissed)
    }

    @Test
    fun answerArrivingMidIdleDragReturnsTheColumn() {
        var reply by mutableStateOf<ReplyView?>(null)
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                AssistantScreen(
                    screen = ScreenChip("设置", null, removed = false),
                    reply = reply,
                    draft = remember { TextFieldState() },
                    suggestions = emptyList(),
                    sending = false,
                    problem = null,
                    visible = true,
                    onSend = {},
                    onToggleScreen = {},
                    onOpen = {},
                    onDismiss = {},
                )
            }
        }
        compose.waitForIdle()
        val send = compose.onNode(sendKey)
        val rest = send.getBoundsInRoot().top
        compose.onNodeWithText("设置").performTouchInput {
            down(center)
            moveBy(Offset(0f, 30f))
            moveBy(Offset(0f, 30f))
        }
        compose.waitForIdle()
        assertTrue("整列在跟手", send.getBoundsInRoot().top > rest)
        reply =
            AssistantReplies.view(
                listOf(UserItem("u1", "问"), AnswerItem("a1", "答", streaming = false)),
                busy = false,
                waitingFor = null,
            )
        compose.waitForIdle()
        assertEquals(rest.value, send.getBoundsInRoot().top.value, 0.5f)
    }

    @Test
    fun continueInZetaIsTheOnlyTextNodeAndOpens() {
        val reply =
            AssistantReplies.view(
                listOf(UserItem("u1", "问"), AnswerItem("a1", "答", streaming = false)),
                busy = false,
                waitingFor = null,
            )
        show(reply = reply)
        compose.onAllNodes(hasContentDescription("在 Zeta 中继续")).assertCountEquals(1)
        compose.onNodeWithText("在 Zeta 中继续").performClick()
        assertEquals(1, opened)
    }

    private class FakeSpeechEngine : SpeechEngine {
        override val state = MutableStateFlow(SpeechState())
        var onError: ((SpeechInputError) -> Unit)? = null

        override fun start(
            autoEnd: Boolean,
            onResult: (String) -> Unit,
            onError: (SpeechInputError) -> Unit,
        ) {
            state.value = SpeechState(SpeechPhase.Listening)
            this.onError = {
                state.value = SpeechState()
                onError(it)
            }
        }

        override fun finish() {
            state.value = state.value.copy(phase = SpeechPhase.Finishing)
        }

        override fun cancel() {
            state.value = SpeechState()
        }
    }

    @Test
    fun talkProblemChipAnimatesAndHasCloseButton() {
        val engine = FakeSpeechEngine()
        val talk = Talk(engine)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) { TalkProblemChip(talk.problem, talk) }
        }
        compose.waitForIdle()
        compose.onAllNodesWithText("连不上语音识别服务").assertCountEquals(0)

        compose.runOnUiThread {
            talk.tap()
            engine.onError?.invoke(SpeechInputError(SpeechInputError.CLOUD, "连不上语音识别服务"))
        }
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(500)
        compose.waitForIdle()
        compose.onNodeWithText("连不上语音识别服务").assertExists()
        compose.onNodeWithText(Strings.voiceOpenSettings()).assertExists()
        compose.onNodeWithContentDescription(Strings.commonClose()).performClick()
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(500)
        compose.waitForIdle()
        assertNull(talk.problem)
        compose.onAllNodesWithText("连不上语音识别服务").assertCountEquals(0)
    }

    @Test
    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    fun voiceEntrySupportsMultipleLinesWithoutOverflowing() {
        val engine = FakeSpeechEngine()
        val talk = Talk(engine)
        val longText = "这是一段比较长的实时语音听写文本，用来确认胶囊在两行或三行换行时能正常撑高并使用固定圆角而不是变形"
        engine.state.value = SpeechState(SpeechPhase.Listening, longText)
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Box(Modifier.width(300.dp)) { VoiceEntry(talk, onKeyboard = {}) }
            }
        }
        compose.waitForIdle()
        val textBounds = compose.onNodeWithText(longText).getBoundsInRoot()
        assertTrue("多行听写文本应撑高超过单行", textBounds.height > 28.dp)
    }

    @Test
    fun longCompletedAnswerVirtualizesAndLongQuestionCollapses() {
        val longQuestion = (1..12).joinToString("\n") { "第 $it 行提问内容" }
        val longAnswer = (1..20).joinToString("\n\n") { "### 小节 $it\n\n长答第 $it 段正文内容。" }
        val reply =
            AssistantReplies.view(
                listOf(
                    UserItem("u-long", longQuestion),
                    AnswerItem("a-long", longAnswer, streaming = false),
                ),
                busy = false,
                waitingFor = null,
            )
        show(reply = reply)
        // 未滚动前末尾段落尚未进入组合树，证明超长回答已虚拟化渲染
        compose.onNodeWithText("长答第 20 段", substring = true).assertDoesNotExist()
        compose.onNodeWithText(Strings.chatExpand()).assertExists().performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.chatCollapse()).assertExists()
        compose.onNodeWithText("第 12 行提问内容", substring = true).assertExists()

        // 收起长提问后通过 LazyColumn 滚动依次定位首段与末段，验证长回答已虚拟化渲染。
        compose.onNodeWithText(Strings.chatCollapse()).performClick()
        compose.waitForIdle()
        val listNode = compose.onNode(hasScrollToIndexAction())
        awaitMain(5_000) {
            listNode.performScrollToIndex(1)
            compose.waitForIdle()
            compose
                .onAllNodesWithText("长答第 1 段", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        listNode.performScrollToNode(hasText("长答第 20 段", substring = true))
        compose.waitForIdle()
        compose.onNodeWithText("长答第 20 段", substring = true).assertExists()
        compose.onNodeWithText("在 Zeta 中继续").assertExists()
    }

    @Test
    fun busyToIdleScrollsAppendedStatusAndActionBarIntoView() {
        val tallAnswer = (1..24).joinToString("\n\n") { "第 $it 段流式回复正文内容，用于撑满整个浮窗视口。" }
        var replyState by
            mutableStateOf<ReplyView?>(
                AssistantReplies.view(
                    listOf(
                        UserItem("u-1", "请总结当前页面"),
                        AnswerItem("a-1", tallAnswer, streaming = true),
                    ),
                    busy = true,
                    waitingFor = null,
                ),
            )
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                AssistantScreen(
                    screen = ScreenChip("设置", null, removed = false),
                    reply = replyState,
                    draft = TextFieldState(),
                    suggestions = emptyList(),
                    sending = false,
                    problem = null,
                    visible = true,
                    onSend = {},
                    onToggleScreen = {},
                    onOpen = {},
                    onDismiss = {},
                    onStop = {},
                )
            }
        }
        awaitMain(5_000) {
            compose.waitForIdle()
            compose
                .onAllNodesWithText("第 24 段流式回复正文内容", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }

        // busy 转假并追加末尾状态行（waitingFor）与复制操作栏：收尾窗口应继续将其滚入视口
        replyState =
            AssistantReplies.view(
                listOf(
                    UserItem("u-1", "请总结当前页面"),
                    AnswerItem("a-1", tallAnswer, streaming = false),
                ),
                busy = false,
                waitingFor = "需要批准执行命令",
            )
        awaitMain(5_000) {
            compose.waitForIdle()
            compose
                .onAllNodesWithText("需要批准执行命令", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        compose.onNodeWithText("需要批准执行命令", substring = true).assertIsDisplayed()
        compose.onNodeWithContentDescription(Strings.commonCopy()).assertIsDisplayed()

        // 新一问直接以 !busy + 错误提示收尾时，也应恢复跟底并把错误行滚入视口
        replyState =
            AssistantReplies.view(
                listOf(
                    UserItem("u-1", "请总结当前页面"),
                    AnswerItem("a-1", tallAnswer, streaming = false),
                    UserItem("u-2", "再查一下"),
                    NoticeItem("e-2", "网络瞬断，请重试", error = true),
                ),
                busy = false,
                waitingFor = null,
            )
        awaitMain(5_000) {
            compose.waitForIdle()
            compose
                .onAllNodesWithText("网络瞬断，请重试", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        compose.onNodeWithText("网络瞬断，请重试", substring = true).assertIsDisplayed()
    }

    @Test
    fun autoFocusRunsAfterEntryMotionWithout850msBlindWait() {
        var keyboardShows = 0
        val fakeKeyboard =
            object : SoftwareKeyboardController {
                override fun show() {
                    keyboardShows++
                }

                override fun hide() = Unit
            }
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalSoftwareKeyboardController provides fakeKeyboard) {
                    AssistantScreen(
                        screen = ScreenChip("设置", null, removed = false),
                        reply = null,
                        draft = remember { TextFieldState() },
                        suggestions = emptyList(),
                        sending = false,
                        problem = null,
                        visible = true,
                        onSend = {},
                        onToggleScreen = {},
                        onOpen = {},
                        onDismiss = {},
                        autoFocus = true,
                    )
                }
            }
        }
        compose.mainClock.advanceTimeBy(350)
        compose.waitForIdle()
        assertEquals("去掉 850ms 空等墙后，进场 350ms 内即应聚焦拉起输入法", 1, keyboardShows)
    }

    @Test
    fun autoFocusIsSuppressedWhenTalkIsActiveOrPressing() {
        val engine = FakeSpeechEngine()
        val talk = Talk(engine)
        var keyboardShows = 0
        val fakeKeyboard =
            object : SoftwareKeyboardController {
                override fun show() {
                    keyboardShows++
                }

                override fun hide() = Unit
            }
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalSoftwareKeyboardController provides fakeKeyboard) {
                    AssistantScreen(
                        screen = ScreenChip("设置", null, removed = false),
                        reply = null,
                        draft = remember { TextFieldState() },
                        suggestions = emptyList(),
                        sending = false,
                        problem = null,
                        visible = true,
                        onSend = {},
                        onToggleScreen = {},
                        onOpen = {},
                        onDismiss = {},
                        autoFocus = true,
                        talk = talk,
                    )
                }
            }
        }
        compose.runOnUiThread { talk.hold() }
        compose.mainClock.advanceTimeBy(1_000)
        compose.waitForIdle()
        assertEquals("语音按住期间 AutoFocus 不得弹起输入法顶走按钮", 0, keyboardShows)

        compose.runOnUiThread { talk.cancel() }
        compose.mainClock.advanceTimeBy(500)
        compose.waitForIdle()
        assertEquals("语音结束后也不得补弹输入法", 0, keyboardShows)
    }

    @Test
    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    fun darkThemeB2SolidPanelAndExpandedTouchTargetsRenderCleanly() {
        val engine = FakeSpeechEngine()
        val talk = Talk(engine)
        val draft = TextFieldState("你好")
        val reply =
            AssistantReplies.view(
                listOf(
                    UserItem("u-dark", "深色模式验证"),
                    AnswerItem("a-dark", "纯实色底板已就绪。", streaming = false),
                ),
                busy = false,
                waitingFor = null,
            )
        compose.setContent {
            ZetaTheme(darkTheme = true) {
                AssistantScreen(
                    screen = ScreenChip("设置", thumbnail = null, removed = false),
                    reply = reply,
                    draft = draft,
                    suggestions = listOf("总结屏幕"),
                    sending = false,
                    problem = null,
                    visible = true,
                    onSend = {},
                    onToggleScreen = {},
                    onOpen = {},
                    onDismiss = {},
                    bottomCornerRadius = 72f,
                    talk = talk,
                )
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText("深色模式验证").assertIsDisplayed()
        compose.onNodeWithText("纯实色底板已就绪。").assertIsDisplayed()
        val sendBounds =
            compose.onNodeWithContentDescription(Strings.assistantSend()).getBoundsInRoot()
        assertEquals("发送键统一收敛到 36dp（ZetaControlSize.Md）", 36f, sendBounds.width.value, 0.5f)
        assertEquals("发送键统一收敛到 36dp（ZetaControlSize.Md）", 36f, sendBounds.height.value, 0.5f)

        compose.runOnUiThread { draft.clearText() }
        compose.waitForIdle()
        val talkBounds =
            compose
                .onNodeWithContentDescription(Strings.composerStartVoiceInput())
                .getBoundsInRoot()
        assertEquals("语音键统一收敛到 36dp（ZetaControlSize.Md）", 36f, talkBounds.width.value, 0.5f)
        assertEquals("语音键统一收敛到 36dp（ZetaControlSize.Md）", 36f, talkBounds.height.value, 0.5f)
    }
}
