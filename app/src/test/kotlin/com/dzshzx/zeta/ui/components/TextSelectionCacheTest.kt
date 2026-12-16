package com.dzshzx.zeta.ui.components

import android.content.ClipboardManager
import android.content.Context
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.text.contextmenu.data.TextContextMenuItem
import androidx.compose.foundation.text.contextmenu.data.TextContextMenuKeys
import androidx.compose.foundation.text.contextmenu.data.TextContextMenuSession
import androidx.compose.foundation.text.contextmenu.provider.LocalTextContextMenuToolbarProvider
import androidx.compose.foundation.text.contextmenu.provider.TextContextMenuDataProvider
import androidx.compose.foundation.text.contextmenu.provider.TextContextMenuProvider
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.chat.FileChangeCard
import com.dzshzx.zeta.ui.markdown.LazyStaticMarkdown
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import kotlin.coroutines.resume
import kotlinx.coroutines.CancellableContinuation
import kotlinx.coroutines.suspendCancellableCoroutine
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class TextSelectionCacheTest : ComposeUiTest() {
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

        fun clickCopy(): Boolean {
            val item = findItem(TextContextMenuKeys.CopyKey) ?: return false
            val session =
                object : TextContextMenuSession {
                    override fun close() {
                        currentContinuation?.takeIf { it.isActive }?.resume(Unit)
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

    @Test
    fun registryCachesBlockOrderAndInvalidatesOnRegisterUnregisterAndLayoutChanges() {
        lateinit var registry: SelectableBlockRegistry
        lateinit var containerCoords: LayoutCoordinates
        var blockCount by mutableIntStateOf(24)
        var firstBlockPrefix by mutableStateOf("block01")
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                TextSelectionContainer(
                    Modifier.fillMaxSize().onGloballyPositioned { containerCoords = it },
                ) {
                    registry = checkNotNull(LocalSelectableBlockRegistry.current)
                    Column(Modifier.fillMaxWidth().padding(16.dp)) {
                        for (i in 1..blockCount) {
                            val label =
                                if (i == 1) "$firstBlockPrefix sample line"
                                else "block%02d sample line".format(i)
                            SelectableText(label, TextStyle.Default)
                        }
                    }
                }
            }
        }
        compose.waitForIdle()

        val firstBounds = compose.onNodeWithText("$firstBlockPrefix sample line").getBoundsInRoot()
        val lastBounds = compose.onNodeWithText("block24 sample line").getBoundsInRoot()
        val anchorLocal =
            with(compose.density) {
                Offset(
                    (firstBounds.left + 12.dp).toPx(),
                    ((firstBounds.top + firstBounds.bottom) / 2).toPx(),
                )
            }
        val anchorWindow = containerCoords.localToWindow(anchorLocal)
        val endLocal =
            with(compose.density) {
                Offset(
                    (lastBounds.left + 40.dp).toPx(),
                    ((lastBounds.top + lastBounds.bottom) / 2).toPx(),
                )
            }
        val endWindow = containerCoords.localToWindow(endLocal)

        val beforeResolve = registry.sortCount
        val anchor = registry.resolveAnchor(containerCoords, anchorWindow)
        assertNotNull("长按锚点应命中首块单词", anchor)
        assertEquals("resolveAnchor 应排序一次并刷新缓存", beforeResolve + 1, registry.sortCount)

        // allowCache = true：连续 20 次移动只复用缓存，不再重排
        var lastRange = anchor!!.globalFallbackRange
        for (step in 1..20) {
            val f = step / 20f
            val pos =
                Offset(
                    anchorWindow.x + (endWindow.x - anchorWindow.x) * f,
                    anchorWindow.y + (endWindow.y - anchorWindow.y) * f,
                )
            val range = registry.globalRangeFor(containerCoords, anchor, pos, allowCache = true)
            assertNotNull(range)
            lastRange = range!!
        }
        assertTrue("拖选区间应随移动向后扩展", lastRange.length > anchor.globalFallbackRange.length)
        assertEquals("缓存命中期间 20 次移动应只排 1 次", beforeResolve + 1, registry.sortCount)

        // invalidate() 后下一次移动重排一次，之后继续命中缓存
        registry.invalidate()
        registry.globalRangeFor(containerCoords, anchor, endWindow, allowCache = true)
        assertEquals("invalidate() 后下一次 globalRangeFor 应重排", beforeResolve + 2, registry.sortCount)
        registry.globalRangeFor(containerCoords, anchor, anchorWindow, allowCache = true)
        assertEquals("重排后再次移动应命中缓存", beforeResolve + 2, registry.sortCount)

        // register 新增块后缓存失效
        compose.runOnUiThread { blockCount = 26 }
        compose.waitForIdle()
        registry.globalRangeFor(containerCoords, anchor, endWindow, allowCache = true)
        assertEquals("register 新增块后应重排", beforeResolve + 3, registry.sortCount)

        // unregister 移除块后缓存失效
        compose.runOnUiThread { blockCount = 24 }
        compose.waitForIdle()
        registry.globalRangeFor(containerCoords, anchor, endWindow, allowCache = true)
        assertEquals("unregister 移除块后应重排", beforeResolve + 4, registry.sortCount)

        // onTextLayout / onPlaced 变化后缓存失效
        compose.runOnUiThread { firstBlockPrefix = "updated01" }
        compose.waitForIdle()
        registry.globalRangeFor(containerCoords, anchor, endWindow, allowCache = true)
        assertEquals("文本布局变化触发 invalidate 后应重排", beforeResolve + 5, registry.sortCount)

        // allowCache = false（对应 scrollsInternally = true）每次移动都现算重排
        val beforeUncached = registry.sortCount
        repeat(4) { step ->
            val pos = Offset(anchorWindow.x, anchorWindow.y + (step + 1) * 30f)
            registry.globalRangeFor(containerCoords, anchor, pos, allowCache = false)
        }
        assertEquals("allowCache = false 时每次移动都应现算重排", beforeUncached + 4, registry.sortCount)
    }

    @Test
    fun dragMovesInNonInternalContainerReuseCachedBlockOrder() {
        val toolbar = RecordingToolbarProvider()
        lateinit var registry: SelectableBlockRegistry
        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(LocalTextContextMenuToolbarProvider provides toolbar) {
                ZetaTheme(darkTheme = false, windowBackdrop = false) {
                    TextSelectionContainer(Modifier.fillMaxSize().testTag("box")) {
                        registry = checkNotNull(LocalSelectableBlockRegistry.current)
                        Column(Modifier.fillMaxWidth().padding(16.dp)) {
                            for (i in 1..20) {
                                SelectableText("block%02d sample".format(i), TextStyle.Default)
                            }
                        }
                    }
                }
            }
        }
        advanceUi()

        val box = compose.onNodeWithTag("box")
        val firstBounds = compose.onNodeWithText("block01 sample").getBoundsInRoot()
        val lastBounds = compose.onNodeWithText("block16 sample").getBoundsInRoot()
        // 从首行右侧空白处长按，由 TextSelectionContainer 接管拖选全程
        val start =
            with(compose.density) {
                Offset(
                    (firstBounds.right + 24.dp).toPx(),
                    ((firstBounds.top + firstBounds.bottom) / 2).toPx(),
                )
            }
        val end =
            with(compose.density) {
                Offset(
                    (lastBounds.left + 40.dp).toPx(),
                    ((lastBounds.top + lastBounds.bottom) / 2).toPx(),
                )
            }

        val beforeDrag = registry.sortCount
        box.performTouchInput { down(start) }
        advanceUi(600)
        assertEquals("长按开始时应排序一次", beforeDrag + 1, registry.sortCount)

        val steps = 16
        for (step in 1..steps) {
            val fraction = step / steps.toFloat()
            val pos =
                Offset(
                    start.x + (end.x - start.x) * fraction,
                    start.y + (end.y - start.y) * fraction,
                )
            box.performTouchInput { moveTo(pos) }
            advanceUi(16)
        }
        assertEquals("16 次触摸移动拖选期间应命中缓存只排 1 次", beforeDrag + 1, registry.sortCount)
        box.performTouchInput { up() }
        advanceUi(300)
        assertTrue("拖选结束后应弹出复制菜单", toolbar.hasCopy)
        assertTrue(toolbar.clickCopy())
        advanceUi(200)
        val clipboard = app.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        val copied = clipboard.primaryClip?.getItemAt(0)?.coerceToText(app)?.toString().orEmpty()
        assertTrue(
            "跨块拖选应包含起止区间块内容: $copied",
            "sample" in copied && "block02" in copied && "block15" in copied,
        )

        // 第二次长按开始时重算一次，移动期间仍不重排
        val beforeSecondDrag = registry.sortCount
        box.performTouchInput { down(start) }
        advanceUi(600)
        assertEquals("第二次长按开始时应重算并刷新缓存", beforeSecondDrag + 1, registry.sortCount)
        box.performTouchInput { moveTo(Offset(start.x, start.y + 80f)) }
        advanceUi(16)
        box.performTouchInput { moveTo(Offset(start.x, start.y + 160f)) }
        advanceUi(16)
        assertEquals("第二次长按后的连续移动应命中缓存", beforeSecondDrag + 1, registry.sortCount)
        box.performTouchInput { up() }
        advanceUi(200)
    }

    @Test
    fun outerLazyListAutoScrollAcrossManyBlocksKeepsCacheHit() {
        val toolbar = RecordingToolbarProvider()
        lateinit var registry: SelectableBlockRegistry
        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(LocalTextContextMenuToolbarProvider provides toolbar) {
                ZetaTheme(darkTheme = false, windowBackdrop = false) {
                    val listState = rememberLazyListState()
                    ProvideSelectionScrollViewport(
                        scrollable = listState,
                        modifier = Modifier.fillMaxSize(),
                    ) {
                        LazyColumn(
                            state = listState,
                            modifier = Modifier.fillMaxSize().testTag("outer-list"),
                        ) {
                            item {
                                TextSelectionContainer(Modifier.fillMaxWidth()) {
                                    registry = checkNotNull(LocalSelectableBlockRegistry.current)
                                    Column(Modifier.fillMaxWidth().padding(16.dp)) {
                                        for (i in 1..200) {
                                            SelectableText(
                                                "line%03d = value".format(i),
                                                TextStyle.Default,
                                            )
                                        }
                                    }
                                }
                            }
                            item { Spacer(Modifier.height(100.dp)) }
                        }
                    }
                }
            }
        }
        advanceUi()

        val firstBounds = compose.onNodeWithText("line001 = value").getBoundsInRoot()
        val start =
            with(compose.density) {
                Offset(
                    (firstBounds.left + 12.dp).toPx(),
                    ((firstBounds.top + firstBounds.bottom) / 2).toPx(),
                )
            }
        val listNode = compose.onNodeWithTag("outer-list")
        val sortBefore = registry.sortCount
        listNode.performTouchInput { down(start) }
        advanceUi(600)
        assertEquals("长按开始时应排序 1 次", sortBefore + 1, registry.sortCount)

        // 拖至底部边缘触发外层 LazyColumn 自动滚动多帧
        listNode.performTouchInput { moveTo(Offset(start.x, height - 8f)) }
        repeat(20) { advanceUi(32) }
        assertEquals(
            "200 块非内部滚动容器在外层列表自动滚动与连续移动期间仍应命中缓存只排 1 次",
            sortBefore + 1,
            registry.sortCount,
        )
        listNode.performTouchInput { up() }
        advanceUi(300)
        assertTrue(toolbar.hasCopy)
    }

    @Test
    fun wrappedLargeFileChangeCardSupportsLongDragSelection() {
        val toolbar = RecordingToolbarProvider()
        val lines =
            (1..220).map { i ->
                DiffLine(
                    kind = if (i % 2 == 0) DiffKind.Added else DiffKind.Context,
                    text = "val diffLine%03d = \"sample value\"".format(i),
                    oldLine = if (i % 2 == 0) null else i,
                    newLine = i,
                )
            }
        val diff =
            FileDiff(
                created = false,
                path = "src/LargeChange.kt",
                numbered = true,
                hunks = listOf(DiffHunk(lines)),
            )
        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(
                LocalTextContextMenuToolbarProvider provides toolbar,
                LocalWrapLines provides true,
            ) {
                ZetaTheme(darkTheme = false, windowBackdrop = false) {
                    val listState = rememberLazyListState()
                    ProvideSelectionScrollViewport(
                        scrollable = listState,
                        modifier = Modifier.fillMaxSize(),
                    ) {
                        LazyColumn(
                            state = listState,
                            modifier = Modifier.fillMaxSize().testTag("diff-list"),
                        ) {
                            item { FileChangeCard(diff = diff, header = false) }
                        }
                    }
                }
            }
        }
        advanceUi()
        val showAllText = Strings.chatShowAllChanges(diff.lineCount)
        compose.onNodeWithText(showAllText).performTouchInput {
            down(center)
            up()
        }
        advanceUi(400)

        val firstBounds = compose.onNodeWithText("diffLine001", substring = true).getBoundsInRoot()
        val start =
            with(compose.density) {
                Offset(
                    (firstBounds.left + 12.dp).toPx(),
                    ((firstBounds.top + firstBounds.bottom) / 2).toPx(),
                )
            }
        val listNode = compose.onNodeWithTag("diff-list")
        listNode.performTouchInput { down(start) }
        advanceUi(600)
        listNode.performTouchInput { moveTo(Offset(start.x, height - 8f)) }
        repeat(15) { advanceUi(32) }
        listNode.performTouchInput { up() }
        advanceUi(300)
        assertTrue("展开 220 行 FileChangeCard 拖选后应弹出复制菜单", toolbar.hasCopy)
    }

    @Test
    fun scrollsInternallyContainerRecomputesOrderOnEveryMove() {
        val toolbar = RecordingToolbarProvider()
        lateinit var registry: SelectableBlockRegistry
        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(LocalTextContextMenuToolbarProvider provides toolbar) {
                ZetaTheme(darkTheme = false, windowBackdrop = false) {
                    TextSelectionContainer(
                        modifier = Modifier.fillMaxSize().testTag("internal-box"),
                        scrollsInternally = true,
                    ) {
                        registry = checkNotNull(LocalSelectableBlockRegistry.current)
                        Column(Modifier.fillMaxWidth().padding(16.dp)) {
                            for (i in 1..8) {
                                SelectableText("internal%02d line".format(i), TextStyle.Default)
                            }
                        }
                    }
                }
            }
        }
        advanceUi()

        val box = compose.onNodeWithTag("internal-box")
        val firstBounds = compose.onNodeWithText("internal01 line").getBoundsInRoot()
        // 从行末右侧空白处长按，由 TextSelectionContainer 接管拖选全程
        val start =
            with(compose.density) {
                Offset(
                    (firstBounds.right + 24.dp).toPx(),
                    ((firstBounds.top + firstBounds.bottom) / 2).toPx(),
                )
            }

        val sortBefore = registry.sortCount
        box.performTouchInput { down(start) }
        advanceUi(600)
        assertEquals("长按开始时排序 1 次", sortBefore + 1, registry.sortCount)

        // 先滑出 touchSlop 启动拖选，再连续移动 5 次
        val dragStartY = start.y + with(compose.density) { 24.dp.toPx() }
        box.performTouchInput { moveTo(Offset(start.x, dragStartY)) }
        advanceUi(16)
        assertEquals("越过 touchSlop 首次移动应重排", sortBefore + 2, registry.sortCount)

        repeat(5) { step ->
            box.performTouchInput { moveTo(Offset(start.x, dragStartY + (step + 1) * 40f)) }
            advanceUi(16)
        }
        assertEquals(
            "scrollsInternally = true 时每次移动都应现算重排",
            sortBefore + 7,
            registry.sortCount,
        )
        box.performTouchInput { up() }
        advanceUi(300)
        assertTrue(toolbar.hasCopy)
    }

    @Test
    fun lazyStaticMarkdownSupportsDragSelectionWithInternalScroll() {
        val toolbar = RecordingToolbarProvider()
        val body = (1..40).joinToString("\n\n") { "paragraph%02d sample text".format(it) }
        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(LocalTextContextMenuToolbarProvider provides toolbar) {
                ZetaTheme(darkTheme = false, windowBackdrop = false) {
                    LazyStaticMarkdown(body, MarkdownTone.Answer, Modifier.fillMaxSize())
                }
            }
        }
        awaitNodes(hasText("paragraph01", substring = true))
        advanceUi()
        val doc = compose.onAllNodes(hasScrollToIndexAction()).onFirst()
        val p1 = compose.onNodeWithText("paragraph01", substring = true).getBoundsInRoot()
        val p1Start =
            with(compose.density) {
                Offset((p1.right - 24.dp).toPx(), ((p1.top + p1.bottom) / 2).toPx())
            }
        doc.performTouchInput { down(p1Start) }
        advanceUi(600)
        doc.performTouchInput { moveTo(Offset(p1Start.x, p1Start.y + 300f)) }
        repeat(6) { advanceUi(32) }
        doc.performTouchInput { up() }
        advanceUi()
        assertTrue(toolbar.hasCopy)
    }
}
