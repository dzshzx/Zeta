package com.dzshzx.zeta.assistant

import androidx.compose.runtime.MonotonicFrameClock
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AssistantSheetTest {
    private val metrics =
        SheetMetrics(
            base = 300f,
            dismiss = 96f,
            handoff = 24f,
            maxLift = 40f,
            tolerance = 6f,
            slack = 12f,
        )

    private fun openSheet(): SheetState =
        SheetState(metrics).apply {
            room = 1200
            panel = 500
            frame = 300
            show()
            settle(this)
        }

    private fun settle(sheet: SheetState) {
        var now = 0L
        val clock =
            object : MonotonicFrameClock {
                override suspend fun <R> withFrameNanos(onFrame: (Long) -> R): R {
                    now += 16_000_000L
                    return onFrame(now)
                }
            }
        runBlocking(clock) { sheet.follow(sheet.target) }
    }

    @Test
    fun stopsFollowEta() {
        val stops = SheetStops.of(base = 300f, grown = 500f, max = 1000f)
        assertEquals(300f, stops.lowest)
        assertEquals(300f + 700f * 0.58f, stops.medium, 0.01f)
        assertEquals(300f, stops.nearest(100f))
        assertEquals(stops.medium, stops.nearest(650f), 0.01f)
        assertEquals(1000f, stops.nearest(950f))
        assertEquals(200f, SheetStops.of(base = 300f, grown = 200f, max = 1000f).lowest)
        val short = SheetStops.of(base = 300f, grown = 300f, max = 250f)
        assertEquals(250f, short.base)
        assertEquals(250f, short.lowest)
    }

    @Test
    fun opensAtBaseHeightAndOnlyGrows() {
        val sheet = openSheet()
        assertEquals(300f, sheet.target)
        assertEquals(300f, sheet.height, 0.5f)
        assertEquals(1000f, sheet.max)
        sheet.viewport = 200
        sheet.content = 80
        assertEquals(300f, sheet.wanted())
        sheet.content = 400
        assertEquals(300f - 200f + 400f + 12f, sheet.wanted())
        sheet.grow(sheet.wanted()!!)
        assertEquals(512f, sheet.target)
        sheet.content = 5000
        sheet.grow(sheet.wanted()!!)
        assertEquals(1000f, sheet.target)
        sheet.grow(400f)
        assertEquals(1000f, sheet.target)
    }

    @Test
    fun draggingStopsAutoExpandAndSettlesToNearestStop() {
        val sheet = openSheet()
        sheet.startDrag()
        assertFalse(sheet.autoExpand)
        sheet.dragBy(-380f, allowHandoff = true)
        assertEquals(680f, sheet.height)
        assertEquals(SheetRelease.Settle(sheet.stops.medium), sheet.finishDrag(true, true))
        sheet.viewport = 100
        sheet.content = 5000
        assertNull(sheet.wanted())
    }

    @Test
    fun dismissNeedsPullBelowLowestStop() {
        val sheet = openSheet()
        sheet.startDrag()
        sheet.dragBy(80f, allowHandoff = false)
        assertEquals(300f, sheet.height)
        assertEquals(80f * 0.28f, sheet.rubber, 0.01f)
        assertEquals(SheetRelease.Settle(300f), sheet.finishDrag(true, false))
        sheet.startDrag()
        sheet.dragBy(100f, allowHandoff = false)
        assertEquals(SheetRelease.Dismiss, sheet.finishDrag(true, false))
        sheet.startDrag()
        sheet.dragBy(200f, allowHandoff = false)
        assertEquals(SheetRelease.Settle(300f), sheet.finishDrag(false, false))
    }

    @Test
    fun handoffOnlyFromHandleAtTheTop() {
        val sheet = openSheet()
        sheet.startDrag()
        sheet.dragBy(-710f, allowHandoff = true)
        assertEquals(1000f, sheet.height)
        assertFalse(sheet.handoffReady)
        assertTrue(sheet.handoffProgress > HandoffHintProgress)
        sheet.dragBy(-20f, allowHandoff = true)
        assertTrue(sheet.handoffReady)
        assertEquals(-(30f * 0.36f), sheet.rubber, 0.01f)
        assertEquals(SheetRelease.Handoff, sheet.finishDrag(true, true))
        sheet.startDrag()
        sheet.dragBy(-500f, allowHandoff = true)
        assertEquals(-40f, sheet.rubber)
        sheet.finishDrag(false, true)
        sheet.startDrag()
        sheet.dragBy(-500f, allowHandoff = false)
        assertEquals(0f, sheet.handoffProgress)
        assertEquals(SheetRelease.Settle(1000f), sheet.finishDrag(true, false))
    }

    @Test
    fun replyAreaDragClaimsOnlyWhenTheSheetCanMove() {
        val sheet = openSheet()
        assertTrue(sheet.claims(-10f, listAtTop = false))
        assertTrue(sheet.claims(10f, listAtTop = true))
        assertFalse(sheet.claims(10f, listAtTop = false))
        sheet.startDrag()
        sheet.dragBy(-1000f, allowHandoff = false)
        sheet.finishDrag(true, false)
        assertFalse(sheet.claims(-10f, listAtTop = true))
    }

    @Test
    fun estimateContentHeightHandlesEmptyFitOverflowAndBottom() {
        assertEquals(
            18,
            estimateLazyContentHeight(
                totalItemsCount = 0,
                firstVisibleIndex = 0,
                firstVisibleOffset = 0,
                lastVisibleIndex = -1,
                visibleCount = 0,
                maxVisibleBottom = 0,
                beforeContentPadding = 6,
                afterContentPadding = 12,
                canScrollBackward = false,
                canScrollForward = false,
                viewport = 300,
                tolerance = 6f,
            ),
        )
        assertEquals(
            198,
            estimateLazyContentHeight(
                totalItemsCount = 2,
                firstVisibleIndex = 0,
                firstVisibleOffset = 0,
                lastVisibleIndex = 1,
                visibleCount = 2,
                maxVisibleBottom = 180,
                beforeContentPadding = 6,
                afterContentPadding = 12,
                canScrollBackward = false,
                canScrollForward = false,
                viewport = 300,
                tolerance = 6f,
            ),
        )
        val slightOverflow =
            estimateLazyContentHeight(
                totalItemsCount = 3,
                firstVisibleIndex = 0,
                firstVisibleOffset = 0,
                lastVisibleIndex = 2,
                visibleCount = 3,
                maxVisibleBottom = 302,
                beforeContentPadding = 2,
                afterContentPadding = 8,
                canScrollBackward = false,
                canScrollForward = true,
                viewport = 300,
                tolerance = 6f,
            )!!
        assertTrue("溢出时应保证高于 viewport + tolerance：$slightOverflow", slightOverflow >= 307)
        val manyItemsOverflow =
            estimateLazyContentHeight(
                totalItemsCount = 30,
                firstVisibleIndex = 0,
                firstVisibleOffset = 0,
                lastVisibleIndex = 4,
                visibleCount = 5,
                maxVisibleBottom = 320,
                beforeContentPadding = 2,
                afterContentPadding = 8,
                canScrollBackward = false,
                canScrollForward = true,
                viewport = 300,
                tolerance = 6f,
            )!!
        assertTrue("多屏外项应估算为足够大的总高：$manyItemsOverflow", manyItemsOverflow > 1500)
        // 单项或首项仍在视口内且贴底时应返回包含 beforeContentPadding 的精确总高
        assertEquals(
            422,
            estimateLazyContentHeight(
                totalItemsCount = 1,
                firstVisibleIndex = 0,
                firstVisibleOffset = -120,
                lastVisibleIndex = 0,
                visibleCount = 1,
                maxVisibleBottom = 292,
                beforeContentPadding = 2,
                afterContentPadding = 8,
                canScrollBackward = true,
                canScrollForward = false,
                viewport = 300,
                tolerance = 6f,
            ),
        )
        // 流式贴底（canScrollBackward && !canScrollForward 且上方有多屏隐藏项）时仍应估算足够高的总高让面板长高
        val pinnedAtBottom =
            estimateLazyContentHeight(
                totalItemsCount = 30,
                firstVisibleIndex = 25,
                firstVisibleOffset = -40,
                lastVisibleIndex = 29,
                visibleCount = 5,
                maxVisibleBottom = 292,
                beforeContentPadding = 2,
                afterContentPadding = 8,
                canScrollBackward = true,
                canScrollForward = false,
                viewport = 300,
                tolerance = 6f,
            )!!
        assertTrue("贴底时也应按上方隐藏项估算总高：$pinnedAtBottom", pinnedAtBottom > 1500)
    }
}
