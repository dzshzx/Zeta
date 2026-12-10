package com.dzshzx.zeta.ui.markdown

import android.content.ClipboardManager
import android.content.Context
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.UriHandler
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.click
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performMouseInput
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.rightClick
import androidx.compose.ui.test.swipeDown
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode
import top.yukonga.miuix.kmp.basic.Scaffold

/** 验证 Markdown 超链接长按/右键复制菜单：命中链接时弹出复制项、不误打开链接、不干扰短按和普通文字。 */
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class MarkdownLinkMenuTest : ComposeUiTest() {
    private data class Harness(
        val openedUris: MutableList<String>,
        val clipboardText: () -> String,
    )

    private fun mountMarkdown(markdown: String): Harness {
        val opened = mutableListOf<String>()
        lateinit var context: Context
        val handler =
            object : UriHandler {
                override fun openUri(uri: String) {
                    opened += uri
                }
            }
        compose.mainClock.autoAdvance = false
        compose.setContent {
            context = LocalContext.current
            ZetaTheme(windowBackdrop = false) {
                CompositionLocalProvider(LocalUriHandler provides handler) {
                    Scaffold {
                        Box(
                            Modifier.fillMaxSize().padding(top = 80.dp, start = 20.dp, end = 20.dp),
                        ) {
                            SelectionContainer {
                                StaticMarkdown(
                                    content = markdown,
                                    tone = MarkdownTone.Answer,
                                    modifier = Modifier.fillMaxWidth().testTag("md"),
                                )
                            }
                        }
                    }
                }
            }
        }
        // StaticMarkdown 后台解析后切到含 LinkAnnotation 的最终排版
        awaitNodes(
            SemanticsMatcher("has link annotation") { node ->
                node.config.getOrNull(SemanticsProperties.Text)?.any {
                    it.getLinkAnnotations(0, it.length).isNotEmpty()
                } == true
            },
        )
        compose.waitForIdle()
        return Harness(
            openedUris = opened,
            clipboardText = {
                val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                cm.primaryClip?.getItemAt(0)?.coerceToText(context)?.toString().orEmpty()
            },
        )
    }

    @Test
    fun longPressHttpLinkCopiesUrlWithoutOpening() {
        val url = "https://example.com/docs/monthly-report"
        val harness = mountMarkdown("[工作月报]($url)")

        compose.onNodeWithText("工作月报").performTouchInput { longClick(Offset(32f, 16f)) }
        advanceUi(600)

        assertTrue("长按超链接不应触发打开链接", harness.openedUris.isEmpty())
        compose.onNodeWithText(Strings.chatCopyLink()).assertIsDisplayed().performClick()
        advanceUi(500)
        assertEquals(url, harness.clipboardText())
    }

    @Test
    fun longPressFileLinkCopiesResolvedPath() {
        val harness = mountMarkdown("[main.go](file:///home/u/proj/main.go#L10)")

        compose.onNodeWithText("main.go").performTouchInput { longClick(Offset(28f, 16f)) }
        advanceUi(600)

        assertTrue("长按 file 链接不应触发打开链接", harness.openedUris.isEmpty())
        compose.onNodeWithText(Strings.chatCopyFilePath()).assertIsDisplayed().performClick()
        advanceUi(500)
        assertEquals("/home/u/proj/main.go", harness.clipboardText())
    }

    @Test
    fun tapHttpLinkStillOpensUrlWithoutMenu() {
        val url = "https://example.com/report"
        val harness = mountMarkdown("[点我打开]($url)")

        compose.onNodeWithText("点我打开").performTouchInput { click(Offset(32f, 16f)) }
        advanceUi(500)

        assertEquals(listOf(url), harness.openedUris)
        compose.onNodeWithText(Strings.chatCopyLink()).assertDoesNotExist()
    }

    @Test
    fun longPressPlainTextAndTrailingSpaceDoesNotOpenLinkMenu() {
        val url = "https://example.com/doc"
        mountMarkdown("这是一段足够撑宽文本块的普通文字前缀用于制造第二行的行尾留白  \n普通前缀 [链接]($url)")

        val node = compose.onNodeWithText("普通前缀 链接", substring = true)
        // 长按行首普通文字不应弹出复制链接菜单
        node.performTouchInput { longClick(Offset(16f, 16f)) }
        advanceUi(600)
        compose.onNodeWithText(Strings.chatCopyLink()).assertDoesNotExist()

        // 长按第二行短链接右侧的大片空白区域不应误命中行末链接
        node.performTouchInput { longClick(Offset(right - 8f, bottom - 16f)) }
        advanceUi(600)
        compose.onNodeWithText(Strings.chatCopyLink()).assertDoesNotExist()
    }

    @Test
    fun rightClickLinkOpensCopyMenu() {
        val url = "https://example.com/desktop-mouse"
        val harness = mountMarkdown("[鼠标右键链接]($url)")

        compose.onNodeWithText("鼠标右键链接").performMouseInput {
            moveTo(Offset(36f, 16f))
            rightClick()
        }
        advanceUi(600)

        assertTrue("鼠标右键不应触发打开链接", harness.openedUris.isEmpty())
        compose.onNodeWithText(Strings.chatCopyLink()).assertIsDisplayed().performClick()
        advanceUi(500)
        assertEquals(url, harness.clipboardText())
    }

    @Test
    fun draggingOnLinkCancelsLongPressAndDoesNotOpen() {
        val url = "https://example.com/scroll"
        val harness = mountMarkdown("[滑动取消]($url)")

        compose.onNodeWithText("滑动取消").performTouchInput {
            swipeDown(startY = 16f, endY = 160f, durationMillis = 120L)
        }
        advanceUi(600)

        assertTrue("滑动链接不应打开链接", harness.openedUris.isEmpty())
        compose.onNodeWithText(Strings.chatCopyLink()).assertDoesNotExist()
    }

    @Test
    fun switchingLinksInSameParagraphCopiesEachUrl() {
        val firstUrl = "https://example.com/first"
        val secondUrl = "https://example.com/second"
        val harness = mountMarkdown("[甲链]($firstUrl) 与 [乙链]($secondUrl)")
        val node = compose.onNodeWithText("甲链 与 乙链")

        node.performTouchInput { longClick(Offset(20f, 16f)) }
        advanceUi(600)
        compose.onNodeWithText(Strings.chatCopyLink()).assertIsDisplayed().performClick()
        advanceUi(500)
        assertEquals(firstUrl, harness.clipboardText())

        node.performTouchInput { longClick(Offset(right - 20f, 16f)) }
        advanceUi(600)
        compose.onNodeWithText(Strings.chatCopyLink()).assertIsDisplayed().performClick()
        advanceUi(500)
        assertEquals(secondUrl, harness.clipboardText())
    }

    @Test
    fun longPressEmojiLinkRightHalfCopiesUrl() {
        val url = "https://example.com/emoji"
        val harness = mountMarkdown("[🔗]($url)")
        val node = compose.onNodeWithText("🔗")

        node.performTouchInput { longClick(Offset(right - 2f, centerY)) }
        advanceUi(600)
        assertTrue("长按 Emoji 链接不应打开链接", harness.openedUris.isEmpty())
        compose.onNodeWithText(Strings.chatCopyLink()).assertIsDisplayed().performClick()
        advanceUi(500)
        assertEquals(url, harness.clipboardText())
    }

    @Test
    fun tableCellWithFillMaxWidthKeepsLinkMenuAnchored() {
        val url = "https://example.com/table-doc"
        val harness = mountMarkdown("| 栏目 | 链接 |\n| --- | --- |\n| 月报 | [查看]($url) |")

        compose.onNodeWithText("查看").performTouchInput { longClick(Offset(20f, 16f)) }
        advanceUi(600)
        assertTrue("长按表格单元格链接不应打开链接", harness.openedUris.isEmpty())
        compose.onNodeWithText(Strings.chatCopyLink()).assertIsDisplayed().performClick()
        advanceUi(500)
        assertEquals(url, harness.clipboardText())
    }
}
