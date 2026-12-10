package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTextInputSelection
import androidx.compose.ui.text.TextRange
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * [TextField] 和 [TextInputDialog] 的光标：带着文字显示时在末尾，文字从外面改了也到末尾。借截图测试的 Robolectric 环境，不出图。
 * 「点清除后打完第一个字光标跳回开头」要真的输入法才出现，这里复现不了，见 [com.dzshzx.zeta.ui.MiuixGapsTest]。
 */
class TextFieldCursorTest : ComposeUiTest() {
    private var text by mutableStateOf("")

    private fun field() = compose.onNode(hasSetTextAction())

    private fun showField(initial: String, rewrite: (String) -> String = { it }) {
        text = initial
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                TextField(
                    value = text,
                    onValueChange = { text = rewrite(it) },
                    label = "目录",
                    singleLine = true,
                    showClearButton = true,
                )
            }
        }
    }

    private fun showDialogField(
        initial: String,
        title: String = "默认工作目录",
        rewrite: (String) -> String = { it },
    ) {
        text = initial
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                MiuixPage(
                    title = "设置",
                    dialogs = {
                        TextInputDialog(
                            show = true,
                            title = title,
                            value = text,
                            onValueChange = { text = rewrite(it) },
                            confirmText = "确定",
                            onConfirm = {},
                            onDismissRequest = {},
                        )
                    },
                ) {}
            }
        }
    }

    @Test
    fun typedTextGoesAfterInitialText() {
        showField("/workspace")
        field().performTextInput("/claude")
        assertEquals("/workspace/claude", text)
    }

    @Test
    fun cursorMovesToEndWhenTextChangesOutside() {
        showField("/home")
        field().performTextInput("/a")
        compose.runOnIdle { text = "/data/local" }
        field().performTextInput("/b")
        assertEquals("/data/local/b", text)
    }

    @Test
    fun dialogOpensFocusedWithCursorAtEnd() {
        showDialogField("/workspace")
        field().assertIsFocused()
        field().performTextInput("/claude")
        assertEquals("/workspace/claude", text)
    }

    /** 调用方改写刚打的字时光标留在原处：在中间接着打的字按顺序排，不跑到末尾。 */
    @Test
    fun cursorStaysWhenCallerUppercasesTypedText() {
        showField("AB") { it.uppercase() }
        field().performTextInputSelection(TextRange(1))
        field().performTextInput("x")
        field().performTextInput("y")
        assertEquals("AXYB", text)
    }

    /** 调用方滤掉刚打的字（文字没变）时光标也留在原处。 */
    @Test
    fun cursorStaysWhenCallerDropsTypedText() {
        showField("19") { value -> value.filter(Char::isDigit) }
        field().performTextInputSelection(TextRange(1))
        field().performTextInput("a")
        field().performTextInput("0")
        assertEquals("109", text)
    }

    /** 弹窗内关闭自动推进帧并逐字快速注入时，不因 Miuix DialogLayout 跨帧延迟误回滚而丢字或乱序。 */
    @Test
    fun dialogRapidTypingKeepsAllCharactersInOrder() {
        compose.mainClock.autoAdvance = false
        try {
            showDialogField("")
            repeat(4) { compose.mainClock.advanceTimeByFrame() }
            field().assertIsFocused()
            val expected = "/tmp/zeta-rd-cwd"
            for (ch in expected) {
                field().performTextInput(ch.toString())
                compose.mainClock.advanceTimeByFrame()
            }
            repeat(4) { compose.mainClock.advanceTimeByFrame() }
            assertEquals(expected, text)
        } finally {
            compose.mainClock.autoAdvance = true
        }
    }

    /** 弹窗内调用方拒收输入时，跨过滞后帧后仍会把拒收前的文字与光标恢复，再输入有效字符位置正确。 */
    @Test
    fun dialogRejectingCallerStillReverts() {
        showDialogField("19", title = "大小") { it.filter(Char::isDigit) }
        field().assertIsFocused()
        field().performTextInputSelection(TextRange(1))
        field().performTextInput("a")
        field().performTextInput("0")
        assertEquals("109", text)
    }

    /** 弹窗内调用方改写文字且连续快速输入时，不丢后续字符也不把光标跳到末尾。 */
    @Test
    fun dialogRapidTypingWithRewriteKeepsCursorAndOrder() {
        compose.mainClock.autoAdvance = false
        try {
            showDialogField("XY") { it.uppercase() }
            repeat(4) { compose.mainClock.advanceTimeByFrame() }
            field().assertIsFocused()
            field().performTextInputSelection(TextRange(1))
            compose.mainClock.advanceTimeByFrame()
            for (ch in "abc") {
                field().performTextInput(ch.toString())
                compose.mainClock.advanceTimeByFrame()
            }
            repeat(4) { compose.mainClock.advanceTimeByFrame() }
            assertEquals("XABCY", text)
        } finally {
            compose.mainClock.autoAdvance = true
        }
    }

    /** 弹窗内两帧滞后窗口里先输入被拒收字符再紧接输入有效字符时，光标仍按原后缀位置对齐。 */
    @Test
    fun dialogRejectedCharFollowedImmediatelyByValidCharKeepsCursor() {
        compose.mainClock.autoAdvance = false
        try {
            showDialogField("19", title = "大小") { it.filter(Char::isDigit) }
            repeat(4) { compose.mainClock.advanceTimeByFrame() }
            field().assertIsFocused()
            field().performTextInputSelection(TextRange(1))
            compose.mainClock.advanceTimeByFrame()
            field().performTextInput("a")
            compose.mainClock.advanceTimeByFrame()
            field().performTextInput("0")
            repeat(4) { compose.mainClock.advanceTimeByFrame() }
            field().performTextInput("5")
            repeat(4) { compose.mainClock.advanceTimeByFrame() }
            assertEquals("1059", text)
        } finally {
            compose.mainClock.autoAdvance = true
        }
    }
}
