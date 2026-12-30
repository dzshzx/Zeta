package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.assertIsNotFocused
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.unit.dp
import androidx.core.graphics.Insets
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvidePageOcclusion
import com.dzshzx.zeta.ui.components.emptyStableList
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
    ) {
        compose.setContent {
            ZetaTheme {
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
                    onSend = {},
                    onStop = {},
                    focus = focus,
                )
            }
        }
        compose.waitForIdle()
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
}
