package com.dzshzx.zeta.phone

import android.graphics.Rect
import android.os.SystemClock
import android.view.accessibility.AccessibilityNodeInfo

internal object ScreenControls {
    /** 屏上看得见的一个控件。 */
    class Live(
        val node: AccessibilityNodeInfo,
        val bounds: Rect,
        val facts: ControlFacts,
        val depth: Int,
    )

    /** 按选择器找到的控件，[ties] 是跟它一样好的有几个（含它自己）。 */
    class Found(val control: Live, val ties: Int)

    /** 各个窗口（最上层的在前）里看得见、有大小的控件，按先后排。 */
    fun visible(roots: List<AccessibilityNodeInfo>, limit: Int = MAX_NODES): List<Live> {
        val out = ArrayList<Live>()
        fun visit(node: AccessibilityNodeInfo, depth: Int) {
            if (depth > MAX_DEPTH || out.size >= limit) return
            if (!node.isVisibleToUser) return
            val bounds = Rect().also(node::getBoundsInScreen)
            if (bounds.width() > 0 && bounds.height() > 0)
                out += Live(node, bounds, facts(node), depth)
            for (i in 0 until node.childCount) {
                val child = runCatching { node.getChild(i) }.getOrNull() ?: continue
                visit(child, depth + 1)
            }
        }
        for (root in roots) visit(root, 0)
        return out
    }

    fun facts(node: AccessibilityNodeInfo) =
        ControlFacts(
            text = node.text?.toString(),
            description = node.contentDescription?.toString(),
            hint = node.hintText?.toString(),
            viewId = node.viewIdResourceName,
            clickable = node.isClickable,
            longClickable = node.isLongClickable,
            editable = node.isEditable,
            scrollable = canScrollAtAll(node),
            enabled = node.isEnabled,
        )

    fun find(
        roots: List<AccessibilityNodeInfo>,
        selector: ControlSelector,
        purpose: ControlPurpose,
    ): Found? {
        val controls = visible(roots)
        val pick = selector.pick(controls.map { it.facts }, purpose) ?: return null
        return Found(controls[pick.index], pick.ties)
    }

    /** 样子和 [wanted] 一样的控件，只认得出一个时才算找到。 */
    fun identical(
        roots: List<AccessibilityNodeInfo>,
        wanted: ControlIdentity,
        screen: Box,
    ): Live? {
        val found = ArrayList<AccessibilityNodeInfo>()
        fun visit(control: RawControl) {
            val node = control.node
            if (
                node != null &&
                    !control.bounds.isEmpty &&
                    ControlIdentity.of(control, node.windowId, screen) == wanted
            )
                found += node
            control.children.forEach(::visit)
        }
        val reader = ControlReader()
        roots.mapNotNull { reader.read(it) }.forEach(::visit)
        val node = found.singleOrNull() ?: return null
        return Live(node, Rect().also(node::getBoundsInScreen), facts(node), 0)
    }

    /** 某处文字或 id 对得上的控件现在有没有（wait 用）。 */
    fun present(roots: List<AccessibilityNodeInfo>, selector: ControlSelector): Boolean =
        visible(roots).any { selector.score(it.facts) > 0 }

    private fun actions(node: AccessibilityNodeInfo): Set<Int> =
        node.actionList.mapTo(HashSet()) { it.id }

    private fun canScrollAtAll(node: AccessibilityNodeInfo): Boolean =
        node.isScrollable || actions(node).any { it in ScrollPlan.SCROLL_ACTIONS }

    private fun axisHint(
        node: AccessibilityNodeInfo,
        ownActions: Set<Int> = actions(node),
    ): ScrollAxisHint {
        val cls = node.className?.toString().orEmpty()
        val info = node.collectionInfo
        var childActions: Set<Int>? = null
        var childRows = 0
        var childCols = 0
        if (cls.endsWith("ViewPager2")) {
            // 仅向下探测 1 层直接子 RecyclerView，精确区分竖向短视频 ViewPager2 与横向翻页
            val count = node.childCount
            for (i in 0 until count) {
                val child = runCatching { node.getChild(i) }.getOrNull() ?: continue
                val childCls = child.className?.toString().orEmpty()
                if (childCls.endsWith("RecyclerView")) {
                    childActions = actions(child)
                    val childInfo = child.collectionInfo
                    if (childInfo != null) {
                        childRows = childInfo.rowCount
                        childCols = childInfo.columnCount
                    }
                    break
                }
            }
        }
        return ScrollPlan.axisHintFromMetadata(
            className = cls,
            actions = ownActions,
            rowCount = info?.rowCount ?: 0,
            columnCount = info?.columnCount ?: 0,
            childRecyclerActions = childActions,
            childRecyclerRowCount = childRows,
            childRecyclerColumnCount = childCols,
        )
    }

    private fun hasVisibleContent(node: AccessibilityNodeInfo): Boolean {
        var visited = 0
        fun probe(current: AccessibilityNodeInfo, depth: Int): Boolean {
            if (depth > CONTENT_PROBE_DEPTH || visited >= CONTENT_PROBE_VISITS) return false
            val count = current.childCount
            for (i in 0 until count) {
                if (visited >= CONTENT_PROBE_VISITS) return false
                val child = runCatching { current.getChild(i) }.getOrNull() ?: continue
                visited++
                if (!child.isVisibleToUser) continue
                if (!child.text.isNullOrBlank() || !child.contentDescription.isNullOrBlank()) {
                    return true
                }
                if (child.isClickable || child.isEditable) return true
                if (probe(child, depth + 1)) return true
            }
            return false
        }
        return probe(node, 0)
    }

    /**
     * 从控件往上找该滚哪一个：控件自己就能在这条轴上滚时是它；否则是最近的、这条轴上还能滚的上层，里层到了头就轮到外层，和手指滑一样。
     * 横着的轮播里的控件要竖着滚时，找到的是外面的竖列表。一个都没有时退到最近的能滚的（由调用方说它滚不了这个方向）。
     */
    fun scrollableAround(
        node: AccessibilityNodeInfo,
        direction: ScrollDirection,
    ): AccessibilityNodeInfo? {
        val chain = ArrayList<AccessibilityNodeInfo>()
        var current: AccessibilityNodeInfo? = node
        var hops = 0
        while (current != null && hops < MAX_DEPTH) {
            if (canScrollAtAll(current)) chain += current
            current = runCatching { current.parent }.getOrNull()
            hops++
        }
        val index =
            ScrollPlan.nearest(
                chain.map { option(it, direction) },
                self = chain.firstOrNull() == node,
            )
        return index?.let(chain::get)
    }

    private fun option(node: AccessibilityNodeInfo, direction: ScrollDirection): ScrollOption {
        val actions = actions(node)
        val hint = axisHint(node, actions)
        return ScrollOption(
            supports = ScrollPlan.supportRank(actions, direction, hint),
            can = ScrollPlan.canScroll(actions, direction, hint),
            silent = actions.none { it in ScrollPlan.SCROLL_ACTIONS },
        )
    }

    /** 屏上的主列表：按空壳降权 + 20% 主体门槛 + 方向支持优先挑选；只说能滚、不报滚动动作的控件（不知道走向）也算。 没有返回 null（改为在整屏中间滑）。 */
    fun mainScrollable(
        roots: List<AccessibilityNodeInfo>,
        direction: ScrollDirection,
        screen: Box,
    ): AccessibilityNodeInfo? {
        val candidates = ArrayList<Pair<Live, ScrollCandidate>>()
        for (live in visible(roots)) {
            val node = live.node
            if (!node.isEnabled || !live.facts.scrollable) continue
            val actions = actions(node)
            val hint = axisHint(node, actions)
            val rank = ScrollPlan.supportRank(actions, direction, hint)
            if (rank == 0 && actions.any { it in ScrollPlan.SCROLL_ACTIONS }) continue
            val area = box(live.bounds).intersect(screen)
            if (area.isEmpty || ScrollPlan.stroke(area, direction, ScrollAmount.PAGE) == null)
                continue
            candidates +=
                live to
                    ScrollCandidate(
                        area = area.width.toLong() * area.height,
                        supports = rank,
                        depth = live.depth,
                        can = ScrollPlan.canScroll(actions, direction, hint),
                        hasContent = hasVisibleContent(node),
                    )
        }
        val screenArea = screen.width.toLong() * screen.height
        val index =
            ScrollPlan.best(candidates.map { it.second }, screenArea = screenArea) ?: return null
        return candidates[index].first.node
    }

    fun box(rect: Rect) = Box(rect.left, rect.top, rect.right, rect.bottom)

    /**
     * 一次滚动的结果。[atEnd]：滚完以后这个方向还能不能接着滚（控件不报时是 null）；[afterRoots] 为滚后已拉取的整屏根节点（供后续观察复用，避免二次
     * `dropCache()`）。
     */
    class Report(
        val result: ScrollResult,
        val atEnd: Boolean?,
        val afterRoots: List<AccessibilityNodeInfo>? = null,
    )

    /**
     * 滚一次并核对有没有滚动。[container] 是要滚的控件，null 时在整屏中间滑（[screen] 是整屏）。
     * 整页滚优先用控件自己的滚动动作（准，不会甩出惯性）；没有这个动作、或者只滚一点时，用 [swipe] 在控件范围里滑。 返回结果，或者失败原因。
     */
    fun scroll(
        roots: () -> List<AccessibilityNodeInfo>,
        container: AccessibilityNodeInfo?,
        direction: ScrollDirection,
        amount: ScrollAmount,
        screen: Box,
        displayId: Int? = null,
        onActionScroll: (Stroke) -> Unit = {},
        beforeRoots: List<AccessibilityNodeInfo>? = null,
        waitAfterScroll: (() -> Unit)? = null,
        afterRootsProvider: (() -> List<AccessibilityNodeInfo>)? = null,
        swipe: (Stroke, Long) -> Boolean,
    ): Pair<Report?, String?> {
        val containerActions = container?.let(::actions)
        val hint = container?.let { axisHint(it, containerActions!!) } ?: ScrollAxisHint.UNKNOWN
        if (container != null)
            cannotScroll(containerActions!!, direction, hint)?.let {
                return it
            }
        val containerBox =
            container
                ?.let { box(Rect().also(it::getBoundsInScreen)).intersect(screen) }
                ?.takeUnless { it.isEmpty }
        var lastRefreshOk = true
        var lastFetchedRoots: List<AccessibilityNodeInfo>? = null
        // 容器自己要重新取一次，才看得到新加进来的子控件；refresh() 返回 false 说明容器节点失效，回退重采整屏并按容器范围裁剪
        val snapshot = { isAfter: Boolean ->
            if (container != null) {
                val refreshed = runCatching { container.refresh() }.getOrDefault(false)
                lastRefreshOk = refreshed
                if (refreshed) {
                    anchors(listOf(container))
                } else {
                    val fetched =
                        if (isAfter && afterRootsProvider != null) afterRootsProvider()
                        else if (!isAfter && beforeRoots != null) beforeRoots else roots()
                    if (isAfter) lastFetchedRoots = fetched
                    anchors(fetched, clip = containerBox)
                }
            } else {
                val fetched =
                    if (isAfter && afterRootsProvider != null) afterRootsProvider()
                    else if (!isAfter && beforeRoots != null) beforeRoots else roots()
                if (isAfter) lastFetchedRoots = fetched
                anchors(fetched)
            }
        }
        val before = snapshot(false)
        val tracking =
            if (waitAfterScroll == null) displayId?.let { UiSettleTracker.beginScrollTracking(it) }
            else null
        val scrollEvents: List<ScrollEventSample>
        val after: List<Anchor>
        try {
            if (
                !scrollByAction(
                    container,
                    containerActions,
                    direction,
                    amount,
                    hint,
                    screen,
                    onActionScroll,
                )
            ) {
                swipeWithin(container, direction, amount, screen, swipe)?.let {
                    return null to it
                }
            }
            if (waitAfterScroll != null) {
                waitAfterScroll()
                after = snapshot(true)
            } else if (tracking != null && UiSettleTracker.isAttached) {
                UiSettleTracker.awaitSettle(
                    token = tracking.settleToken,
                    initialQuietMs = UiSettleEngine.SCROLL_INITIAL_QUIET_MS,
                    quietMs = UiSettleEngine.SCROLL_QUIET_MS,
                    windowChangeQuietMs = UiSettleEngine.SCROLL_WINDOW_CHANGE_QUIET_MS,
                    maxWaitMs = UiSettleEngine.SCROLL_MAX_WAIT_MS,
                )
                after = snapshot(true)
            } else {
                after = settle(before) { snapshot(true) }
            }
            scrollEvents = tracking?.let(UiSettleTracker::snapshotScrollEvents).orEmpty()
        } finally {
            tracking?.let(UiSettleTracker::endScrollTracking)
        }
        val compared = ScrollCheck.compare(before, after, direction)
        val result = ScrollCheck.resolveWithEvents(compared, scrollEvents, containerBox, direction)
        val atEnd =
            if (container != null && lastRefreshOk) {
                ScrollPlan.canScroll(actions(container), direction, hint)?.not()
            } else {
                null
            }
        return Report(result, atEnd, afterRoots = lastFetchedRoots) to null
    }

    private fun cannotScroll(
        actions: Set<Int>,
        direction: ScrollDirection,
        axisHint: ScrollAxisHint,
    ): Pair<Report?, String?>? {
        if (ScrollPlan.onlyOtherAxis(actions, direction, axisHint)) {
            return null to "这个控件只能" + (if (direction.vertical) "横着" else "竖着") + "滚，没有执行"
        }
        if (ScrollPlan.canScroll(actions, direction, axisHint) == false) {
            return Report(ScrollResult.Still, atEnd = true) to null
        }
        return null
    }

    private fun scrollByAction(
        container: AccessibilityNodeInfo?,
        containerActions: Set<Int>?,
        direction: ScrollDirection,
        amount: ScrollAmount,
        axisHint: ScrollAxisHint,
        screen: Box,
        onActionScroll: (Stroke) -> Unit,
    ): Boolean {
        if (amount != ScrollAmount.PAGE || container == null || containerActions == null)
            return false
        val action = ScrollPlan.action(containerActions, direction, axisHint) ?: return false
        // 派发瞬间零延迟反推手指滑动轨迹并绘制视觉指示（U5=A）
        val area = box(Rect().also(container::getBoundsInScreen)).intersect(screen)
        ScrollPlan.stroke(area, direction, ScrollAmount.PAGE)?.let(onActionScroll)
        return runCatching { container.performAction(action) }.getOrDefault(false)
    }

    private fun swipeWithin(
        container: AccessibilityNodeInfo?,
        direction: ScrollDirection,
        amount: ScrollAmount,
        screen: Box,
        swipe: (Stroke, Long) -> Boolean,
    ): String? {
        val area =
            container?.let { box(Rect().also(it::getBoundsInScreen)).intersect(screen) }
                ?: screen.inset(0.1f, 0.15f)
        val stroke = ScrollPlan.stroke(area, direction, amount) ?: return "可滚动的区域太小，滑不动"
        if (!swipe(stroke, if (amount == ScrollAmount.SMALL) SMALL_SWIPE_MS else PAGE_SWIPE_MS))
            return "滑动手势没有做成"
        return null
    }

    /** 无障碍未连接时的兜底等停逻辑：隔一会儿读一次，两次一样就算停了，最多等 [SETTLE_MAX_MS]。 */
    private fun settle(before: List<Anchor>, snapshot: () -> List<Anchor>): List<Anchor> {
        val start = SystemClock.uptimeMillis()
        Thread.sleep(SETTLE_FIRST_MS)
        var last = snapshot()
        while (SystemClock.uptimeMillis() - start < SETTLE_MAX_MS) {
            Thread.sleep(SETTLE_STEP_MS)
            val next = snapshot()
            if (
                next == last &&
                    (next != before || SystemClock.uptimeMillis() - start >= UNCHANGED_MIN_MS)
            )
                return next
            last = next
        }
        return last
    }

    private fun anchors(roots: List<AccessibilityNodeInfo>, clip: Box? = null): List<Anchor> {
        val out = ArrayList<Anchor>()
        fun visit(node: AccessibilityNodeInfo, depth: Int) {
            if (depth > MAX_DEPTH || out.size >= MAX_ANCHORS) return
            if (!node.isVisibleToUser) return
            val text = node.text?.toString().orEmpty()
            val description = node.contentDescription?.toString().orEmpty()
            val id = node.viewIdResourceName.orEmpty()
            if (text.isNotBlank() || description.isNotBlank() || id.isNotBlank()) {
                val bounds = Rect().also(node::getBoundsInScreen)
                if (bounds.width() > 0 && bounds.height() > 0) {
                    val cx = bounds.centerX()
                    val cy = bounds.centerY()
                    val insideClip =
                        clip == null ||
                            (cx in clip.left until clip.right && cy in clip.top until clip.bottom)
                    if (insideClip) {
                        val key =
                            id +
                                '|' +
                                node.className +
                                '|' +
                                text.take(80) +
                                '|' +
                                description.take(80)
                        out += Anchor(key, cx, cy)
                    }
                }
            }
            for (i in 0 until node.childCount) {
                val child = runCatching { node.getChild(i) }.getOrNull() ?: continue
                visit(child, depth + 1)
            }
        }
        for (root in roots) visit(root, 0)
        return out
    }

    private const val MAX_DEPTH = 60
    private const val MAX_NODES = 1500
    private const val MAX_ANCHORS = 200
    private const val CONTENT_PROBE_DEPTH = 4
    private const val CONTENT_PROBE_VISITS = 32
    private const val PAGE_SWIPE_MS = 400L
    private const val SMALL_SWIPE_MS = 500L
    private const val SETTLE_FIRST_MS = 250L
    private const val SETTLE_STEP_MS = 150L
    private const val UNCHANGED_MIN_MS = 900L
    private const val SETTLE_MAX_MS = 2000L
}
