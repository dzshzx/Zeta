package com.dzshzx.zeta.ui.chat

import android.content.ClipboardManager
import android.content.Context
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.conv.ArtifactContent
import com.dzshzx.zeta.core.conv.ArtifactGroup
import com.dzshzx.zeta.core.conv.ArtifactInfo
import com.dzshzx.zeta.core.conv.ArtifactKind
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.app.ZetaWindowRoot
import com.dzshzx.zeta.ui.components.LocalSetWrapLines
import com.dzshzx.zeta.ui.components.LocalWrapLines
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.miuix.MonoBlock
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode

/** 验证全局折行开关（默认开启）在文档阅读页、聊天代码块、改动对比与等宽块中的统一生效与同步。 */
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
        var wrapLines by mutableStateOf(true)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(
                LocalWrapLines provides wrapLines,
                LocalSetWrapLines provides { wrapLines = it },
            ) {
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
        }
        awaitNodes(hasContentDescription(Strings.markdownUnwrapLines()))
        advanceUi()

        // 默认态：顶栏显示单个「更多」按钮，全局折行默认开启。
        compose.onNodeWithContentDescription(Strings.componentsMore()).assertIsDisplayed()
        compose.onNodeWithContentDescription(Strings.markdownUnwrapLines()).assertIsDisplayed()
        val wrappedBounds = compose.onNodeWithText(sampleCode).getUnclippedBoundsInRoot()
        val wrappedHeight = wrappedBounds.bottom - wrappedBounds.top

        // 打开「更多」菜单点击「复制全文」，校验剪贴板内容。
        compose.onNodeWithContentDescription(Strings.componentsMore()).performClick()
        advanceUi(600)
        compose.onNodeWithText(Strings.markdownCopyAll()).performClick()
        advanceUi(600)

        val clipboard = app.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        assertEquals(body, clipboard.primaryClip?.getItemAt(0)?.text?.toString())

        // 打开「更多」菜单点击「自动折行」关闭全局折行，代码块取消折行且高度变小。
        compose.onNodeWithContentDescription(Strings.componentsMore()).performClick()
        advanceUi(600)
        compose.onNodeWithText(Strings.markdownWrapLines()).performClick()
        advanceUi(600)
        assertFalse(wrapLines)
        compose.onNodeWithContentDescription(Strings.markdownWrapLines()).assertIsDisplayed()
        val unwrappedBounds = compose.onNodeWithText(sampleCode).getUnclippedBoundsInRoot()
        val unwrappedHeight = unwrappedBounds.bottom - unwrappedBounds.top
        assertTrue(
            "关闭全局自动折行后代码块高度应小于折行时 ($unwrappedHeight >= $wrappedHeight)",
            unwrappedHeight < wrappedHeight,
        )
    }

    @Test
    fun chatCodeBlockTogglesGlobalWrap() {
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
                // 和真实入口一样经 ZetaWindowRoot 接上全局折行设置
                ZetaWindowRoot(runtime.deviceSettings, windowBackdrop = false) {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                    )
                }
            }
        }
        awaitNodes(hasContentDescription(Strings.markdownUnwrapLines()))
        advanceUi()
        assertTrue(runtime.deviceSettings.wrapLines)

        val wrappedBounds = compose.onNodeWithText(longCode).getUnclippedBoundsInRoot()
        val wrappedHeight = wrappedBounds.bottom - wrappedBounds.top

        compose.onNodeWithContentDescription(Strings.markdownUnwrapLines()).performClick()
        advanceUi(300)
        assertFalse(runtime.deviceSettings.wrapLines)
        compose.onNodeWithContentDescription(Strings.markdownWrapLines()).assertIsDisplayed()

        val unwrappedBounds = compose.onNodeWithText(longCode).getUnclippedBoundsInRoot()
        val unwrappedHeight = unwrappedBounds.bottom - unwrappedBounds.top
        assertTrue(
            "关闭代码块折行后高度应小于折行时 ($unwrappedHeight >= $wrappedHeight)",
            unwrappedHeight < wrappedHeight,
        )
    }

    @Test
    fun monoBlockAndFileChangeCardFollowGlobalWrap() {
        val longLine = "segment-0123456789-".repeat(12) + "end"
        val diff =
            FileDiff(
                created = false,
                path = "src/Main.kt",
                numbered = true,
                hunks = listOf(DiffHunk(listOf(DiffLine(DiffKind.Added, longLine, newLine = 1)))),
            )
        var wrapLines by mutableStateOf(true)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(LocalWrapLines provides wrapLines) {
                ZetaTheme(darkTheme = false, windowBackdrop = false) {
                    androidx.compose.foundation.layout.Column {
                        MonoBlock("cmd: $longLine")
                        FileChangeCard(diff = diff, header = false)
                    }
                }
            }
        }
        advanceUi()
        val monoWrapped = compose.onNodeWithText("cmd: $longLine").getUnclippedBoundsInRoot()
        val diffWrapped = compose.onNodeWithText(longLine).getUnclippedBoundsInRoot()

        wrapLines = false
        advanceUi()
        val monoUnwrapped = compose.onNodeWithText("cmd: $longLine").getUnclippedBoundsInRoot()
        val diffUnwrapped = compose.onNodeWithText(longLine).getUnclippedBoundsInRoot()

        assertTrue(
            "MonoBlock 关闭折行后高度应变小",
            (monoUnwrapped.bottom - monoUnwrapped.top) < (monoWrapped.bottom - monoWrapped.top),
        )
        assertTrue(
            "FileChangeCard 关闭折行后高度应变小",
            (diffUnwrapped.bottom - diffUnwrapped.top) < (diffWrapped.bottom - diffWrapped.top),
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
