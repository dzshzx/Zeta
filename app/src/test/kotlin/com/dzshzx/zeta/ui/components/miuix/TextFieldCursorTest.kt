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

    @Test
    fun cursorStaysWhenCallerUppercasesTypedText() {
        showField("AB") { it.uppercase() }
        field().performTextInputSelection(TextRange(1))
        field().performTextInput("x")
        field().performTextInput("y")
        assertEquals("AXYB", text)
    }

    @Test
    fun cursorStaysWhenCallerDropsTypedText() {
        showField("19") { value -> value.filter(Char::isDigit) }
        field().performTextInputSelection(TextRange(1))
        field().performTextInput("a")
        field().performTextInput("0")
        assertEquals("109", text)
    }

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

    @Test
    fun dialogRejectingCallerStillReverts() {
        showDialogField("19", title = "大小") { it.filter(Char::isDigit) }
        field().assertIsFocused()
        field().performTextInputSelection(TextRange(1))
        field().performTextInput("a")
        field().performTextInput("0")
        assertEquals("109", text)
    }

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
