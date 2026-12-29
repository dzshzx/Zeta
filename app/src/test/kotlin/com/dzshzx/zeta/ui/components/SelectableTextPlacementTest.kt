package com.dzshzx.zeta.ui.components

import android.content.ClipboardManager
import android.content.Context
import androidx.compose.foundation.gestures.scrollBy
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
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
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.markdown.ListItemRow
import com.dzshzx.zeta.ui.markdown.MarkdownList
import com.dzshzx.zeta.ui.markdown.MarkdownListItem
import com.dzshzx.zeta.ui.markdown.MarkdownParagraph
import com.dzshzx.zeta.ui.markdown.MarkdownScope
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.rememberMarkdownStyle
import kotlin.coroutines.resume
import kotlinx.coroutines.CancellableContinuation
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class SelectableTextPlacementTest : ComposeUiTest() {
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

        private fun click(key: Any): Boolean {
            val item = findItem(key) ?: return false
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

    private fun dragCopy(
        tag: String,
        startText: String,
        endText: String,
        toolbar: RecordingToolbarProvider,
    ): String {
        val container = compose.onNodeWithTag(tag)
        val containerBounds = container.getBoundsInRoot()
        val startBounds = compose.onNodeWithText(startText).getBoundsInRoot()
        val endBounds = compose.onNodeWithText(endText).getBoundsInRoot()
        val density = compose.density
        val start =
            with(density) {
                Offset(
                    x = (startBounds.left + 8.dp - containerBounds.left).toPx(),
                    y = ((startBounds.top + startBounds.bottom) / 2 - containerBounds.top).toPx(),
                )
            }
        val end =
            with(density) {
                Offset(
                    x = (endBounds.right - 4.dp - containerBounds.left).toPx(),
                    y = ((endBounds.top + endBounds.bottom) / 2 - containerBounds.top).toPx(),
                )
            }
        container.performTouchInput { down(start) }
        advanceUi(600)
        container.performTouchInput { moveTo(end) }
        advanceUi(200)
        container.performTouchInput { up() }
        advanceUi(300)
        try {
            awaitUi(2_000) { toolbar.hasCopy }
        } catch (_: AssertionError) {}
        assertTrue("拖选后复制菜单应可用", toolbar.hasCopy)
        return toolbar.copySelection()
    }

    private fun longPressCopy(
        text: String,
        toolbar: RecordingToolbarProvider,
        pointOffsetDp: Offset = Offset(12f, 10f),
    ): String {
        val node = compose.onNodeWithText(text)
        node.assertIsDisplayed()
        val offset =
            with(compose.density) { Offset(pointOffsetDp.x.dp.toPx(), pointOffsetDp.y.dp.toPx()) }
        node.performTouchInput { longClick(offset) }
        advanceUi(300)
        assertTrue("长按 '$text' 后复制菜单应可用", toolbar.hasCopy)
        return toolbar.copySelection()
    }

    private fun longPressRightBlankCopy(
        tag: String,
        text: String,
        toolbar: RecordingToolbarProvider,
    ): String {
        val container = compose.onNodeWithTag(tag)
        val containerBounds = container.getBoundsInRoot()
        val textBounds = compose.onNodeWithText(text).getBoundsInRoot()
        val point =
            with(compose.density) {
                Offset(
                    x = (containerBounds.right - 24.dp - containerBounds.left).toPx(),
                    y = ((textBounds.top + textBounds.bottom) / 2 - containerBounds.top).toPx(),
                )
            }
        container.performTouchInput { longClick(point) }
        advanceUi(300)
        assertTrue("长按 '$text' 右侧空白后复制菜单应可用", toolbar.hasCopy)
        return toolbar.copySelection()
    }

    private fun listItemText(index: Int): String = "Bullet%02d sample word%02d".format(index, index)

    private fun markdownItemOf(index: Int, text: String): Pair<MarkdownList, MarkdownListItem> {
        val item =
            MarkdownListItem(
                start = index * 100,
                number = index,
                checked = null,
                blocks =
                    listOf(
                        MarkdownParagraph(
                            index * 100 + 2,
                            AnnotatedString(text),
                            emptyList(),
                        ),
                    ),
            )
        val list =
            MarkdownList(
                start = index * 100,
                ordered = false,
                loose = false,
                items = listOf(item),
            )
        return list to item
    }

    @Test
    fun rePlacedWrappedSelectableTextRemainsSelectableAcrossDragAndLongPress() {
        val toolbar = RecordingToolbarProvider()
        var placeMiddle by mutableStateOf(true)
        var clearSelection: (() -> Unit)? = null
        val paragraphA = "Paragraph A opening"
        val middleText = "Bullet middle item"
        val paragraphB = "Paragraph B closing"

        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(LocalTextContextMenuToolbarProvider provides toolbar) {
                ZetaTheme(darkTheme = false) {
                    TextSelectionContainer(modifier = Modifier.testTag("sel")) {
                        clearSelection = LocalClearTextSelection.current
                        Column(Modifier.fillMaxWidth()) {
                            SelectableText(paragraphA, TextStyle.Default)
                            Layout(
                                content = {
                                    Box { SelectableText(middleText, TextStyle.Default) }
                                },
                                modifier = Modifier.fillMaxWidth(),
                            ) { measurables, constraints ->
                                val placeable = measurables[0].measure(constraints)
                                layout(placeable.width, placeable.height) {
                                    if (placeMiddle) {
                                        placeable.place(0, 0)
                                    }
                                }
                            }
                            SelectableText(paragraphB, TextStyle.Default)
                        }
                    }
                }
            }
        }

        advanceUi()
        compose.onNodeWithText(middleText).assertIsDisplayed()

        compose.runOnUiThread { placeMiddle = false }
        advanceUi()

        compose.runOnUiThread { placeMiddle = true }
        advanceUi()
        compose.onNodeWithText(middleText).assertIsDisplayed()

        val dragCopied = dragCopy("sel", paragraphA, paragraphB, toolbar)
        assertTrue(
            "拖选 A->B 应包含重摆放后的中间块: $dragCopied",
            paragraphA in dragCopied && middleText in dragCopied && paragraphB in dragCopied,
        )

        compose.runOnUiThread { clearSelection?.invoke() }
        advanceUi(100)

        val directCopied = longPressCopy(middleText, toolbar)
        assertTrue(
            "直接长按重摆放后的中间块应复制到其内部词语: $directCopied",
            directCopied.isNotBlank() && directCopied.trim() in middleText,
        )

        compose.runOnUiThread { clearSelection?.invoke() }
        advanceUi(100)

        compose.onNodeWithText(paragraphA).performTouchInput { longClick(Offset(12f, 10f)) }
        advanceUi(300)
        val allCopied = toolbar.copySelection(selectAll = true)
        assertTrue(
            "全选复制应包含全部三段文字: $allCopied",
            paragraphA in allCopied && middleText in allCopied && paragraphB in allCopied,
        )
    }

    @Test
    fun lazyColumnListItemRemainsSelectableAfterScrollOffAndReturn() {
        val toolbar = RecordingToolbarProvider()
        lateinit var listState: LazyListState
        lateinit var scope: CoroutineScope
        var clearSelection: (() -> Unit)? = null
        val indices = (0..19).toList()

        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(LocalTextContextMenuToolbarProvider provides toolbar) {
                ZetaTheme(darkTheme = false) {
                    listState = remember { LazyListState() }
                    scope = rememberCoroutineScope()
                    val mdStyle = rememberMarkdownStyle(MarkdownTone.Answer)
                    TextSelectionContainer(
                        modifier = Modifier.testTag("sel"),
                        scrollsInternally = true,
                    ) {
                        clearSelection = LocalClearTextSelection.current
                        LazyColumn(
                            state = listState,
                            modifier = Modifier.width(360.dp).height(600.dp),
                        ) {
                            items(indices, key = { "item-$it" }) { i ->
                                val (mdList, mdItem) =
                                    remember(i) { markdownItemOf(i, listItemText(i)) }
                                Box(Modifier.fillMaxWidth().height(80.dp)) {
                                    ListItemRow(mdList, mdItem, MarkdownScope(mdStyle, null))
                                }
                            }
                        }
                    }
                }
            }
        }

        advanceUi()
        val targetItem = listItemText(1)
        val prevItem = listItemText(0)
        val nextItem = listItemText(2)

        repeat(12) {
            compose.runOnUiThread { scope.launch { listState.scrollBy(100f) } }
            advanceUi(16)
        }
        repeat(12) {
            compose.runOnUiThread { scope.launch { listState.scrollBy(-100f) } }
            advanceUi(16)
        }
        advanceUi(200)
        compose.onNodeWithText(targetItem).assertIsDisplayed()

        val dragAfterFrames = dragCopy("sel", prevItem, nextItem, toolbar)
        assertTrue(
            "逐帧往返滚动后拖选应包含回屏列表项 '$targetItem': $dragAfterFrames",
            prevItem in dragAfterFrames &&
                targetItem in dragAfterFrames &&
                nextItem in dragAfterFrames,
        )

        compose.runOnUiThread { clearSelection?.invoke() }
        advanceUi(100)

        val directAfterFrames = longPressCopy(targetItem, toolbar)
        assertTrue(
            "逐帧往返滚动后长按应命中 '$targetItem' 本身: $directAfterFrames",
            directAfterFrames.isNotBlank() && directAfterFrames.trim() in targetItem,
        )

        compose.runOnUiThread { clearSelection?.invoke() }
        advanceUi(100)

        compose.runOnUiThread { scope.launch { listState.scrollBy(600f) } }
        advanceUi(200)
        compose.runOnUiThread { scope.launch { listState.scrollBy(-600f) } }
        advanceUi(200)
        compose.runOnUiThread { scope.launch { listState.scrollBy(200f) } }
        advanceUi(200)
        compose.onNodeWithText(targetItem).assertIsDisplayed()

        val dragAfterJump = dragCopy("sel", targetItem, listItemText(3), toolbar)
        assertTrue(
            "大步滚离再回屏并微滚后拖选应包含 '$targetItem' 和 '${listItemText(2)}': $dragAfterJump",
            targetItem in dragAfterJump &&
                listItemText(2) in dragAfterJump &&
                listItemText(3) in dragAfterJump,
        )

        compose.runOnUiThread { clearSelection?.invoke() }
        advanceUi(100)

        val directAfterJump = longPressCopy(targetItem, toolbar)
        assertTrue(
            "大步滚离再回屏并微滚后长按应命中 '$targetItem' 本身: $directAfterJump",
            directAfterJump.isNotBlank() && directAfterJump.trim() in targetItem,
        )
    }

    @Test
    fun lazyColumnListItemsRemainSelectableAfterViewportShrinkAndRestore() {
        val toolbar = RecordingToolbarProvider()
        var viewportHeightDp by mutableIntStateOf(600)
        var clearSelection: (() -> Unit)? = null
        val indices = (0..19).toList()

        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(LocalTextContextMenuToolbarProvider provides toolbar) {
                ZetaTheme(darkTheme = false) {
                    val listState = remember { LazyListState() }
                    val mdStyle = rememberMarkdownStyle(MarkdownTone.Answer)
                    TextSelectionContainer(
                        modifier = Modifier.testTag("sel"),
                        scrollsInternally = true,
                    ) {
                        clearSelection = LocalClearTextSelection.current
                        LazyColumn(
                            state = listState,
                            modifier = Modifier.width(360.dp).height(viewportHeightDp.dp),
                        ) {
                            items(indices, key = { "item-$it" }) { i ->
                                val (mdList, mdItem) =
                                    remember(i) { markdownItemOf(i, listItemText(i)) }
                                Box(Modifier.fillMaxWidth().height(80.dp)) {
                                    ListItemRow(mdList, mdItem, MarkdownScope(mdStyle, null))
                                }
                            }
                        }
                    }
                }
            }
        }

        advanceUi()
        val returnedFirst = listItemText(4)
        val returnedSecond = listItemText(5)
        val returnedThird = listItemText(6)
        compose.onNodeWithText(returnedThird).assertIsDisplayed()

        compose.runOnUiThread { viewportHeightDp = 300 }
        advanceUi()

        compose.runOnUiThread { viewportHeightDp = 600 }
        advanceUi()
        compose.onNodeWithText(returnedFirst).assertIsDisplayed()
        compose.onNodeWithText(returnedSecond).assertIsDisplayed()
        compose.onNodeWithText(returnedThird).assertIsDisplayed()

        val dragCopied = dragCopy("sel", listItemText(3), returnedThird, toolbar)
        assertTrue(
            "视口缩小恢复后拖选应连续包含所有回屏底部项: $dragCopied",
            listItemText(3) in dragCopied &&
                returnedFirst in dragCopied &&
                returnedSecond in dragCopied &&
                returnedThird in dragCopied,
        )

        compose.runOnUiThread { clearSelection?.invoke() }
        advanceUi(100)

        val directCopied = longPressCopy(returnedSecond, toolbar)
        assertTrue(
            "视口缩小恢复后长按 '$returnedSecond' 应命中其本身: $directCopied",
            directCopied.isNotBlank() && directCopied.trim() in returnedSecond,
        )
    }

    @Test
    fun offscreenUnplacedItemDoesNotShiftLongPressSelectionOnVisibleItems() {
        val toolbar = RecordingToolbarProvider()
        lateinit var listState: LazyListState
        lateinit var scope: CoroutineScope
        val indices = (0..19).toList()

        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(LocalTextContextMenuToolbarProvider provides toolbar) {
                ZetaTheme(darkTheme = false) {
                    listState = remember { LazyListState() }
                    scope = rememberCoroutineScope()
                    val mdStyle = rememberMarkdownStyle(MarkdownTone.Answer)
                    TextSelectionContainer(
                        modifier = Modifier.testTag("sel"),
                        scrollsInternally = true,
                    ) {
                        LazyColumn(
                            state = listState,
                            modifier = Modifier.width(360.dp).height(600.dp),
                        ) {
                            items(indices, key = { "item-$it" }) { i ->
                                val (mdList, mdItem) =
                                    remember(i) { markdownItemOf(i, listItemText(i)) }
                                Box(Modifier.fillMaxWidth().height(80.dp)) {
                                    ListItemRow(mdList, mdItem, MarkdownScope(mdStyle, null))
                                }
                            }
                        }
                    }
                }
            }
        }

        advanceUi()
        compose.runOnUiThread { scope.launch { listState.scrollBy(600f) } }
        advanceUi()

        val visibleTarget = listItemText(3)
        compose.onNodeWithText(visibleTarget).assertIsDisplayed()

        val copied = longPressRightBlankCopy("sel", visibleTarget, toolbar)
        assertTrue(
            "上方离屏未摆放项不应偏移可见项 '$visibleTarget' 的长按兜底选区: $copied",
            copied.isNotBlank() && copied.trim() in visibleTarget,
        )
    }
}
