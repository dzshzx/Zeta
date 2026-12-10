package com.dzshzx.zeta.ui.chat

import android.content.ClipboardManager
import android.content.Context
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.conv.ArtifactContent
import com.dzshzx.zeta.core.conv.ArtifactGroup
import com.dzshzx.zeta.core.conv.ArtifactInfo
import com.dzshzx.zeta.core.conv.ArtifactKind
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode

/** 验证文档阅读页的一键复制全文与整篇折行切换，以及代码块顶栏的单块折行开关。 */
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class MarkdownWrapCopyTest : ComposeUiTest() {
    @Test
    fun artifactDocumentCopiesAllAndTogglesWrap() {
        val sampleCode = "val sample = \"long-code-line-for-wrap-check-0123456789-abcdef-ghijkl\""
        val body = "# 标题\n\n" + "正文始终按页面宽度自动折行，不会超出边界。\n\n" + "```kotlin\n" + sampleCode + "\n```\n"
        val doc =
            ArtifactInfo(
                name = "plan.md",
                size = body.length.toLong(),
                kind = ArtifactKind.MARKDOWN,
                group = ArtifactGroup.DOCUMENT,
            )
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                ArtifactDocumentPage(
                    item = doc,
                    read = {
                        ArtifactContent(
                            "plan.md",
                            content = body,
                            size = doc.size,
                            kind = ArtifactKind.MARKDOWN,
                        )
                    },
                    onBack = {},
                )
            }
        }
        awaitNodes(hasContentDescription(Strings.markdownWrapLines()))
        advanceUi()

        // 默认态：顶栏显示单个「更多」按钮，代码块默认不折行。
        compose.onNodeWithContentDescription(Strings.componentsMore()).assertIsDisplayed()
        compose.onNodeWithContentDescription(Strings.markdownWrapLines()).assertIsDisplayed()
        val beforeBounds = compose.onNodeWithText(sampleCode).getUnclippedBoundsInRoot()
        val beforeHeight = beforeBounds.bottom - beforeBounds.top

        // 打开「更多」菜单点击「复制全文」，校验剪贴板内容。
        compose.onNodeWithContentDescription(Strings.componentsMore()).performClick()
        advanceUi(600)
        compose.onNodeWithText(Strings.markdownCopyAll()).performClick()
        advanceUi(600)

        val clipboard = app.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        assertEquals(body, clipboard.primaryClip?.getItemAt(0)?.text?.toString())

        // 打开「更多」菜单点击「自动折行」，页面内代码块切为折行且高度变大。
        compose.onNodeWithContentDescription(Strings.componentsMore()).performClick()
        advanceUi(600)
        compose.onNodeWithText(Strings.markdownWrapLines()).performClick()
        advanceUi(600)
        compose.onNodeWithContentDescription(Strings.markdownUnwrapLines()).assertIsDisplayed()
        val afterBounds = compose.onNodeWithText(sampleCode).getUnclippedBoundsInRoot()
        val afterHeight = afterBounds.bottom - afterBounds.top
        assertTrue(
            "开启文档自动折行后代码块高度应大于折行前 ($afterHeight <= $beforeHeight)",
            afterHeight > beforeHeight,
        )
    }

    @Test
    fun chatCodeBlockTogglesWrap() {
        val longCode = "val message = \"" + "alpha-beta-gamma-".repeat(8) + "end\""
        val runtime =
            Fixtures.readyRuntime(app).apply {
                showChat(
                    "代码块折行",
                    listOf(AnswerItem("a1", "```kotlin\n$longCode\n```", streaming = false)),
                )
            }
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(darkTheme = false, windowBackdrop = false) {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                    )
                }
            }
        }
        awaitNodes(hasContentDescription(Strings.markdownWrapLines()))
        advanceUi()

        val beforeBounds = compose.onNodeWithText(longCode).getUnclippedBoundsInRoot()
        val beforeHeight = beforeBounds.bottom - beforeBounds.top

        compose.onNodeWithContentDescription(Strings.markdownWrapLines()).performClick()
        advanceUi(300)
        compose.onNodeWithContentDescription(Strings.markdownUnwrapLines()).assertIsDisplayed()

        val afterBounds = compose.onNodeWithText(longCode).getUnclippedBoundsInRoot()
        val afterHeight = afterBounds.bottom - afterBounds.top
        assertTrue(
            "开启代码块折行后高度应大于折行前 ($afterHeight <= $beforeHeight)",
            afterHeight > beforeHeight,
        )
    }

    @Test
    fun artifactsPageOpensDocumentCard() {
        val doc =
            ArtifactInfo(
                name = "notes.md",
                size = 64,
                kind = ArtifactKind.MARKDOWN,
                group = ArtifactGroup.DOCUMENT,
                preview = "# 笔记预览",
            )
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                ArtifactsPage(
                    artifacts = listOf(doc),
                    read = {
                        ArtifactContent(
                            "notes.md",
                            content = "# 笔记正文\n\n从列表打开详情页。",
                            size = 64,
                            kind = ArtifactKind.MARKDOWN,
                        )
                    },
                    onBack = {},
                )
            }
        }
        advanceUi(600)
        compose.onNodeWithText("notes.md").performClick()
        awaitNodes(hasText("从列表打开详情页。"))
        advanceUi(600)
        compose.onNodeWithText("从列表打开详情页。").assertIsDisplayed()
        compose.onNodeWithContentDescription(Strings.componentsMore()).assertIsDisplayed()
    }
}
