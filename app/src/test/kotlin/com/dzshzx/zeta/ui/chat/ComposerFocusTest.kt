package com.dzshzx.zeta.ui.chat

import android.view.View
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.assertIsNotFocused
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.unit.dp
import androidx.core.graphics.Insets
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * 软键盘收起时 [Composer] 自动清除输入框焦点（消除静止阅读态光标 2 fps 闪烁）；发送消息时不主动清焦点，避免打断连续输入排队消息。借截图测试的 Robolectric
 * 环境，不出图。
 */
class ComposerFocusTest : ShotTest() {
    private fun dispatchIme(visible: Boolean) {
        val keyboardPx = if (visible) with(compose.density) { 320.dp.roundToPx() } else 0
        compose.runOnUiThread {
            val content = compose.activity.findViewById<View>(android.R.id.content)
            val insets =
                WindowInsetsCompat.Builder()
                    .setInsets(WindowInsetsCompat.Type.ime(), Insets.of(0, 0, 0, keyboardPx))
                    .setVisible(WindowInsetsCompat.Type.ime(), visible)
                    .build()
            ViewCompat.dispatchApplyWindowInsets(content, insets)
        }
        compose.waitForIdle()
    }

    private fun showComposer(
        state: TextFieldState = TextFieldState(),
        focus: FocusRequester = FocusRequester(),
        sent: MutableList<String> = mutableListOf(),
        extraField: Boolean = false,
    ) {
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Column {
                    if (extraField) {
                        val other = remember { TextFieldState() }
                        BasicTextField(state = other, modifier = Modifier.testTag(OTHER_FIELD))
                    }
                    Composer(
                        state = state,
                        busy = false,
                        enabled = true,
                        attachments = emptyList(),
                        files = emptyList(),
                        commands = emptyList(),
                        onPickImages = {},
                        onTakePhoto = {},
                        onPickFiles = {},
                        onPickFolder = null,
                        onEnterPath = {},
                        onOpenPrompts = {},
                        onRemoveAttachment = {},
                        onRemoveFile = {},
                        onSlashTyped = {},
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

        // 外接键盘等场景下软键盘一直不可见，收到一次 ime=false 的 insets 分发也不误清焦点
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

    private companion object {
        const val OTHER_FIELD = "other_field"
    }
}
