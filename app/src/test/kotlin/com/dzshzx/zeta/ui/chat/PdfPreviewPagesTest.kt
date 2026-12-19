package com.dzshzx.zeta.ui.chat

import android.graphics.Bitmap
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.rememberScrollState
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import java.io.File
import java.util.BitSet
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeoutOrNull
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode

private const val PORTRAIT = 0.7f
private const val LANDSCAPE = 1.4f

/** 首页竖版、其余横竖相间的假文档；除第一页外，量尺寸要等 [mayMeasure]。 */
private class MixedPages(override val pageCount: Int, ready: Boolean = false) : PdfPageSource {
    val mayMeasure = CountDownLatch(if (ready) 0 else 1)
    val measuring = CountDownLatch(1)
    val measured = CopyOnWriteArrayList<Int>()
    val closes = AtomicInteger()
    private val open = AtomicInteger()

    private inline fun <T> page(block: () -> T): T {
        check(closes.get() == 0) { "关闭后还在读" }
        check(open.incrementAndGet() == 1) { "同时打开了两页" }
        try {
            return block()
        } finally {
            open.decrementAndGet()
        }
    }

    override fun ratio(page: Int): Float = page {
        if (page > 0) {
            measuring.countDown()
            check(mayMeasure.await(20, TimeUnit.SECONDS))
        }
        measured += page
        if (page % 2 == 0) PORTRAIT else LANDSCAPE
    }

    override fun render(page: Int, widthPx: Int): Bitmap = page {
        Bitmap.createBitmap(1, 1, Bitmap.Config.ARGB_8888)
    }

    override fun close() {
        closes.incrementAndGet()
    }
}

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class PdfPreviewPagesTest : ComposeUiTest() {
    private val file = File("/nonexistent/mixed.pdf")

    private fun show(session: PdfRenderSession, list: LazyListState) {
        compose.setContent {
            ZetaTheme {
                PdfPagesViewport(session, list, rememberScrollState(), PaddingValues())
            }
        }
    }

    private fun LazyListState.top(page: Int) =
        layoutInfo.visibleItemsInfo.firstOrNull { it.index == page }?.offset

    @Test
    fun openingMeasuresOnlyTheFirstPage() {
        val pages = MixedPages(500)
        val session = PdfRenderSession(file, pages)
        assertEquals(listOf(0), pages.measured.toList())
        assertEquals(PORTRAIT, session.ratio(499))
        assertEquals(0, PdfRenderSession(file, MixedPages(0)).pageCount)
    }

    /** 上沿切着的那一页量到了真实尺寸，变矮或变高都不挪动它后面的页。 */
    @Test
    fun measuringThePageUnderTheTopEdgeKeepsFollowingPagesInPlace() {
        val session = PdfRenderSession(file, MixedPages(40))
        val list = LazyListState()
        show(session, list)
        val cases =
            listOf(
                Triple(11, 300, LANDSCAPE),
                Triple(14, 900, LANDSCAPE),
                Triple(17, 200, 0.5f),
                Triple(20, 1500, 0.5f),
            )
        for ((page, offset, ratio) in cases) {
            compose.runOnIdle { runBlocking { list.scrollToItem(page, offset) } }
            compose.waitForIdle()
            val before = checkNotNull(list.top(page + 1))
            compose.runOnIdle {
                list.applyPageRatio(session, page, ratio, pageWidth(session, list, page))
            }
            compose.waitForIdle()
            assertEquals("第 $page 页 → $ratio", before, list.top(page + 1))
        }
    }

    /** 排版用的页宽：由当前高度反推。 */
    private fun pageWidth(session: PdfRenderSession, list: LazyListState, page: Int): Int {
        val item = list.layoutInfo.visibleItemsInfo.first { it.index == page }
        return Math.round(item.size * session.ratio(page))
    }

    /** 整页流程：先按首页尺寸排出来，从当前位置往两头量完，滚动位置不跳，惯性滑动不被打断。 */
    @Test
    fun backgroundMeasuringConvergesWithoutJumping() {
        val pages = MixedPages(60)
        val session = PdfRenderSession(file, pages)
        val list = LazyListState(firstVisibleItemIndex = 31, firstVisibleItemScrollOffset = 400)
        show(session, list)
        assertTrue(pages.measuring.await(20, TimeUnit.SECONDS))
        compose.waitForIdle()
        val before = checkNotNull(list.top(32))

        pages.mayMeasure.countDown()
        awaitUi { pages.measured.size == 60 && session.ratio(59) == LANDSCAPE }
        compose.waitForIdle()
        assertEquals(before, list.top(32))
        assertEquals(setOf(31, 32, 30, 33), pages.measured.toList().subList(1, 5).toSet())
        assertEquals((0 until 60).toSet(), pages.measured.toSet())
        assertEquals(LANDSCAPE, session.ratio(1))
    }

    @Test
    fun correctionDoesNotCancelAnOngoingScroll() {
        val session = PdfRenderSession(file, MixedPages(40))
        val list = LazyListState(firstVisibleItemIndex = 11, firstVisibleItemScrollOffset = 300)
        show(session, list)
        compose.waitForIdle()
        val scroll = kotlinx.coroutines.CoroutineScope(Dispatchers.Unconfined)
        var finished = false
        compose.runOnIdle {
            scroll.launch {
                list.scroll {
                    list.applyPageRatio(session, 11, LANDSCAPE, pageWidth(session, list, 11))
                    scrollBy(10f)
                    finished = true
                }
            }
        }
        assertTrue(finished)
    }

    @Test
    fun closeWaitsForMeasuringAndLaterRequestsFindNothing() = runBlocking {
        val pages = MixedPages(10)
        val session = PdfRenderSession(file, pages)
        val measuring = async(Dispatchers.IO) { session.measure(listOf(1, 2)) }
        assertTrue(pages.measuring.await(20, TimeUnit.SECONDS))
        val closing = async(Dispatchers.IO) { session.close() }

        assertNull("测量还没结束不得关闭", withTimeoutOrNull(50) { closing.join() })
        pages.mayMeasure.countDown()
        assertEquals(listOf(LANDSCAPE, PORTRAIT), measuring.await())
        closing.await()
        session.close()
        assertEquals(1, pages.closes.get())
        assertNull(session.measure(listOf(3)))
        assertNull(session.renderPage(3, 200))
    }

    @Test
    fun unmeasuredPagesComeNearestFirst() {
        val measured = BitSet().apply { set(0) }
        assertEquals(listOf(5, 6, 4, 7), nearestUnmeasuredPages(measured, 10, 5, 4))
        measured.set(4, 8)
        assertEquals(listOf(3, 8, 2, 9, 1), nearestUnmeasuredPages(measured, 10, 5, 9))
        assertEquals(listOf(1, 2), nearestUnmeasuredPages(measured, 10, 0, 2))
        measured.set(0, 10)
        assertEquals(emptyList<Int>(), nearestUnmeasuredPages(measured, 10, 9, 4))
    }
}
