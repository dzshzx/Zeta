package com.dzshzx.zeta.ui.chat

import android.content.res.Configuration
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.assertIsNotFocused
import androidx.compose.ui.test.click
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.core.graphics.Insets
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvidePageOcclusion
import com.dzshzx.zeta.ui.components.ZetaControlSize
import com.dzshzx.zeta.ui.components.emptyStableList
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class ComposerFocusTest : ComposeUiTest() {
    private fun dispatchIme(visible: Boolean, settleDebounce: Boolean = !visible) {
        val keyboardPx = if (visible) with(compose.density) { 320.dp.roundToPx() } else 0
        dispatchWindowInsets(ime = Insets.of(0, 0, 0, keyboardPx), imeVisible = visible)
        if (settleDebounce) {
            compose.mainClock.advanceTimeBy(100L)
            compose.waitForIdle()
        }
    }

    private fun showComposer(
        state: TextFieldState = TextFieldState(),
        focus: FocusRequester = FocusRequester(),
        sent: MutableList<String> = mutableListOf(),
        extraField: Boolean = false,
    ) {
        compose.setContent {
            ZetaTheme {
                Column {
                    if (extraField) {
                        val other = remember { TextFieldState() }
                        BasicTextField(state = other, modifier = Modifier.testTag(OTHER_FIELD))
                    }
                    Composer(
                        state = state,
                        busy = false,
                        enabled = true,
                        attachments = emptyStableList(),
                        files = emptyStableList(),
                        onPickMedia = {},
                        onTakePhoto = {},
                        onPickFiles = {},
                        onEnterPath = {},
                        onOpenPrompts = {},
                        onRemoveAttachment = {},
                        onRemoveFile = {},
                        onSend = { sent.add(it) },
                        onStop = {},
                        focus = focus,
                    )
                }
            }
        }
        compose.waitForIdle()
    }

    @Test
    fun hidingImeClearsComposerFocus() {
        val focus = FocusRequester()
        showComposer(focus = focus)

        compose.runOnIdle { focus.requestFocus() }
        compose.waitForIdle()
        compose.onNode(hasSetTextAction()).assertIsFocused()

        dispatchIme(visible = true)
        compose.onNode(hasSetTextAction()).assertIsFocused()

        dispatchIme(visible = false)
        compose.onNode(hasSetTextAction()).assertIsNotFocused()
    }

    @Test
    fun transientImeHidePulseShorterThanDebounceKeepsComposerFocus() {
        val focus = FocusRequester()
        showComposer(focus = focus)

        compose.runOnIdle { focus.requestFocus() }
        compose.waitForIdle()
        dispatchIme(visible = true)
        compose.onNode(hasSetTextAction()).assertIsFocused()

        // 模拟交互控盘 finish(true) onEnd 偶发的短于防抖窗口的瞬态 false 脉冲：焦点不得被误清
        dispatchIme(visible = false, settleDebounce = false)
        compose.mainClock.advanceTimeBy(32L)
        compose.waitForIdle()
        dispatchIme(visible = true)
        compose.mainClock.advanceTimeBy(100L)
        compose.waitForIdle()
        compose.onNode(hasSetTextAction()).assertIsFocused()

        // 真实收起超过防抖窗口后恢复正常清焦点
        dispatchIme(visible = false)
        compose.onNode(hasSetTextAction()).assertIsNotFocused()
    }

    @Test
    fun sendingMessageKeepsComposerFocus() {
        val state = TextFieldState()
        val focus = FocusRequester()
        val sent = mutableListOf<String>()
        showComposer(state = state, focus = focus, sent = sent)

        dispatchIme(visible = true)
        compose.onNode(hasSetTextAction()).performTextInput("连续输入第一条")
        compose.waitForIdle()
        compose.onNode(hasSetTextAction()).assertIsFocused()

        compose.onNodeWithContentDescription(Strings.composerSend()).performClick()
        compose.waitForIdle()

        assertEquals(listOf("连续输入第一条"), sent)
        compose.onNode(hasSetTextAction()).assertIsFocused()
    }

    @Test
    fun focusStaysWhenImeWasNeverShown() {
        val focus = FocusRequester()
        showComposer(focus = focus)

        compose.runOnIdle { focus.requestFocus() }
        compose.waitForIdle()
        compose.onNode(hasSetTextAction()).assertIsFocused()

        dispatchIme(visible = false)
        compose.onNode(hasSetTextAction()).assertIsFocused()
    }

    @Test
    fun hidingImeDoesNotClearOtherFieldFocus() {
        showComposer(extraField = true)

        compose.onNodeWithTag(OTHER_FIELD).performClick()
        compose.waitForIdle()
        compose.onNodeWithTag(OTHER_FIELD).assertIsFocused()

        dispatchIme(visible = true)
        compose.onNodeWithTag(OTHER_FIELD).assertIsFocused()

        dispatchIme(visible = false)
        compose.onNodeWithTag(OTHER_FIELD).assertIsFocused()
    }

    @Test
    fun transientImeHideDuringRotationKeepsComposerFocus() {
        val focus = FocusRequester()
        var landscape by mutableStateOf(false)
        compose.setContent {
            val baseConfig = LocalConfiguration.current
            val effectiveConfig =
                remember(baseConfig, landscape) {
                    Configuration(baseConfig).apply {
                        if (landscape) {
                            orientation = Configuration.ORIENTATION_LANDSCAPE
                            screenWidthDp = 817
                            screenHeightDp = 375
                        }
                    }
                }
            CompositionLocalProvider(LocalConfiguration provides effectiveConfig) {
                ZetaTheme {
                    Composer(
                        state = remember { TextFieldState() },
                        busy = false,
                        enabled = true,
                        attachments = emptyStableList(),
                        files = emptyStableList(),
                        onPickMedia = {},
                        onTakePhoto = {},
                        onPickFiles = {},
                        onEnterPath = {},
                        onOpenPrompts = {},
                        onRemoveAttachment = {},
                        onRemoveFile = {},
                        onSend = {},
                        onStop = {},
                        focus = focus,
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.runOnIdle { focus.requestFocus() }
        compose.waitForIdle()
        dispatchIme(visible = true)
        compose.onNode(hasSetTextAction()).assertIsFocused()

        // 旋转屏幕同时系统瞬时收起 IME：不应清空输入框焦点（P2-05）
        compose.runOnIdle { landscape = true }
        compose.waitForIdle()
        dispatchIme(visible = false)
        compose.onNode(hasSetTextAction()).assertIsFocused()

        // 旋转后键盘重新显形，再由用户主动收起时恢复正常清焦点
        dispatchIme(visible = true)
        compose.onNode(hasSetTextAction()).assertIsFocused()
        dispatchIme(visible = false)
        compose.onNode(hasSetTextAction()).assertIsNotFocused()
    }

    @Test
    fun hidingImeWhileOccludedKeepsComposerFocus() {
        val focus = FocusRequester()
        var occluded by mutableStateOf(false)
        compose.setContent {
            ZetaTheme {
                ProvidePageOcclusion(occluded = occluded) {
                    Composer(
                        state = remember { TextFieldState() },
                        busy = false,
                        enabled = true,
                        attachments = emptyStableList(),
                        files = emptyStableList(),
                        onPickMedia = {},
                        onTakePhoto = {},
                        onPickFiles = {},
                        onEnterPath = {},
                        onOpenPrompts = {},
                        onRemoveAttachment = {},
                        onRemoveFile = {},
                        onSend = {},
                        onStop = {},
                        focus = focus,
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.runOnIdle { focus.requestFocus() }
        compose.waitForIdle()
        dispatchIme(visible = true)
        compose.onNode(hasSetTextAction()).assertIsFocused()

        compose.runOnIdle { occluded = true }
        compose.waitForIdle()
        dispatchIme(visible = false)
        compose.onAllNodes(hasSetTextAction()).assertCountEquals(0)
        compose.onNode(hasSetTextAction(), useUnmergedTree = true).assertIsFocused()
    }

    @Test
    fun defaultComposerFieldIsTouchHeightAndTopEdgeTapFocusesInput() {
        showComposer()

        val field = compose.onNode(hasSetTextAction())
        val bounds = field.getBoundsInRoot()
        assertTrue(
            "默认输入区热区高度应 >= ZetaControlSize.Touch (44dp)，实际 ${bounds.height}",
            bounds.height >= ZetaControlSize.Touch,
        )
        // 点在输入框最顶缘内侧（过去落入 padding 死区），必须直接命中 BasicTextField 获焦
        field.performTouchInput { click(androidx.compose.ui.geometry.Offset(centerX, 2f)) }
        compose.waitForIdle()
        field.assertIsFocused()
    }

    private companion object {
        const val OTHER_FIELD = "other_field"
    }
}
