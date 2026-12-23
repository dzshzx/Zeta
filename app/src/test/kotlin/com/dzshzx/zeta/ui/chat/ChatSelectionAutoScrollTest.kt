package com.dzshzx.zeta.ui.chat

import android.content.ClipboardManager
import android.content.Context
import androidx.compose.foundation.MutatePriority
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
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
import androidx.compose.runtime.rememberCoroutineScope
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
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextStyle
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
import com.dzshzx.zeta.ui.components.DisableTextSelection
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.ProvideSelectionScrollViewport
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.miuix.LongPressMenu
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MonoBlock
import com.dzshzx.zeta.ui.components.resolveDragOffset
import com.dzshzx.zeta.ui.markdown.FindableText
import com.dzshzx.zeta.ui.markdown.LazyStaticMarkdown
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import com.dzshzx.zeta.ui.markdown.staticMarkdownDocumentCache
import kotlin.coroutines.resume
import kotlinx.coroutines.CancellableContinuation
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode
import top.yukonga.miuix.kmp.basic.Scaffold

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

    private fun RecordingToolbarProvider.copySelection(selectAll: Boolean = false): String {
        copyText(app, "", "")
        if (selectAll) {
            assertTrue("全选菜单应可用", clickSelectAll())
            advanceUi(200)
        }
        assertTrue("复制菜单应可用", clickCopy())
        advanceUi(200)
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
                    ZetaTheme(darkTheme = false) {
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
        val p1RightBlank =
            with(density) {
                Offset(
                    x = (answerBounds.right - answerBounds.left - 24.dp).toPx(),
                    y = ((p1Bounds.top + p1Bounds.bottom) / 2 - answerBounds.top).toPx(),
                )
            }
        repeat(4) { attempt ->
            val answer = compose.onNodeWithTag("answer")
            if (attempt % 2 == 0) {
                answer.performTouchInput { longClick(p1RightBlank) }
            } else {
                answer.performTouchInput { down(p1RightBlank) }
                advanceUi(600)
                answer.performTouchInput { up() }
            }
            advanceUi(300)
            assertTrue("第 ${attempt + 1} 次长按句末标点右侧空白应弹出复制菜单", toolbar.hasCopy)
            assertTrue("句末标点右侧长按复制内容不应为空", toolbar.copySelection().isNotBlank())
        }

        // 2) 长按两段之间的段落间距空白区（GapSpacer）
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
        assertTrue("段间空白区长按复制内容不应为空", toolbar.copySelection().isNotBlank())

        // 3) 长按短代码块右侧空白处，且全选复制不应混入代码块顶栏语言名 "kotlin"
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
        val allCopied = toolbar.copySelection(selectAll = true)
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
                    ZetaTheme(darkTheme = false) {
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

        compose.onNodeWithText("流式阶段已经输出的段落内容", substring = true).performTouchInput {
            longClick(Offset(36f, 16f))
        }
        advanceUi(300)
        assertTrue("流式输出期间长按已出字正文应弹出复制菜单", toolbar.hasCopy)

        // 流式结束收尾时用户正持有选区：选区不能因切换静态渲染而被清空
        compose.runOnUiThread { item = item.copy(streaming = false) }
        advanceUi(400)
        assertTrue("流式结束时已有选区不应被卸载清空", toolbar.hasCopy)
        assertTrue("流式结束复制内容不应为空", toolbar.copySelection().isNotBlank())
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
                ZetaWindowRoot(runtime) {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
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

        val p36AfterNodes =
            compose.onAllNodes(hasText("第36段标记", substring = true)).fetchSemanticsNodes()
        if (p36AfterNodes.isNotEmpty()) {
            val p36AfterTop =
                compose.onNode(hasText("第36段标记", substring = true)).getUnclippedBoundsInRoot().top
            assertTrue(
                "拖到顶栏下方边缘按住后列表应自动向上滚动并暂停贴底 (before=$p36BeforeTop, after=$p36AfterTop)",
                p36AfterTop > p36BeforeTop + 240.dp,
            )
        }
        assertTrue("向上边缘自动滚动选字后应弹出复制菜单", toolbar.hasCopy)
        val upwardCopied = toolbar.copySelection()
        assertTrue("向上跨屏选字应包含起点第35段: $upwardCopied", upwardCopied.contains("第35段标记"))
        assertTrue(
            "向上跨屏选字应扩展到滚入视口的更早段落: $upwardCopied",
            (1..28).any { upwardCopied.contains("第%02d段标记".format(it)) },
        )

        // 2) 滚回顶部后，从第02段长按并向下拖入底部输入栏上方边缘热区按住
        listNode.performScrollToIndex(0)
        advanceUi(400)
        awaitNodes(hasText("第02段标记", substring = true))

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

        val p02AfterNodes =
            compose.onAllNodes(hasText("第02段标记", substring = true)).fetchSemanticsNodes()
        if (p02AfterNodes.isNotEmpty()) {
            val p02AfterTop =
                compose.onNode(hasText("第02段标记", substring = true)).getUnclippedBoundsInRoot().top
            assertTrue(
                "拖到底部输入栏上方边缘按住后列表应自动向下滚动 (before=$p02BeforeTop, after=$p02AfterTop)",
                p02AfterTop < p02BeforeTop - 240.dp,
            )
        }
        assertTrue("向下边缘自动滚动选字后应弹出复制菜单", toolbar.hasCopy)
        val downwardCopied = toolbar.copySelection()
        assertTrue("向下跨屏选字应包含起点第02段: $downwardCopied", downwardCopied.contains("第02段标记"))
        assertTrue(
            "向下跨屏选字应扩展到下方新滚入视口的段落: $downwardCopied",
            (10..36).any { downwardCopied.contains("第%02d段标记".format(it)) },
        )
    }

    @Test
    fun selectingInScrollableMonoBlockExtendsPastItsVisibleLines() {
        val toolbar = RecordingToolbarProvider()
        val body = (1..90).joinToString("\n") { "line%02d sample text".format(it) }
        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(LocalTextContextMenuToolbarProvider provides toolbar) {
                ZetaTheme(darkTheme = false) {
                    MonoBlock(body, Modifier.testTag("code"))
                }
            }
        }
        advanceUi()
        val code = compose.onNodeWithTag("code")
        code.performTouchInput { down(Offset(28.dp.toPx(), 80.dp.toPx())) }
        advanceUi(600)
        code.performTouchInput { moveTo(Offset(48.dp.toPx(), height - 4.dp.toPx())) }
        repeat(36) { advanceUi(32) }
        code.performTouchInput { up() }
        advanceUi()
        val copied = toolbar.copySelection()
        assertTrue(
            "应包含起点后的第 8 行和初始视口外的第 25 行，实际复制了 $copied",
            "line08" in copied && "line25" in copied,
        )
    }

    @Test
    fun dragToVisualEdgesRespectsRightToLeftText() {
        val body = "שלום עולם"
        lateinit var layout: TextLayoutResult
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                SelectableText(body, TextStyle.Default, onTextLayout = { layout = it })
            }
        }
        compose.waitForIdle()
        val y = layout.getLineBottom(0) / 2
        assertEquals(body.length, resolveDragOffset(layout, Offset(-20f, y)))
        assertEquals(0, resolveDragOffset(layout, Offset(layout.size.width + 20f, y)))
    }

    @Test
    fun edgeDragStopsAtTheEndOfAShortReply() {
        val toolbar = RecordingToolbarProvider()
        lateinit var list: LazyListState
        val body = "short reply stays visible"
        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(LocalTextContextMenuToolbarProvider provides toolbar) {
                ZetaTheme(darkTheme = false) {
                    list = rememberLazyListState()
                    ProvideSelectionScrollViewport(list, modifier = Modifier.fillMaxSize()) {
                        LazyColumn(
                            state = list,
                            modifier = Modifier.fillMaxSize().testTag("list"),
                        ) {
                            item { Spacer(Modifier.height(100.dp)) }
                            item {
                                TextSelectionContainer { SelectableText(body, TextStyle.Default) }
                            }
                            item { Spacer(Modifier.height(2000.dp)) }
                        }
                    }
                }
            }
        }
        advanceUi()
        val node = compose.onNodeWithTag("list")
        val bounds = compose.onNodeWithText(body).getBoundsInRoot()
        val start =
            with(compose.density) { Offset(8.dp.toPx(), ((bounds.top + bounds.bottom) / 2).toPx()) }
        node.performTouchInput { down(start) }
        advanceUi(600)
        node.performTouchInput { moveTo(Offset(start.x, height - 4.dp.toPx())) }
        repeat(20) { advanceUi(32) }
        node.performTouchInput { up() }
        advanceUi()
        assertFalse(
            "整条回复都在屏幕内时不应滚到下一条 (index=${list.firstVisibleItemIndex}, offset=${list.firstVisibleItemScrollOffset})",
            list.canScrollBackward,
        )
        assertTrue("应能复制到这条回复的末尾", toolbar.copySelection().endsWith("visible"))
    }

    @Test
    fun longPressNearTheEdgeDoesNotScrollUntilDragged() {
        lateinit var list: LazyListState
        val toolbar = RecordingToolbarProvider()
        val body =
            (1..80).joinToString("\n\n") { "paragraph%02d sample text for selection".format(it) }
        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(LocalTextContextMenuToolbarProvider provides toolbar) {
                ZetaTheme(darkTheme = false) {
                    list = rememberLazyListState()
                    LazyStaticMarkdown(
                        body,
                        MarkdownTone.Answer,
                        Modifier.fillMaxSize(),
                        listState = list,
                    )
                }
            }
        }
        awaitNodes(hasText("paragraph01", substring = true))
        val doc = compose.onAllNodes(hasScrollToIndexAction()).onFirst()
        doc.performScrollToIndex(20)
        advanceUi()
        val before = list.firstVisibleItemIndex to list.firstVisibleItemScrollOffset
        val top = compose.onNodeWithText("paragraph22", substring = true).getBoundsInRoot()
        val pressY = top.top + 4.dp
        assertTrue("长按点应在顶部 56dp 边缘热区内: pressY=$pressY, top=$top", pressY < 56.dp)
        val press = with(compose.density) { Offset(40.dp.toPx(), pressY.toPx()) }
        doc.performTouchInput { down(press) }
        advanceUi(600)
        doc.performTouchInput { moveBy(Offset(0f, -1f)) }
        repeat(10) { advanceUi(32) }
        doc.performTouchInput { up() }
        advanceUi()
        assertEquals(
            "按住选词时手指微动不该滚动",
            before,
            list.firstVisibleItemIndex to list.firstVisibleItemScrollOffset,
        )
        assertEquals("paragraph22", toolbar.copySelection().trim())
    }

    @Test
    fun longPressOnBlankReplacesAnOlderSelection() {
        val toolbar = RecordingToolbarProvider()
        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(LocalTextContextMenuToolbarProvider provides toolbar) {
                ZetaTheme(darkTheme = false) {
                    TextSelectionContainer(Modifier.testTag("box")) {
                        Column(Modifier.fillMaxSize()) {
                            SelectableText("alpha", TextStyle.Default)
                            Spacer(Modifier.height(60.dp))
                            SelectableText("omega", TextStyle.Default)
                        }
                    }
                }
            }
        }
        advanceUi()
        compose.onNodeWithText("alpha").performTouchInput { longClick(Offset(12f, 12f)) }
        advanceUi(300)
        assertTrue(toolbar.hasCopy)
        val omega = compose.onNodeWithText("omega").getBoundsInRoot()
        val blank =
            with(compose.density) { Offset(200.dp.toPx(), ((omega.top + omega.bottom) / 2).toPx()) }
        compose.onNodeWithTag("box").performTouchInput { longClick(blank) }
        advanceUi(300)
        assertEquals("omega", toolbar.copySelection().trim())
    }

    @Test
    fun upwardDragInLazyDocumentKeepsOriginalParagraph() {
        lateinit var list: LazyListState
        lateinit var scope: CoroutineScope
        val toolbar = RecordingToolbarProvider()
        val body =
            (1..80).joinToString("\n\n") { "paragraph%02d sample text for selection".format(it) }
        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(LocalTextContextMenuToolbarProvider provides toolbar) {
                ZetaTheme(darkTheme = false) {
                    list = rememberLazyListState()
                    scope = rememberCoroutineScope()
                    LazyStaticMarkdown(
                        body,
                        MarkdownTone.Answer,
                        Modifier.fillMaxSize(),
                        listState = list,
                    )
                }
            }
        }
        awaitNodes(hasText("paragraph01", substring = true))
        val doc = compose.onAllNodes(hasScrollToIndexAction()).onFirst()
        doc.performScrollToIndex(79)
        advanceUi()
        val start = compose.onNodeWithText("paragraph76", substring = true).getBoundsInRoot()
        val startPos =
            with(compose.density) { Offset(100.dp.toPx(), ((start.top + start.bottom) / 2).toPx()) }
        doc.performTouchInput { down(startPos) }
        advanceUi(600)
        doc.performTouchInput { moveTo(Offset(startPos.x, 2.dp.toPx())) }
        repeat(6) { advanceUi(32) }
        val beforeInterruption = list.firstVisibleItemIndex
        scope.launch { list.scroll(MutatePriority.UserInput) {} }
        repeat(46) { advanceUi(32) }
        assertTrue("滚动被抢占后手指不动也要继续滚", list.firstVisibleItemIndex < beforeInterruption - 4)
        doc.performTouchInput { up() }
        advanceUi()
        val copied = toolbar.copySelection()
        assertTrue(
            "跨屏往上拖选应保留从第 55 段到第 75 段的所有内容，实际复制了 $copied",
            (55..75).all { "paragraph$it" in copied },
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
                ZetaTheme(darkTheme = false) {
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
                        else -> FileChangeCard(diff = diff)
                    }
                }
            }
        }
        awaitNodes(hasContentDescription(Strings.markdownUnwrapLines()))
        advanceUi()

        compose.onNodeWithText("产物文档正文段落可长按选字。").performTouchInput { longClick(Offset(32f, 16f)) }
        advanceUi(300)
        assertTrue("Artifact Markdown 文档页长按正文应弹出选字复制菜单", toolbar.hasCopy)
        assertTrue("Artifact 文档页长按复制内容不应为空", toolbar.copySelection().isNotBlank())

        compose.runOnUiThread { mode = 1 }
        awaitNodes(hasText("firstPlainConfig = 100", substring = true))
        advanceUi()
        compose.onNodeWithText("firstPlainConfig = 100", substring = true).performTouchInput {
            longClick(Offset(24f, 10f))
        }
        advanceUi(300)
        assertTrue("Artifact 纯文本预览页长按正文应弹出选字复制菜单", toolbar.hasCopy)
        assertTrue("Artifact 纯文本预览页复制应包含选中词", toolbar.copySelection().contains("firstPlainConfig"))

        compose.runOnUiThread { mode = 2 }
        advanceUi(300)
        compose.onNodeWithText("val fixedSelection = true", substring = true).performTouchInput {
            longClick(Offset(24f, 10f))
        }
        advanceUi(300)
        assertTrue("FileChangeCard 长按代码改动行应弹出选字复制菜单", toolbar.hasCopy)
        val diffCopied = toolbar.copySelection(selectAll = true)
        assertTrue(
            "FileChangeCard 复制应包含代码行: $diffCopied",
            diffCopied.contains("val fixedSelection = true"),
        )
        assertFalse("FileChangeCard 复制不应混入增删符号 +: $diffCopied", diffCopied.contains("+"))
    }

    @Test
    fun longPressOnDisabledUserBubbleOpensMenuWithoutSelectingNearbyAnswer() {
        val toolbar = RecordingToolbarProvider()
        val firstReply = "第一段回复内容用于垫在用户气泡上方。"
        val userBubbleText = "用户消息气泡很长一段文字用于验证禁用选区时不串位到下一段回复"
        val secondReply = "targetWord 后面跟着正文用来验证长按气泡不误选也不错位。"
        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(LocalTextContextMenuToolbarProvider provides toolbar) {
                ZetaTheme(darkTheme = false) {
                    Scaffold {
                        TextSelectionContainer(Modifier.fillMaxSize()) {
                            Column(Modifier.fillMaxSize()) {
                                SelectableText(firstReply, TextStyle.Default)
                                Spacer(Modifier.height(16.dp))
                                DisableTextSelection {
                                    LongPressMenu(
                                        entries =
                                            listOf(
                                                MenuEntry(
                                                    listOf(MenuItem("气泡菜单项", onClick = {})),
                                                ),
                                            ),
                                    ) {
                                        FindableText(
                                            text = userBubbleText,
                                            block = 0,
                                            itemId = "user-1",
                                            style = TextStyle.Default,
                                        )
                                    }
                                }
                                Spacer(Modifier.height(16.dp))
                                SelectableText(secondReply, TextStyle.Default)
                            }
                        }
                    }
                }
            }
        }
        advanceUi()

        compose.onNodeWithText(userBubbleText).performTouchInput { longClick(Offset(32f, 12f)) }
        advanceUi(1000)
        assertEquals("长按用户气泡应弹出气泡长按菜单", 1, placed("气泡菜单项"))
        assertFalse("长按禁用选区的用户气泡不得触发外层系统选词工具栏", toolbar.hasCopy)

        // 收起菜单后长按下方的 AI 回复，仍应精准命中目标词且字符偏移未被用户气泡污染
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        advanceUi(1000)
        assertEquals("返回键应收起气泡菜单", 0, placed("气泡菜单项"))

        compose.onNodeWithText(secondReply).performTouchInput { longClick(Offset(12f, 12f)) }
        advanceUi(300)
        assertTrue("长按下方 AI 回复应正常触发系统选词工具栏", toolbar.hasCopy)
        assertEquals("targetWord", toolbar.copySelection().trim())
    }
}
