package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.ImageBitmapConfig
import androidx.compose.ui.graphics.colorspace.ColorSpace
import androidx.compose.ui.graphics.colorspace.ColorSpaces
import com.dzshzx.zeta.core.Attachment
import com.dzshzx.zeta.core.FileUpload
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** 下一句建议纯状态判定与门控 JVM 单测（无设备、无 Robolectric 依赖）。 */
class NextSuggestionUnitTest {
    private fun fakeBitmap(): ImageBitmap =
        object : ImageBitmap {
            override val width: Int = 1
            override val height: Int = 1
            override val config: ImageBitmapConfig = ImageBitmapConfig.Argb8888
            override val colorSpace: ColorSpace = ColorSpaces.Srgb
            override val hasAlpha: Boolean = true

            override fun readPixels(
                buffer: IntArray,
                startX: Int,
                startY: Int,
                width: Int,
                height: Int,
                bufferOffset: Int,
                stride: Int,
            ) = Unit

            override fun prepareToDraw() = Unit
        }

    private fun fakeAttachment(): Attachment =
        Attachment(id = "a1", preview = fakeBitmap(), mediaType = "image/png", base64 = "AA==")

    private fun fakeFile(): FileUpload =
        FileUpload(id = "f1", name = "demo.txt").apply { path = "/tmp/demo.txt" }

    @Test
    fun activeNextSuggestionRequiresAllEmptyIdleOnlineGates() {
        assertEquals(
            "补齐单元测试",
            activeNextSuggestion(
                suggestion = "  补齐单元测试  ",
                text = "",
                busy = false,
                enabled = true,
                sendEnabled = true,
                offlineHint = null,
                attachments = emptyList(),
                files = emptyList(),
                hasPendingPrompt = false,
            ),
        )
        assertNull(
            activeNextSuggestion(
                suggestion = null,
                text = "",
                busy = false,
                enabled = true,
                sendEnabled = true,
                offlineHint = null,
                attachments = emptyList(),
                files = emptyList(),
            ),
        )
        assertNull(
            activeNextSuggestion(
                suggestion = "   ",
                text = "",
                busy = false,
                enabled = true,
                sendEnabled = true,
                offlineHint = null,
                attachments = emptyList(),
                files = emptyList(),
            ),
        )
        assertNull(
            activeNextSuggestion(
                suggestion = "继续",
                text = " ",
                busy = false,
                enabled = true,
                sendEnabled = true,
                offlineHint = null,
                attachments = emptyList(),
                files = emptyList(),
            ),
        )
        assertNull(
            activeNextSuggestion(
                suggestion = "继续",
                text = "",
                busy = true,
                enabled = true,
                sendEnabled = true,
                offlineHint = null,
                attachments = emptyList(),
                files = emptyList(),
            ),
        )
        assertNull(
            activeNextSuggestion(
                suggestion = "继续",
                text = "",
                busy = false,
                enabled = false,
                sendEnabled = true,
                offlineHint = null,
                attachments = emptyList(),
                files = emptyList(),
            ),
        )
        assertNull(
            activeNextSuggestion(
                suggestion = "继续",
                text = "",
                busy = false,
                enabled = true,
                sendEnabled = false,
                offlineHint = null,
                attachments = emptyList(),
                files = emptyList(),
            ),
        )
        assertNull(
            activeNextSuggestion(
                suggestion = "继续",
                text = "",
                busy = false,
                enabled = true,
                sendEnabled = true,
                offlineHint = "已断开连接",
                attachments = emptyList(),
                files = emptyList(),
            ),
        )
        assertNull(
            activeNextSuggestion(
                suggestion = "继续",
                text = "",
                busy = false,
                enabled = true,
                sendEnabled = true,
                offlineHint = null,
                attachments = listOf(fakeAttachment()),
                files = emptyList(),
            ),
        )
        assertNull(
            activeNextSuggestion(
                suggestion = "继续",
                text = "",
                busy = false,
                enabled = true,
                sendEnabled = true,
                offlineHint = null,
                attachments = emptyList(),
                files = listOf(fakeFile()),
            ),
        )
        assertNull(
            activeNextSuggestion(
                suggestion = "继续",
                text = "",
                busy = false,
                enabled = true,
                sendEnabled = true,
                offlineHint = null,
                attachments = emptyList(),
                files = emptyList(),
                hasPendingPrompt = true,
            ),
        )
    }

    @Test
    fun suggestionPlaceholderMaxLinesRespectsMaxHeightInLines() {
        assertEquals(3, suggestionPlaceholderMaxLines(6))
        assertEquals(3, suggestionPlaceholderMaxLines(3))
        assertEquals(2, suggestionPlaceholderMaxLines(2))
        assertEquals(1, suggestionPlaceholderMaxLines(1))
        assertEquals(1, suggestionPlaceholderMaxLines(0))
    }

    @Test
    fun resolveSendButtonModeCoversStopSendFillAndDisabled() {
        assertEquals(
            SendButtonMode.Stop,
            resolveSendButtonMode(busy = true, canSend = false, activeSuggestion = "继续"),
        )
        assertEquals(
            SendButtonMode.Send,
            resolveSendButtonMode(busy = true, canSend = true, activeSuggestion = null),
        )
        assertEquals(
            SendButtonMode.Send,
            resolveSendButtonMode(busy = false, canSend = true, activeSuggestion = "继续"),
        )
        assertEquals(
            SendButtonMode.FillSuggestion,
            resolveSendButtonMode(busy = false, canSend = false, activeSuggestion = "继续"),
        )
        assertEquals(
            SendButtonMode.Disabled,
            resolveSendButtonMode(busy = false, canSend = false, activeSuggestion = null),
        )
    }
}
