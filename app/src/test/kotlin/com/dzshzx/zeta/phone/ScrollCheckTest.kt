package com.dzshzx.zeta.phone

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ScrollCheckTest {
    private val forward = 0x1000
    private val backward = 0x2000
    private val scrollUp = android.R.id.accessibilityActionScrollUp
    private val scrollDown = android.R.id.accessibilityActionScrollDown
    private val scrollLeft = android.R.id.accessibilityActionScrollLeft
    private val scrollRight = android.R.id.accessibilityActionScrollRight
    private val pageDown = android.R.id.accessibilityActionPageDown

    @Test
    fun parsesDirectionAndAmount() {
        assertEquals(ScrollDirection.DOWN, ScrollDirection.parse(" Down "))
        assertNull(ScrollDirection.parse("sideways"))
        assertNull(ScrollDirection.parse(null))
        assertEquals(ScrollAmount.PAGE, ScrollAmount.parse(null))
        assertEquals(ScrollAmount.SMALL, ScrollAmount.parse("SMALL"))
        assertNull(ScrollAmount.parse("half"))
    }

    @Test
    fun picksExactThenPageThenLegacyAction() {
        assertEquals(
            scrollDown,
            ScrollPlan.action(setOf(scrollDown, pageDown, forward), ScrollDirection.DOWN),
        )
        assertEquals(pageDown, ScrollPlan.action(setOf(pageDown, forward), ScrollDirection.DOWN))
        assertEquals(forward, ScrollPlan.action(setOf(forward, backward), ScrollDirection.DOWN))
        assertEquals(backward, ScrollPlan.action(setOf(forward, backward), ScrollDirection.UP))
        assertNull(ScrollPlan.action(emptySet(), ScrollDirection.DOWN))
    }

    @Test
    fun legacyActionsFollowTheListAxis() {
        assertEquals(
            forward,
            ScrollPlan.action(
                setOf(forward),
                ScrollDirection.RIGHT,
                axisHint = ScrollAxisHint.HORIZONTAL,
            ),
        )
        assertNull(
            ScrollPlan.action(
                setOf(forward),
                ScrollDirection.DOWN,
                axisHint = ScrollAxisHint.HORIZONTAL,
            ),
        )
        assertNull(ScrollPlan.action(setOf(forward), ScrollDirection.RIGHT))
        assertNull(ScrollPlan.action(setOf(forward, scrollRight), ScrollDirection.DOWN))
    }

    @Test
    fun threeStateAxisHintProbesViewPager2ChildRecyclerAndExcludesLegacyPagers() {
        // 传统 ViewPager 与 HorizontalScrollView 明确判横向
        assertEquals(
            ScrollAxisHint.HORIZONTAL,
            ScrollPlan.axisHintFromMetadata(
                className = "androidx.viewpager.widget.ViewPager",
                actions = setOf(forward, backward),
            ),
        )
        assertEquals(
            ScrollAxisHint.HORIZONTAL,
            ScrollPlan.axisHintFromMetadata(
                className = "android.widget.HorizontalScrollView",
                actions = setOf(forward),
            ),
        )

        // 抖音竖屏短视频 ViewPager2：1 层子 RecyclerView 报竖向 CollectionInfo 或竖向动作 → VERTICAL
        assertEquals(
            ScrollAxisHint.VERTICAL,
            ScrollPlan.axisHintFromMetadata(
                className = "androidx.viewpager2.widget.ViewPager2",
                actions = setOf(forward, backward),
                childRecyclerRowCount = 20,
                childRecyclerColumnCount = 1,
            ),
        )
        assertEquals(
            ScrollAxisHint.VERTICAL,
            ScrollPlan.axisHintFromMetadata(
                className = "androidx.viewpager2.widget.ViewPager2",
                actions = setOf(forward),
                childRecyclerActions = setOf(scrollDown, scrollUp),
            ),
        )

        // 横向 ViewPager2：1 层子 RecyclerView 报横向 CollectionInfo → HORIZONTAL
        assertEquals(
            ScrollAxisHint.HORIZONTAL,
            ScrollPlan.axisHintFromMetadata(
                className = "androidx.viewpager2.widget.ViewPager2",
                actions = setOf(forward, backward),
                childRecyclerRowCount = 1,
                childRecyclerColumnCount = 5,
            ),
        )

        // 信息不足的 ViewPager2 不再一刀切判横向，保持 UNKNOWN（允许竖滑）
        assertEquals(
            ScrollAxisHint.UNKNOWN,
            ScrollPlan.axisHintFromMetadata(
                className = "androidx.viewpager2.widget.ViewPager2",
                actions = setOf(forward, backward),
            ),
        )
        assertEquals(
            forward,
            ScrollPlan.action(
                setOf(forward),
                ScrollDirection.DOWN,
                axisHint = ScrollAxisHint.UNKNOWN,
            ),
        )
    }

    @Test
    fun otherAxisOnlyIsRefused() {
        assertTrue(ScrollPlan.onlyOtherAxis(setOf(scrollLeft, scrollRight), ScrollDirection.DOWN))
        assertFalse(ScrollPlan.onlyOtherAxis(setOf(scrollLeft, scrollDown), ScrollDirection.DOWN))
        assertFalse(ScrollPlan.onlyOtherAxis(setOf(forward), ScrollDirection.LEFT))
        assertTrue(
            ScrollPlan.onlyOtherAxis(
                setOf(forward),
                ScrollDirection.DOWN,
                axisHint = ScrollAxisHint.HORIZONTAL,
            ),
        )
        assertTrue(
            ScrollPlan.onlyOtherAxis(
                setOf(forward),
                ScrollDirection.LEFT,
                axisHint = ScrollAxisHint.VERTICAL,
            ),
        )
        assertNull(ScrollPlan.action(setOf(scrollLeft, scrollRight), ScrollDirection.DOWN))
    }

    @Test
    fun boundaryFromReportedActions() {
        assertEquals(false, ScrollPlan.canScroll(setOf(backward), ScrollDirection.DOWN))
        assertEquals(false, ScrollPlan.canScroll(setOf(scrollUp), ScrollDirection.DOWN))
        assertEquals(true, ScrollPlan.canScroll(setOf(forward, backward), ScrollDirection.DOWN))
        assertEquals(true, ScrollPlan.canScroll(setOf(scrollUp), ScrollDirection.UP))
        assertNull(ScrollPlan.canScroll(emptySet(), ScrollDirection.DOWN))
        assertNull(ScrollPlan.canScroll(setOf(scrollLeft), ScrollDirection.DOWN))
    }

    @Test
    fun supportRankLooksAtTheWholeAxis() {
        assertEquals(4, ScrollPlan.supportRank(setOf(scrollUp), ScrollDirection.DOWN))
        assertEquals(3, ScrollPlan.supportRank(setOf(pageDown), ScrollDirection.UP))
        assertEquals(2, ScrollPlan.supportRank(setOf(backward), ScrollDirection.DOWN))
        assertEquals(0, ScrollPlan.supportRank(setOf(scrollLeft), ScrollDirection.DOWN))
        assertEquals(
            0,
            ScrollPlan.supportRank(
                setOf(forward),
                ScrollDirection.DOWN,
                axisHint = ScrollAxisHint.HORIZONTAL,
            ),
        )
    }

    @Test
    fun bestUsesPrimaryThresholdDirectionSupportAndEmptyShellPenalty() {
        val screenArea = 1000L

        // 空壳降权：100% 面积空壳让位于 30% 面积有内容列表
        assertEquals(
            "空壳必须降权给有可见内容的真实列表",
            1,
            ScrollPlan.best(
                listOf(
                    ScrollCandidate(1000, supports = 4, depth = 1, can = true, hasContent = false),
                    ScrollCandidate(300, supports = 2, depth = 3, can = true, hasContent = true),
                ),
                screenArea = screenArea,
            ),
        )

        // B 站半屏评论区场景：满足 ≥20% 主体门槛时，精确方向支持度优先于外层大面积弱支持壳
        assertEquals(
            "45% 半屏评论区（supports=4）应胜过 100% 外层（supports=2）",
            1,
            ScrollPlan.best(
                listOf(
                    ScrollCandidate(1000, supports = 2, depth = 1, can = true, hasContent = true),
                    ScrollCandidate(450, supports = 4, depth = 4, can = true, hasContent = true),
                ),
                screenArea = screenArea,
            ),
        )

        // 20% 主体门槛：低于 20% 的边缘小列表不得抢占主体列表
        assertEquals(
            "15% 边缘小控件不得压过主体列表",
            0,
            ScrollPlan.best(
                listOf(
                    ScrollCandidate(1000, supports = 2, depth = 1, can = false, hasContent = true),
                    ScrollCandidate(150, supports = 4, depth = 5, can = true, hasContent = true),
                ),
                screenArea = screenArea,
            ),
        )

        // 20% 精确边界：刚满 20% 且可滚的内层可承接已到底的外层
        assertEquals(
            "满 20% 且仍可滚的内层列表应接替已到底的外层",
            1,
            ScrollPlan.best(
                listOf(
                    ScrollCandidate(1000, supports = 4, depth = 1, can = false, hasContent = true),
                    ScrollCandidate(200, supports = 2, depth = 3, can = true, hasContent = true),
                ),
                screenArea = screenArea,
            ),
        )

        // 同档下按面积再按深度决胜
        assertEquals(
            1,
            ScrollPlan.best(
                listOf(
                    ScrollCandidate(400, supports = 4, depth = 5, can = true),
                    ScrollCandidate(800, supports = 4, depth = 2, can = true),
                ),
                screenArea = screenArea,
            ),
        )
        assertEquals(
            1,
            ScrollPlan.best(
                listOf(
                    ScrollCandidate(800, supports = 4, depth = 1, can = true),
                    ScrollCandidate(800, supports = 4, depth = 5, can = true),
                ),
                screenArea = screenArea,
            ),
        )
        assertNull(ScrollPlan.best(emptyList()))
    }

    @Test
    fun nearestSkipsOtherAxisAndExhaustedLayers() {
        val carousel = ScrollOption(supports = 0, can = null)
        val exhausted = ScrollOption(supports = 4, can = false)
        val list = ScrollOption(supports = 2, can = true)
        val unknown = ScrollOption(supports = 0, can = null, silent = true)
        assertEquals("横着的轮播外面是竖列表", 1, ScrollPlan.nearest(listOf(carousel, list)))
        assertEquals("里层到头轮到外层", 1, ScrollPlan.nearest(listOf(exhausted, list)))
        assertEquals("点名的就是它，到头也不往外找", 0, ScrollPlan.nearest(listOf(exhausted, list), self = true))
        assertEquals("点名的是横轮播，照样找竖的", 1, ScrollPlan.nearest(listOf(carousel, list), self = true))
        assertEquals("都到头了滚最里层，由它报到头", 0, ScrollPlan.nearest(listOf(exhausted, exhausted)))
        assertEquals("走向不明的也试", 1, ScrollPlan.nearest(listOf(exhausted, unknown)))
        assertEquals("都不在这条轴上：留给调用方说明", 0, ScrollPlan.nearest(listOf(carousel)))
        assertNull(ScrollPlan.nearest(emptyList()))
    }

    @Test
    fun strokeMovesFingerAgainstContent() {
        val area = Box(0, 100, 1000, 1101)
        assertEquals(
            Stroke(499, 900, 499, 300),
            ScrollPlan.stroke(area, ScrollDirection.DOWN, ScrollAmount.PAGE),
        )
        assertEquals(
            Stroke(499, 300, 499, 900),
            ScrollPlan.stroke(area, ScrollDirection.UP, ScrollAmount.PAGE),
        )
        val small = ScrollPlan.stroke(area, ScrollDirection.DOWN, ScrollAmount.SMALL)!!
        assertTrue(small.y1 - small.y2 in 200..260)
        val wide = Box(0, 0, 1001, 400)
        assertEquals(
            Stroke(200, 199, 800, 199),
            ScrollPlan.stroke(wide, ScrollDirection.LEFT, ScrollAmount.PAGE),
        )
        assertNull(ScrollPlan.stroke(Box(0, 0, 1000, 30), ScrollDirection.DOWN, ScrollAmount.PAGE))
    }

    @Test
    fun boxHelpers() {
        assertEquals(Box(50, 50, 100, 100), Box(0, 0, 100, 100).intersect(Box(50, 50, 200, 200)))
        assertTrue(Box(0, 0, 10, 10).intersect(Box(20, 20, 30, 30)).isEmpty)
        assertEquals(Box(10, 15, 90, 85), Box(0, 0, 100, 100).inset(0.1f, 0.15f))
    }

    private fun anchors(vararg items: Pair<String, Int>) = items.map { (key, y) ->
        Anchor(key, 100, y)
    }

    @Test
    fun consistentMotionIsMeasured() {
        val before = anchors("title" to 50, "a" to 300, "b" to 500, "c" to 700)
        val after = anchors("title" to 50, "a" to 100, "b" to 300, "c" to 500, "d" to 700)
        assertEquals(
            ScrollResult.Moved(200),
            ScrollCheck.compare(before, after, ScrollDirection.DOWN),
        )
        assertEquals(
            ScrollResult.Backward(200),
            ScrollCheck.compare(before, after, ScrollDirection.UP),
        )
    }

    @Test
    fun replacedContentCountsAsChanged() {
        val before = anchors("title" to 50, "a" to 300, "b" to 500)
        val after = anchors("title" to 50, "x" to 300, "y" to 500)
        assertEquals(ScrollResult.Changed, ScrollCheck.compare(before, after, ScrollDirection.DOWN))
    }

    @Test
    fun identicalContentIsStill() {
        val before = anchors("a" to 300, "b" to 500)
        assertEquals(ScrollResult.Still, ScrollCheck.compare(before, before, ScrollDirection.DOWN))
        assertEquals(
            ScrollResult.Still,
            ScrollCheck.compare(before, anchors("a" to 301, "b" to 500), ScrollDirection.DOWN),
        )
        assertEquals(
            ScrollResult.Unknown,
            ScrollCheck.compare(emptyList(), emptyList(), ScrollDirection.DOWN),
        )
    }

    @Test
    fun duplicateKeysAndOutliersAreIgnored() {
        val before =
            anchors("icon" to 100, "icon" to 200, "a" to 300, "b" to 500, "c" to 700, "ad" to 900)
        val after =
            anchors("icon" to 400, "icon" to 600, "a" to 150, "b" to 350, "c" to 550, "ad" to 1200)
        assertEquals(
            ScrollResult.Moved(150),
            ScrollCheck.compare(before, after, ScrollDirection.DOWN),
        )
    }

    @Test
    fun horizontalUsesX() {
        val before = listOf(Anchor("a", 100, 10), Anchor("b", 400, 10))
        val after = listOf(Anchor("a", 600, 10), Anchor("b", 900, 10))
        assertEquals(
            ScrollResult.Moved(500),
            ScrollCheck.compare(before, after, ScrollDirection.LEFT),
        )
    }

    @Test
    fun summaryTellsMovedAndEnd() {
        assertEquals(
            "向下滚了约 200 像素（物理像素），已经到底了",
            scrollSummary(ScrollResult.Moved(200), true, ScrollDirection.DOWN),
        )
        assertEquals(
            "向上滚动了，换了一屏内容",
            scrollSummary(ScrollResult.Changed, null, ScrollDirection.UP),
        )
        assertEquals(
            "没有滚动：已经到顶了",
            scrollSummary(ScrollResult.Still, true, ScrollDirection.UP),
        )
        assertTrue(
            scrollSummary(ScrollResult.Still, null, ScrollDirection.DOWN)
                .startsWith("没有滚动：这里可能不能向下滚"),
        )
    }

    @Test
    fun nestedScrollEventAttributionRequiresAtLeastHalfOverlapAndSameAxis() {
        val container = Box(0, 1000, 1000, 2000) // 1000x1000
        val innerNested = Box(0, 1200, 1000, 1900) // 完全落入容器内 → 100% >= 50%
        val exactHalfOverlap = Box(0, 500, 1000, 1500) // 交集 500x1000 / min(1000x1000) = 50%
        val belowHalfOverlap = Box(0, 500, 1000, 1490) // 交集 490 / 990 < 50%
        val disjointBanner = Box(0, 0, 1000, 300)

        assertTrue(ScrollCheck.overlapsAtLeastHalf(innerNested, container))
        assertTrue(ScrollCheck.overlapsAtLeastHalf(exactHalfOverlap, container))
        assertFalse(ScrollCheck.overlapsAtLeastHalf(belowHalfOverlap, container))
        assertFalse(ScrollCheck.overlapsAtLeastHalf(disjointBanner, container))

        // 仅无关横幅滚动不得归属
        assertEquals(
            ScrollResult.Still,
            ScrollCheck.resolveWithEvents(
                compared = ScrollResult.Still,
                events = listOf(ScrollEventSample(disjointBanner, deltaX = 0, deltaY = 400)),
                containerBox = container,
                direction = ScrollDirection.DOWN,
            ),
        )

        // 重叠不足 50% 不得归属
        assertEquals(
            ScrollResult.Still,
            ScrollCheck.resolveWithEvents(
                compared = ScrollResult.Still,
                events = listOf(ScrollEventSample(belowHalfOverlap, deltaX = 0, deltaY = 400)),
                containerBox = container,
                direction = ScrollDirection.DOWN,
            ),
        )

        // 严格另一条轴的嵌套滚动事件（例如竖列表内自动横滚公告栏）不得归属
        assertEquals(
            ScrollResult.Still,
            ScrollCheck.resolveWithEvents(
                compared = ScrollResult.Still,
                events = listOf(ScrollEventSample(innerNested, deltaX = 240, deltaY = 0)),
                containerBox = container,
                direction = ScrollDirection.DOWN,
            ),
        )

        // 嵌套内层列表（≥50% 重叠 + 同轴正向增量）正确归属为 Moved
        assertEquals(
            ScrollResult.Moved(350),
            ScrollCheck.resolveWithEvents(
                compared = ScrollResult.Still,
                events =
                    listOf(
                        ScrollEventSample(disjointBanner, deltaX = 0, deltaY = 900),
                        ScrollEventSample(innerNested, deltaX = 0, deltaY = 350),
                    ),
                containerBox = container,
                direction = ScrollDirection.DOWN,
            ),
        )

        // 无像素增量的同轴 TYPE_VIEW_SCROLLED 归属为 Changed
        assertEquals(
            ScrollResult.Changed,
            ScrollCheck.resolveWithEvents(
                compared = ScrollResult.Unknown,
                events = listOf(ScrollEventSample(innerNested, deltaX = 0, deltaY = 0)),
                containerBox = container,
                direction = ScrollDirection.DOWN,
            ),
        )

        // DOM 比对已测出明确位移时保留 DOM 结果
        assertEquals(
            ScrollResult.Moved(120),
            ScrollCheck.resolveWithEvents(
                compared = ScrollResult.Moved(120),
                events = listOf(ScrollEventSample(innerNested, deltaX = 0, deltaY = 500)),
                containerBox = container,
                direction = ScrollDirection.DOWN,
            ),
        )
    }

    @Test
    fun normalizesUnsetMinusOneScrollDeltaSentinel() {
        val container = Box(0, 0, 1000, 2000)
        assertEquals(0, ScrollCheck.normalizeDelta(-1))
        assertEquals(120, ScrollCheck.normalizeDelta(120))
        assertEquals(-120, ScrollCheck.normalizeDelta(-120))

        // (-1, -1) 未设置哨兵不得被误判为 Backward(1) / Moved(1)
        assertEquals(
            ScrollResult.Changed,
            ScrollCheck.resolveWithEvents(
                compared = ScrollResult.Still,
                events = listOf(ScrollEventSample(container, deltaX = -1, deltaY = -1)),
                containerBox = container,
                direction = ScrollDirection.DOWN,
            ),
        )

        // 竖向滚动时 deltaY=-1（未设置）且 deltaX=240 应按正交轴过滤
        assertEquals(
            ScrollResult.Still,
            ScrollCheck.resolveWithEvents(
                compared = ScrollResult.Still,
                events = listOf(ScrollEventSample(container, deltaX = 240, deltaY = -1)),
                containerBox = container,
                direction = ScrollDirection.DOWN,
            ),
        )

        // 横向滚动时 deltaX=-1（未设置）且 deltaY=300 应按正交轴过滤
        assertEquals(
            ScrollResult.Still,
            ScrollCheck.resolveWithEvents(
                compared = ScrollResult.Still,
                events = listOf(ScrollEventSample(container, deltaX = -1, deltaY = 300)),
                containerBox = container,
                direction = ScrollDirection.RIGHT,
            ),
        )

        // 竖向滚动时 deltaX=-1 不影响 deltaY=300 正常归属
        assertEquals(
            ScrollResult.Moved(300),
            ScrollCheck.resolveWithEvents(
                compared = ScrollResult.Still,
                events = listOf(ScrollEventSample(container, deltaX = -1, deltaY = 300)),
                containerBox = container,
                direction = ScrollDirection.DOWN,
            ),
        )
    }
}
