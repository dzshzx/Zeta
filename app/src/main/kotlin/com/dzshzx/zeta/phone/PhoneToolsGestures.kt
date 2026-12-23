package com.dzshzx.zeta.phone

import android.graphics.Path
import android.view.accessibility.AccessibilityNodeInfo
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.phone.PhoneTools.Missing
import com.dzshzx.zeta.phone.PhoneTools.Screen
import com.dzshzx.zeta.phone.PhoneTools.Seen
import com.dzshzx.zeta.phone.tools.toolFailure
import kotlin.math.abs
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

/** 做一个动作，稍等界面稳定，然后把新的控件列表一并交回去（省得模型每次都再问一遍）。 动作可以往 notes 里加几句，放在新画面前面。 */
internal fun PhoneTools.act(
    a: JsonObject,
    settleMs: Long = 500,
    /** 动完和动手前比一比，一模一样就提醒一句：只给做完一定看得出变化的动作用。 */
    visible: Boolean = false,
    action: (Screen, MutableList<String>) -> String?,
): JsonObject {
    readyFailure()?.let {
        return it
    }
    val pinned = pinTargetForAction()
    val screen =
        pinned.screen?.let { bound ->
            ensureTargetAlive(pinned)
            Screen(bound.width, bound.height)
        }
            ?: screen()
            ?: return lostAgentDisplayUnavailable() ?: toolFailure("找不到编号为 ${pinned.displayId} 的屏幕")
    val notes = ArrayList<String>()
    val before = lastLines.takeIf { visible }
    val frameBefore = pinned.screen?.frameCount ?: 0L
    val settleToken = if (settleMs > 0) UiSettleTracker.beginAction(pinned.displayId) else null
    val error =
        try {
            action(screen, notes)
        } catch (missing: Missing) {
            val seen =
                observe(
                    screenshot = a.bool("screenshot") == true,
                    maxNodes = 60,
                    notes = notes + missing.message.orEmpty(),
                    observeMode = parseObserveMode(a),
                    imageMaxEdge = (a["image_max_edge"] as? JsonPrimitive)?.content?.toIntOrNull(),
                )
            return JsonObject(seen + ("isError" to JsonPrimitive(true)))
        }
    if (error != null) return toolFailure(error)
    if (settleToken != null) {
        fastSettleAfterAction(pinned, frameBefore, settleToken, settleMs)
    }
    return observe(
        screenshot = a.bool("screenshot") == true,
        maxNodes = 60,
        notes = notes,
        before = before,
        observeMode = parseObserveMode(a),
        imageMaxEdge = (a["image_max_edge"] as? JsonPrimitive)?.content?.toIntOrNull(),
        retryBlankTransition = visible && !before.isNullOrEmpty(),
    )
}

internal fun PhoneTools.fastSettleAfterAction(
    pinned: PinnedTarget,
    frameBefore: Long,
    settleToken: SettleToken,
    fallbackMs: Long,
    maxWaitMs: Long = 650L,
) {
    val bgScreen = pinned.screen
    if (bgScreen != null) {
        bgScreen.awaitFrameStable(
            afterFrameCount = frameBefore,
            quietMs = 110L,
            initialWaitMs = 120L,
            maxWaitMs = maxWaitMs,
        )
        return
    }
    if (UiSettleTracker.isAttached) {
        UiSettleTracker.awaitSettle(
            settleToken,
            initialQuietMs = 120L,
            quietMs = 120L,
            windowChangeQuietMs = 240L,
            maxWaitMs = maxWaitMs,
        )
    } else {
        sleep(minOf(fallbackMs, 300L))
    }
}

/** 当前屏幕上按文字、id 找控件。找不到抛 [Missing]；有几个一样好的时在 [notes] 里说一句，并说清用的是哪个。 */
internal fun PhoneTools.locate(
    screen: Screen,
    selector: ControlSelector,
    purpose: ControlPurpose,
    notes: MutableList<String>,
): Seen {
    val targetDisplay = requireLiveDisplayId()
    val roots =
        observer.roots(targetDisplay, dropCache = true, enableIfOff = true)
            ?: throw Missing("无障碍服务没有开启，不能按文字或 id 找控件")
    val found =
        ScreenControls.find(roots, selector, purpose)
            ?: throw Missing("当前屏幕上没有找到 ${selector.describe()} 的控件，这次没有执行。下面是现在的画面")
    val control = found.control
    val label =
        nodeLabel(control.node)?.let { "「$it」" }
            ?: control.node.viewIdResourceName?.substringAfterLast('/')?.let { "id=$it" }
            ?: ""
    val kind = control.node.className?.toString()?.substringAfterLast('.') ?: "View"
    val where = "(" + control.bounds.centerX() + "," + control.bounds.centerY() + ")"
    notes +=
        "按 ${selector.describe()} 找到 $kind$label $where" +
            if (found.ties > 1) "；共有 ${found.ties} 个一样对得上，用的是最靠前的，要别的就先 screen 再用 node" else ""
    return Seen(control.node, control.bounds)
}

internal fun PhoneTools.tap(
    screen: Screen,
    a: JsonObject,
    longPressMs: Long?,
    notes: MutableList<String>,
): String? {
    val target =
        ControlTarget.parse(a, allowPoint = true, allowRect = longPressMs == null).let {
            it.value ?: return it.problem
        }
    val fallbackPoint = parseFallbackPoint(a, screen)
    val item =
        when (target) {
            is ControlTarget.Index -> {
                val resolved = target(screen, target.index, notes)
                if (resolved == null) {
                    if (fallbackPoint != null) {
                        notes +=
                            "控件编号 ${target.index} 当前不可用，已改用附带坐标 (${fallbackPoint.first},${fallbackPoint.second}) 执行；以后请只传其一"
                        null
                    } else {
                        return "没有编号 ${target.index} 的控件，先用 screen 重新看一下屏幕"
                    }
                } else {
                    if (
                        fallbackPoint != null &&
                            abs(resolved.centerX - fallbackPoint.first) +
                                abs(resolved.centerY - fallbackPoint.second) > MIXED_TARGET_WARN_PX
                    ) {
                        notes +=
                            "注意：同时传了 node=${target.index} (${resolved.centerX},${resolved.centerY}) 与坐标 (${fallbackPoint.first},${fallbackPoint.second})，偏差较大，本次按 node 执行；请勿同时传 node 与坐标"
                    }
                    resolved
                }
            }
            is ControlTarget.Find ->
                locate(
                    screen,
                    target.selector,
                    if (longPressMs == null) ControlPurpose.TAP else ControlPurpose.LONG_PRESS,
                    notes,
                )
            else -> null
        }?.let { reachable(it, touching = !canClick(it, longPressMs != null), notes) }
    val clickable = item?.takeIf { canClick(it, longPressMs != null) }
    if (clickable != null) {
        mark(
            screen,
            clickable.centerX,
            clickable.centerY,
            longPress = longPressMs != null,
            durationMs = longPressMs ?: 0L,
        )
        if (clickNode(clickable, longPressMs)) return null
    }
    val (x, y) =
        item?.let { it.centerX to it.centerY }
            ?: (target as? ControlTarget.Point)?.let {
                it.space.toPhysical(it.x, screen.width) to it.space.toPhysical(it.y, screen.height)
            }
            ?: fallbackPoint
            ?: return "要给出 node（控件编号）、match / id（按文字或 id 找控件），或带 coordinate_space 的坐标"
    if (clickable == null) {
        mark(
            screen,
            x,
            y,
            longPress = longPressMs != null,
            durationMs = longPressMs ?: 0L,
        )
    }
    return touchAt(x, y, longPressMs)
}

private fun parseFallbackPoint(a: JsonObject, screen: Screen): Pair<Int, Int>? {
    val x = a.int("x") ?: return null
    val y = a.int("y") ?: return null
    val space = CoordinateSpace.parse(a.str("coordinate_space")).value ?: return null
    return space.toPhysical(x, screen.width) to space.toPhysical(y, screen.height)
}

private const val MIXED_TARGET_WARN_PX = 160

private fun canClick(item: Seen, longPress: Boolean): Boolean {
    val node = item.node ?: return false
    return if (longPress) node.isLongClickable else node.isClickable
}

internal fun PhoneTools.tapTimes(
    screen: Screen,
    a: JsonObject,
    notes: MutableList<String>,
): String? {
    val count = tapCount(a).let { it.value ?: return it.problem }
    return if (count == 1) tap(screen, a, longPressMs = null, notes)
    else multiTap(screen, a, count, notes)
}

/** 在目标上快速连点 [count] 下：要真的触摸才认得出双击，所以控件也按它的中心点，不让它自己处理点击； input 命令一下要几百毫秒，凑不成双击， 只用无障碍手势。返回问题。 */
private fun PhoneTools.multiTap(
    screen: Screen,
    a: JsonObject,
    count: Int,
    notes: MutableList<String>,
): String? {
    val target =
        ControlTarget.parse(a, allowPoint = true, allowRect = true).let {
            it.value ?: return it.problem
        }
    val (x, y) =
        when (target) {
            is ControlTarget.Index ->
                target(screen, target.index, notes)
                    ?.let { reachable(it, touching = true, notes) }
                    ?.let { it.centerX to it.centerY }
                    ?: return "没有编号 ${target.index} 的控件，先用 screen 重新看一下屏幕"
            is ControlTarget.Find ->
                reachable(
                        locate(screen, target.selector, ControlPurpose.TAP, notes),
                        touching = true,
                        notes,
                    )
                    .let { it.centerX to it.centerY }
            is ControlTarget.Point ->
                target.space.toPhysical(target.x, screen.width) to
                    target.space.toPhysical(target.y, screen.height)
            ControlTarget.Unset ->
                return "要给出 node（控件编号）、match / id（按文字或 id 找控件），或带 coordinate_space 的坐标"
        }
    val targetDisplay = requireLiveDisplayId()
    mark(screen, x, y)
    val service = service() ?: return "连点要用无障碍服务，它没有开启"
    val done = service.taps(targetDisplay, x, y, MultiTap.starts(count), MultiTap.TAP_MS)
    return if (done) null else "连点没有做成（手势被系统取消了）"
}

private fun PhoneTools.clickNode(item: Seen, longPressMs: Long?): Boolean {
    val node = item.node ?: return false
    requireLiveDisplayId()
    val nodeAction =
        if (longPressMs == null) AccessibilityNodeInfo.ACTION_CLICK
        else AccessibilityNodeInfo.ACTION_LONG_CLICK
    return runCatching { node.performAction(nodeAction) }.getOrDefault(false)
}

private fun PhoneTools.touchAt(
    x: Int,
    y: Int,
    longPressMs: Long?,
): String? {
    val targetDisplay = requireLiveDisplayId()
    // 后台虚拟屏优先经 VdHelper 常驻 system 通道直接 injectInputEvent（~2ms）
    if (onAgentDisplay && screenRef?.injectTap(x, y, longPressMs ?: 25L) == true) {
        return null
    }
    val service = ZetaAccessibilityService.instance
    if (service != null) {
        val path = Path().apply { moveTo(x.toFloat(), y.toFloat()) }
        if (service.gesture(targetDisplay, path, longPressMs ?: 60)) return null
    }
    val liveDisplay = requireLiveDisplayId()
    val command =
        if (longPressMs == null) "input -d $liveDisplay tap $x $y"
        else "input -d $liveDisplay swipe $x $y $x $y $longPressMs"
    return rootError(command)
}

internal fun PhoneTools.swipe(screen: Screen, a: JsonObject): String? {
    val req = SwipeRequest.parse(a).let { it.value ?: return it.problem }
    return drag(
        screen,
        Stroke(
            req.space.toPhysical(req.x1, screen.width),
            req.space.toPhysical(req.y1, screen.height),
            req.space.toPhysical(req.x2, screen.width),
            req.space.toPhysical(req.y2, screen.height),
        ),
        req.durationMs,
        holdMs = if (req.pressMs > 0) GesturePlan.DROP_HOLD_MS else 0,
        pressMs = req.pressMs,
    )
}

/**
 * 沿 [stroke]（屏幕像素）滑一下：先用无障碍手势，不行再用 input 命令。[pressMs]：先在起点按住多久再走（拖动）；
 * [holdMs]：到终点后按住多久再抬手（不甩出惯性）。返回问题。
 */
internal fun PhoneTools.drag(
    screen: Screen,
    stroke: Stroke,
    durationMs: Long,
    holdMs: Long = 0,
    pressMs: Long = 0,
): String? {
    val (sx1, sy1, sx2, sy2) = stroke
    mark(
        screen,
        sx1,
        sy1,
        sx2,
        sy2,
        swipe = true,
        durationMs = pressMs + durationMs,
    )
    val targetDisplay = requireLiveDisplayId()
    if (onAgentDisplay && pressMs == 0L && holdMs == 0L) {
        if (screenRef?.injectSwipe(sx1, sy1, sx2, sy2, durationMs) == true) return null
    }
    val service = ZetaAccessibilityService.instance
    if (service != null) {
        val path =
            Path().apply {
                moveTo(sx1.toFloat(), sy1.toFloat())
                lineTo(sx2.toFloat(), sy2.toFloat())
            }
        if (service.gesture(targetDisplay, path, durationMs, holdMs, pressMs)) return null
    }
    val liveDisplay = requireLiveDisplayId()
    if (pressMs > 0) return rootError(DragCommand.motionEvents(liveDisplay, stroke, pressMs))
    return rootError("input -d $liveDisplay swipe $sx1 $sy1 $sx2 $sy2 $durationMs")
}
