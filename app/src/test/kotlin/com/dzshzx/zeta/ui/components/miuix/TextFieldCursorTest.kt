package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.text.input.InputTransformation
import androidx.compose.foundation.text.input.TextFieldLineLimits
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTextInputSelection
import androidx.compose.ui.test.performTextReplacement
import androidx.compose.ui.text.TextRange
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Test

class TextFieldCursorTest : ComposeUiTest() {
    private var text by mutableStateOf("")

    private fun field() = compose.onNode(hasSetTextAction())

    private fun showField(
        initial: String,
        inputTransformation: InputTransformation? = null,
        rewrite: (String) -> String = { it },
    ) {
        text = initial
        compose.setContent {
            ZetaTheme {
                TextField(
                    value = text,
                    onValueChange = { text = rewrite(it) },
                    label = "目录",
                    singleLine = true,
                    showClearButton = true,
                    inputTransformation = inputTransformation,
                )
            }
        }
    }

    private fun showDialogField(
        initial: String,
        title: String = "默认工作目录",
        inputTransformation: InputTransformation? = null,
        rewrite: (String) -> String = { it },
    ) {
        text = initial
        compose.setContent {
            ZetaTheme {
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
                            inputTransformation = inputTransformation,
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
    fun stateFieldDigitsTransformationDropsInvalidCharSynchronously() {
        val state = TextFieldState("19")
        compose.setContent {
            ZetaTheme {
                TextField(
                    state = state,
                    label = "数字",
                    showClearButton = true,
                    inputTransformation = DigitsOnly,
                    lineLimits = TextFieldLineLimits.SingleLine,
                )
            }
        }
        field().performTextInputSelection(TextRange(1))
        field().performTextInput("a")
        field().performTextInput("0")
        assertEquals("109", state.text.toString())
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
    fun stateDialogRapidTypingWithUppercaseKeepsCursorAndOrder() {
        compose.mainClock.autoAdvance = false
        try {
            val state = TextFieldState("XY")
            compose.setContent {
                ZetaTheme {
                    MiuixPage(
                        title = "设置",
                        dialogs = {
                            TextInputDialog(
                                show = true,
                                title = "大写",
                                state = state,
                                confirmText = "确定",
                                onConfirm = {},
                                onDismissRequest = {},
                                inputTransformation = Uppercase,
                            )
                        },
                    ) {}
                }
            }
            repeat(4) { compose.mainClock.advanceTimeByFrame() }
            field().assertIsFocused()
            field().performTextInputSelection(TextRange(1))
            compose.mainClock.advanceTimeByFrame()
            for (ch in "abc") {
                field().performTextInput(ch.toString())
                compose.mainClock.advanceTimeByFrame()
            }
            assertEquals("XABCY", state.text.toString())
        } finally {
            compose.mainClock.autoAdvance = true
        }
    }

    @Test
    fun stateDialogRejectedCharFollowedImmediatelyByValidCharKeepsCursor() {
        compose.mainClock.autoAdvance = false
        try {
            val state = TextFieldState("19")
            compose.setContent {
                ZetaTheme {
                    MiuixPage(
                        title = "设置",
                        dialogs = {
                            TextInputDialog(
                                show = true,
                                title = "大小",
                                state = state,
                                confirmText = "确定",
                                onConfirm = {},
                                onDismissRequest = {},
                                inputTransformation = DigitsOnly,
                            )
                        },
                    ) {}
                }
            }
            repeat(4) { compose.mainClock.advanceTimeByFrame() }
            field().assertIsFocused()
            field().performTextInputSelection(TextRange(1))
            compose.mainClock.advanceTimeByFrame()
            field().performTextInput("a")
            compose.mainClock.advanceTimeByFrame()
            field().performTextInput("0")
            compose.mainClock.advanceTimeByFrame()
            field().performTextInput("5")
            assertEquals("1059", state.text.toString())
        } finally {
            compose.mainClock.autoAdvance = true
        }
    }

    @Test
    fun maxLengthTransformationClipsSynchronously() {
        showField("ab", inputTransformation = maxLengthTransformation(4))
        field().performTextInput("cdef")
        assertEquals("abcd", text)
    }

    @Test
    fun trimTransformationDropsTrailingSpaceSynchronously() {
        showDialogField("ok", inputTransformation = TrimInputTransformation)
        field().performTextInput(" ")
        field().performTextInput("1")
        assertEquals("ok1", text)
    }

    @Test
    fun sameFrameRoundTripEmitsReturnAndAllowsSubsequentExternalReset() {
        compose.mainClock.autoAdvance = false
        try {
            showField("ab")
            repeat(2) { compose.mainClock.advanceTimeByFrame() }

            // 同帧两次编辑 ab -> a -> ab：第二笔必须照常回调，且队列随后清空不阻塞外部回写 a
            field().performTextReplacement("a")
            assertEquals("a", text)
            field().performTextInput("b")
            assertEquals("ab", text)

            repeat(3) { compose.mainClock.advanceTimeByFrame() }
            Snapshot.withMutableSnapshot { text = "a" }
            repeat(3) { compose.mainClock.advanceTimeByFrame() }

            field().performTextInput("x")
            assertEquals("ax", text)
        } finally {
            compose.mainClock.autoAdvance = true
        }
    }

    private companion object {
        val DigitsOnly = InputTransformation {
            if (!asCharSequence().all(Char::isDigit)) revertAllChanges()
        }
        val Uppercase = InputTransformation {
            val sel = selection
            val s = asCharSequence().toString()
            val upper = s.uppercase()
            if (upper != s) {
                replace(0, length, upper)
                selection = TextRange(sel.start.coerceIn(0, length), sel.end.coerceIn(0, length))
            }
        }
    }
}
