package com.dzshzx.zeta.assistant

import android.app.Application
import android.content.ComponentName
import androidx.activity.ComponentActivity
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.click
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipe
import androidx.compose.ui.unit.Density
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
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

/** 浮窗的交互：提交先清空草稿、建议问题直接发、发送键和停止键、点哪里关浮窗、「在 Zeta 中继续」唯一。 */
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
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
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

    /** 建议列表：每次组合都是新的一份（和调用方一样），记下建议行读了它几次。 */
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
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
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
        // 流式的字在后台线程解析，解析完才画上，主线程空闲不等于已经画上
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
            // ZetaTheme 自己按界面缩放提供密度，测试的密度要放在它里面
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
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
        // 密度换成 1 以后下拉关闭要拖 96dp = 96 像素；拖 70 像素不够（按旧密度 0.5 算的 48 像素就够了）
        density = 1f
        compose.waitForIdle()
        compose.onNodeWithText("设置").performTouchInput {
            swipe(center, center + Offset(0f, 70f), durationMillis = 300)
        }
        compose.waitForIdle()
        assertEquals(0, dismissed)
        // 再多拖一些，过了 96 像素就关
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
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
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
        // 回答出来后屏幕标签会收起，量位置用一直都在的发送键
        val send = compose.onNode(sendKey)
        val rest = send.getBoundsInRoot().top
        compose.onNodeWithText("设置").performTouchInput {
            down(center)
            moveBy(Offset(0f, 30f))
            moveBy(Offset(0f, 30f))
        }
        compose.waitForIdle()
        assertTrue("整列在跟手", send.getBoundsInRoot().top > rest)
        // 手指还按着时回答来了：唤起态的拖动识别器被移走，协程取消时框架回调 onDragCancel，整列回到原位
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
}
