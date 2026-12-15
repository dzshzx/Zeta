package com.dzshzx.zeta.ui.chat

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import androidx.compose.foundation.text.contextmenu.data.TextContextMenuItem
import androidx.compose.foundation.text.contextmenu.data.TextContextMenuKeys
import androidx.compose.foundation.text.contextmenu.data.TextContextMenuSession
import androidx.compose.foundation.text.contextmenu.provider.LocalTextContextMenuToolbarProvider
import androidx.compose.foundation.text.contextmenu.provider.TextContextMenuDataProvider
import androidx.compose.foundation.text.contextmenu.provider.TextContextMenuProvider
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performScrollToIndex
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.UserItem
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
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import com.dzshzx.zeta.ui.markdown.staticMarkdownDocumentCache
import kotlin.coroutines.resume
import kotlinx.coroutines.CancellableContinuation
import kotlinx.coroutines.suspendCancellableCoroutine
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ChatSelectionAutoScrollTest : ComposeUiTest() {
    private class RecordingToolbarProvider : TextContextMenuProvider {
        private var currentProvider: TextContextMenuDataProvider? = null
        private var currentContinuation: CancellableContinuation<Unit>? = null

        private fun findItem(key: Any): TextContextMenuItem? =
            currentProvider
                ?.data()
                ?.components
                ?.filterIsInstance<TextContextMenuItem>()
                ?.firstOrNull { it.key == key }

        val hasCopy: Boolean
            get() = findItem(TextContextMenuKeys.CopyKey) != null

        fun clickCopy(): Boolean = click(TextContextMenuKeys.CopyKey)

        fun clickSelectAll(): Boolean = click(TextContextMenuKeys.SelectAllKey)

        fun close() {
            currentContinuation?.takeIf { it.isActive }?.resume(Unit)
        }

        private fun click(key: Any): Boolean {
            val item = findItem(key) ?: return false
            val session =
                object : TextContextMenuSession {
                    override fun close() {
                        this@RecordingToolbarProvider.close()
                    }
                }
            item.onClick(session)
            return true
        }

        override suspend fun showTextContextMenu(dataProvider: TextContextMenuDataProvider) {
            currentProvider = dataProvider
            try {
                suspendCancellableCoroutine { cont -> currentContinuation = cont }
            } finally {
                if (currentProvider === dataProvider) {
                    currentProvider = null
                    currentContinuation = null
                }
            }
        }
    }

    private fun clearClipboard() {
        val clipboard = app.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        clipboard.setPrimaryClip(ClipData.newPlainText("", ""))
    }

    private fun clipboardText(): String {
        val clipboard = app.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        return clipboard.primaryClip?.getItemAt(0)?.coerceToText(app)?.toString().orEmpty()
    }

    @Test
    fun longPressCollapsedWordBoundariesAndDeadZonesSelectsAndCopies() {
        val toolbar = RecordingToolbarProvider()
        val runtime = Fixtures.readyRuntime(app)
        val cache = StreamingMarkdownStateCache()
        val markdown =
            """
            第一段修改已完成。

            请运行 `wt` 完成检查

            ```kotlin
            val ok = 1
            ```
            """
                .trimIndent()
        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(LocalTextContextMenuToolbarProvider provides toolbar) {
                ProvideAppModules(runtime) {
                    ZetaTheme(darkTheme = false, windowBackdrop = false) {
                        AnswerBlock(
                            item = AnswerItem("a1", markdown, streaming = false),
                            cache = cache,
                            modifier = Modifier.testTag("answer"),
                        )
                    }
                }
            }
        }
        awaitNodes(hasText("第一段修改已完成。"))
        advanceUi()

        val answerBounds = compose.onNodeWithTag("answer").getUnclippedBoundsInRoot()
        val p1Bounds = compose.onNodeWithText("第一段修改已完成。").getUnclippedBoundsInRoot()
        val p2Bounds = compose.onNodeWithText("请运行", substring = true).getUnclippedBoundsInRoot()
        val codeBounds = compose.onNodeWithText("val ok = 1").getUnclippedBoundsInRoot()
        val density = compose.density

        // 1) 长按第一段句末标点右侧空白处（旧行为：BasicText 未撑满行宽 + 标点词边界坍缩为空选区）
        clearClipboard()
        val p1RightBlank =
            with(density) {
                Offset(
                    x = (answerBounds.right - answerBounds.left - 24.dp).toPx(),
                    y = ((p1Bounds.top + p1Bounds.bottom) / 2 - answerBounds.top).toPx(),
                )
            }
        compose.onNodeWithTag("answer").performTouchInput { longClick(p1RightBlank) }
        advanceUi(300)
        assertTrue("长按句末标点右侧空白应弹出复制菜单", toolbar.hasCopy)
        assertTrue(toolbar.clickCopy())
        advanceUi(200)
        assertTrue("句末标点右侧长按复制内容不应为空", clipboardText().isNotBlank())

        // 2) 长按两段之间的段落间距空白区（GapSpacer）
        clearClipboard()
        val gapPoint =
            with(density) {
                Offset(
                    x = 48.dp.toPx(),
                    y = ((p1Bounds.bottom + p2Bounds.top) / 2 - answerBounds.top).toPx(),
                )
            }
        compose.onNodeWithTag("answer").performTouchInput { longClick(gapPoint) }
        advanceUi(300)
        assertTrue("长按段间空白区应就近选中文字并弹出复制菜单", toolbar.hasCopy)
        assertTrue(toolbar.clickCopy())
        advanceUi(200)
        assertTrue("段间空白区长按复制内容不应为空", clipboardText().isNotBlank())

        // 3) 长按短代码块右侧空白处，且全选复制不应混入代码块顶栏语言名 "kotlin"
        clearClipboard()
        val codeRightBlank =
            with(density) {
                Offset(
                    x = (answerBounds.right - answerBounds.left - 32.dp).toPx(),
                    y = ((codeBounds.top + codeBounds.bottom) / 2 - answerBounds.top).toPx(),
                )
            }
        compose.onNodeWithTag("answer").performTouchInput { longClick(codeRightBlank) }
        advanceUi(300)
        assertTrue("长按短代码块右侧空白应弹出复制菜单", toolbar.hasCopy)
        toolbar.clickSelectAll()
        advanceUi(200)
        assertTrue(toolbar.clickCopy())
        advanceUi(200)
        val allCopied = clipboardText()
        assertTrue("全选复制应包含代码块正文: $allCopied", allCopied.contains("val ok = 1"))
        assertFalse("全选复制不应混入代码块顶栏语言标签 kotlin: $allCopied", allCopied.contains("kotlin"))
    }

    @Test
    fun longPressDuringStreamingSelectsAndSurvivesRevealCompletion() {
        val toolbar = RecordingToolbarProvider()
        val runtime = Fixtures.readyRuntime(app)
        val cache = StreamingMarkdownStateCache()
        var item by
            mutableStateOf(
                AnswerItem(
                    "stream-1",
                    "流式阶段已经输出的段落内容，用户可以立即长按选字复制。",
                    streaming = true,
                ),
            )
        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(LocalTextContextMenuToolbarProvider provides toolbar) {
                ProvideAppModules(runtime) {
                    ZetaTheme(darkTheme = false, windowBackdrop = false) {
                        val streamingIds = setOfNotNull(item.id.takeIf { item.streaming })
                        LaunchedEffect(streamingIds) { cache.discardWhenUnused(streamingIds) }
                        AnswerBlock(
                            item = item,
                            cache = cache,
                            modifier = Modifier.testTag("stream-answer"),
                        )
                    }
                }
            }
        }
        awaitNodes(hasText("流式阶段已经输出的段落内容", substring = true))
        advanceUi()

        clearClipboard()
        compose.onNodeWithText("流式阶段已经输出的段落内容", substring = true).performTouchInput {
            longClick(Offset(36f, 16f))
        }
        advanceUi(300)
        assertTrue("流式输出期间长按已出字正文应弹出复制菜单", toolbar.hasCopy)

        // 流式结束收尾时用户正持有选区：选区不能因切换静态渲染而被清空
        compose.runOnUiThread { item = item.copy(streaming = false) }
        advanceUi(400)
        assertTrue("流式结束时已有选区不应被卸载清空", toolbar.hasCopy)
        assertTrue(toolbar.clickCopy())
        advanceUi(300)
        assertTrue("流式结束复制内容不应为空", clipboardText().isNotBlank())
        awaitUi { !cache.states.containsKey("stream-1") }
    }

    @Test
    fun dragSelectionToTopAndBottomEdgesAutoScrollsChatUnderFloatingBars() {
        val toolbar = RecordingToolbarProvider()
        val paragraphs =
            (1..36).joinToString("\n\n") { idx ->
                val tag = "第%02d段标记".format(idx)
                "$tag：这是一段用于检验跨屏长消息边缘自动滚动与悬浮顶底栏避让的连续回复正文。"
            }
        val runtime =
            Fixtures.readyRuntime(app).apply {
                showChat(
                    "长文测试",
                    listOf(
                        UserItem("u1", "请输出一段跨越多屏的长回复"),
                        AnswerItem("a1", paragraphs, streaming = false),
                    ),
                )
            }
        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(LocalTextContextMenuToolbarProvider provides toolbar) {
                ZetaWindowRoot(runtime, windowBackdrop = false) {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                    )
                }
            }
        }
        awaitUi { staticMarkdownDocumentCache.hasContent(paragraphs) }
        advanceUi(500)

        val density = compose.density
        val topBarBottomPx =
            with(density) { compose.onNodeWithText("长文测试").getBoundsInRoot().bottom.toPx() }
        val composerTopPx =
            with(density) {
                compose
                    .onNodeWithContentDescription(Strings.composerAttach())
                    .getBoundsInRoot()
                    .top
                    .toPx()
            }

        // 1) 先处于贴底态（第36段在视口内），从底部附近长按并向上拖入顶栏下方热区按住
        val p36BeforeTop =
            compose.onNode(hasText("第36段标记", substring = true)).getUnclippedBoundsInRoot().top
        assertTrue("初始贴底态第36段应在屏幕内 ($p36BeforeTop)", p36BeforeTop < 800.dp)
        clearClipboard()
        val p35Node = compose.onNode(hasText("第35段标记", substring = true))
        val p35Bounds = p35Node.getBoundsInRoot()
        val startBottomDrag =
            with(density) {
                Offset(48.dp.toPx(), ((p35Bounds.top + p35Bounds.bottom) / 2).toPx())
            }
        val topEdgeHold = Offset(startBottomDrag.x, topBarBottomPx + with(density) { 18.dp.toPx() })

        val listNode = compose.onAllNodes(hasScrollToIndexAction()).onFirst()
        listNode.performTouchInput { down(startBottomDrag) }
        advanceUi(600)
        listNode.performTouchInput { moveTo(topEdgeHold) }
        repeat(28) { advanceUi(32) }
        listNode.performTouchInput { up() }
        advanceUi(500)

        val p36AfterTop =
            compose.onNode(hasText("第36段标记", substring = true)).getUnclippedBoundsInRoot().top
        assertTrue(
            "拖到顶栏下方边缘按住后列表应自动向上滚动并暂停贴底 (before=$p36BeforeTop, after=$p36AfterTop)",
            p36AfterTop > p36BeforeTop + 240.dp,
        )
        assertTrue("向上边缘自动滚动选字后应弹出复制菜单", toolbar.hasCopy)
        assertTrue(toolbar.clickCopy())
        advanceUi(200)
        val upwardCopied = clipboardText()
        assertTrue("向上跨屏选字应包含起点第35段: $upwardCopied", upwardCopied.contains("第35段标记"))
        assertTrue(
            "向上跨屏选字应扩展到滚入视口的更早段落: $upwardCopied",
            (1..28).any { upwardCopied.contains("第%02d段标记".format(it)) },
        )

        // 2) 滚回顶部后，从第02段长按并向下拖入底部输入栏上方边缘热区按住
        listNode.performScrollToIndex(0)
        advanceUi(400)
        awaitNodes(hasText("第02段标记", substring = true))
        clearClipboard()

        val p02Node = compose.onNode(hasText("第02段标记", substring = true))
        val p02BeforeTop = p02Node.getUnclippedBoundsInRoot().top
        val p02Bounds = p02Node.getBoundsInRoot()
        val startTopDrag =
            with(density) {
                Offset((p02Bounds.left + 12.dp).toPx(), (p02Bounds.top + 8.dp).toPx())
            }
        val bottomEdgeHold = Offset(startTopDrag.x, composerTopPx - with(density) { 18.dp.toPx() })

        listNode.performTouchInput { down(startTopDrag) }
        advanceUi(600)
        listNode.performTouchInput { moveTo(bottomEdgeHold) }
        repeat(28) { advanceUi(32) }
        listNode.performTouchInput { up() }
        advanceUi(400)

        val p02AfterTop =
            compose.onNode(hasText("第02段标记", substring = true)).getUnclippedBoundsInRoot().top
        assertTrue(
            "拖到底部输入栏上方边缘按住后列表应自动向下滚动 (before=$p02BeforeTop, after=$p02AfterTop)",
            p02AfterTop < p02BeforeTop - 240.dp,
        )
        assertTrue("向下边缘自动滚动选字后应弹出复制菜单", toolbar.hasCopy)
        assertTrue(toolbar.clickCopy())
        advanceUi(200)
        val downwardCopied = clipboardText()
        assertTrue("向下跨屏选字应包含起点第02段: $downwardCopied", downwardCopied.contains("第02段标记"))
        assertTrue(
            "向下跨屏选字应扩展到下方新滚入视口的段落: $downwardCopied",
            (10..36).any { downwardCopied.contains("第%02d段标记".format(it)) },
        )
    }

    @Test
    fun artifactDocumentAndFileChangeCardSupportLongPressSelection() {
        val toolbar = RecordingToolbarProvider()
        val body = "# 方案标题\n\n产物文档正文段落可长按选字。\n\n```kotlin\nval planValue = 42\n```\n"
        val doc =
            ArtifactInfo(
                name = "plan.md",
                size = body.length.toLong(),
                kind = ArtifactKind.MARKDOWN,
                group = ArtifactGroup.DOCUMENT,
            )
        val diff =
            FileDiff(
                created = false,
                path = "src/Feature.kt",
                numbered = true,
                hunks =
                    listOf(
                        DiffHunk(
                            listOf(
                                DiffLine(
                                    DiffKind.Context,
                                    "val beforeLine = 0",
                                    oldLine = 1,
                                    newLine = 1,
                                ),
                                DiffLine(DiffKind.Added, "val fixedSelection = true", newLine = 2),
                            ),
                        ),
                    ),
            )
        var mode by mutableStateOf(0)
        val plainBody = "firstPlainConfig = 100\nsecondPlainConfig = 200"
        val plainDoc =
            ArtifactInfo(
                name = "config.txt",
                size = plainBody.length.toLong(),
                kind = ArtifactKind.TEXT,
                group = ArtifactGroup.DOCUMENT,
            )
        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(LocalTextContextMenuToolbarProvider provides toolbar) {
                ZetaTheme(darkTheme = false, windowBackdrop = false) {
                    when (mode) {
                        0 ->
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
                        1 ->
                            ArtifactDocumentPage(
                                item = plainDoc,
                                read = {
                                    ArtifactContent(
                                        "config.txt",
                                        content = plainBody,
                                        size = plainDoc.size,
                                        kind = ArtifactKind.TEXT,
                                    )
                                },
                                onBack = {},
                            )
                        else -> FileChangeCard(diff = diff, header = false)
                    }
                }
            }
        }
        awaitNodes(hasContentDescription(Strings.markdownUnwrapLines()))
        advanceUi()

        clearClipboard()
        compose.onNodeWithText("产物文档正文段落可长按选字。").performTouchInput { longClick(Offset(32f, 16f)) }
        advanceUi(300)
        assertTrue("Artifact Markdown 文档页长按正文应弹出选字复制菜单", toolbar.hasCopy)
        assertTrue(toolbar.clickCopy())
        advanceUi(200)
        assertTrue("Artifact 文档页长按复制内容不应为空", clipboardText().isNotBlank())

        compose.runOnUiThread { mode = 1 }
        awaitNodes(hasText("firstPlainConfig = 100", substring = true))
        advanceUi()
        clearClipboard()
        compose.onNodeWithText("firstPlainConfig = 100", substring = true).performTouchInput {
            longClick(Offset(24f, 10f))
        }
        advanceUi(300)
        assertTrue("Artifact 纯文本预览页长按正文应弹出选字复制菜单", toolbar.hasCopy)
        assertTrue(toolbar.clickCopy())
        advanceUi(200)
        assertTrue("Artifact 纯文本预览页复制应包含选中词", clipboardText().contains("firstPlainConfig"))

        compose.runOnUiThread { mode = 2 }
        advanceUi(300)
        clearClipboard()
        compose.onNodeWithText("val fixedSelection = true", substring = true).performTouchInput {
            longClick(Offset(24f, 10f))
        }
        advanceUi(300)
        assertTrue("FileChangeCard 长按代码改动行应弹出选字复制菜单", toolbar.hasCopy)
        toolbar.clickSelectAll()
        advanceUi(200)
        assertTrue(toolbar.clickCopy())
        advanceUi(200)
        val diffCopied = clipboardText()
        assertTrue(
            "FileChangeCard 复制应包含代码行: $diffCopied",
            diffCopied.contains("val fixedSelection = true"),
        )
        assertFalse("FileChangeCard 复制不应混入增删符号 +: $diffCopied", diffCopied.contains("+"))
    }
}
