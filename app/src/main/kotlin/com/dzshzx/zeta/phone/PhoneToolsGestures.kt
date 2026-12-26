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
    checkVisionUnchanged: Boolean = visible,
    /** 纯坐标手势（swipe / 坐标 tap / 无目标 scroll）在同应用 fast_vision 流中省略 observe_mode 时自动沿用 fast_vision。 */
    stickyVisionEligible: Boolean = false,
    /** 动作成功后显式交给末尾 `observe()` 的单次复用根节点，避免通过可变成员字段传递。 */
    reusedRootsProvider: () -> Pair<Int, List<AccessibilityNodeInfo>>? = { null },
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
                    imageMaxEdge = parseOptionalImageMaxEdge(a),
                )
            return JsonObject(seen + ("isError" to JsonPrimitive(true)))
        }
    if (error != null) {
        if (!isStickyFastVisionActive(pinned.displayId, a, stickyVisionEligible)) {
            clearStickyFastVision()
        }
        return toolFailure(error)
    }
    if (settleToken != null) {
        fastSettleAfterAction(pinned, frameBefore, settleToken, settleMs)
    }
    val mode =
        if (isStickyFastVisionActive(pinned.displayId, a, stickyVisionEligible)) {
            ObserveMode.FAST_VISION
        } else {
            parseObserveMode(a)
        }
    return observe(
        screenshot = a.bool("screenshot") == true,
        maxNodes = 60,
        notes = notes,
        before = before,
        observeMode = mode,
        imageMaxEdge = parseOptionalImageMaxEdge(a),
        retryBlankTransition = visible && !before.isNullOrEmpty(),
        checkVisionUnchanged = checkVisionUnchanged,
        reusedRoots = reusedRootsProvider(),
    )
}

internal fun PhoneTools.isStickyFastVisionActive(
    targetDisplayId: Int,
    a: JsonObject,
    eligible: Boolean,
): Boolean {
    if (!eligible || parseObserveMode(a) != ObserveMode.AUTO || a.bool("screenshot") == true) {
        return false
    }
    val sticky = stickyVision ?: return false
    if (sticky.displayId != targetDisplayId) return false
    val lastPkg = sticky.packageName ?: return false
    val currentFront = observer.foregroundApp(targetDisplayId)?.substringBefore('/') ?: return false
    return lastPkg == currentFront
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

/** 当前屏幕上按文字、id 找控件。找不到时在 [locateGraceMs] 宽限内短轮询重查；超时抛 [Missing]。 */
internal fun PhoneTools.locate(
    screen: Screen,
    selector: ControlSelector,
    purpose: ControlPurpose,
    notes: MutableList<String>,
    locateGraceMs: Long = 0L,
): Seen {
    val targetDisplay = requireLiveDisplayId()
    var roots =
        observer.roots(targetDisplay, dropCache = true, enableIfOff = true)
            ?: throw Missing("无障碍服务没有开启，不能按文字或 id 找控件")
    var found = ScreenControls.find(roots, selector, purpose)
    if (found == null && locateGraceMs > 0L) {
        val start = clock()
        while (found == null) {
            val elapsed = clock() - start
            if (elapsed >= locateGraceMs) break
            checkNotCancelled()
            sleep(minOf(LOCATE_POLL_MS, locateGraceMs - elapsed))
            checkNotCancelled()
            val liveDisplay = requireLiveDisplayId()
            roots = observer.roots(liveDisplay, dropCache = true, enableIfOff = false) ?: break
            found = ScreenControls.find(roots, selector, purpose)
        }
    }
    val matched = found ?: throw Missing("当前屏幕上没有找到 ${selector.describe()} 的控件，这次没有执行。下面是现在的画面")
    val control = matched.control
    val label =
        nodeLabel(control.node)?.let { "「$it」" }
            ?: control.node.viewIdResourceName?.substringAfterLast('/')?.let { "id=$it" }
            ?: ""
    val kind = control.node.className?.toString()?.substringAfterLast('.') ?: "View"
    notes +=
        "按 ${selector.describe()} 找到 $kind$label" +
            if (matched.ties > 1) "；共有 ${matched.ties} 个一样对得上，用的是最靠前的，要别的就先 screen 再用 node" else ""
    return Seen(control.node, control.bounds)
}

internal fun PhoneTools.tap(
    screen: Screen,
    a: JsonObject,
    longPressMs: Long?,
    notes: MutableList<String>,
    locateGraceMs: Long = 0L,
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
                        notes += "控件编号 ${target.index} 当前不可用，已改用附带坐标执行；以后请只传其一"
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
                        notes += "注意：同时传了 node=${target.index} 与坐标且偏差较大，本次按 node 执行；请勿同时传 node 与坐标"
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
                    locateGraceMs = locateGraceMs,
                )
            else -> null
        }?.let { reachable(it, touching = !canClick(it, longPressMs != null), notes) }
    var resolvedItem = item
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
        // ACTION_CLICK 失败需降级物理点按时，重新检查键盘遮挡并收起键盘后再取最新坐标（保留 Cover.Window 拒单）
        resolvedItem = reachable(clickable, touching = true, notes)
    }
    val resolvedPoint: Pair<Int, Int>? =
        resolvedItem?.let { it.centerX to it.centerY }
            ?: (target as? ControlTarget.Point)?.let { pt ->
                resolvePoint(pt.x, pt.y, pt.space, screen).let { it.value ?: return it.problem }
            }
            ?: fallbackPoint
    val (x, y) = resolvedPoint ?: return "要给出 node（控件编号）、match / id（按文字或 id 找控件），或坐标 x/y"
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

private fun PhoneTools.parseFallbackPoint(a: JsonObject, screen: Screen): Pair<Int, Int>? {
    val x = a.int("x") ?: return null
    val y = a.int("y") ?: return null
    val space = CoordinateSpace.parse(a.str("coordinate_space")).value ?: return null
    return resolvePoint(x, y, space, screen).value
}

private const val MIXED_TARGET_WARN_PX = 160
private const val LOCATE_POLL_MS = 90L

private fun canClick(item: Seen, longPress: Boolean): Boolean {
    val node = item.node ?: return false
    return if (longPress) node.isLongClickable else node.isClickable
}

internal fun PhoneTools.tapTimes(
    screen: Screen,
    a: JsonObject,
    notes: MutableList<String>,
    locateGraceMs: Long = 0L,
): String? {
    val count = tapCount(a).let { it.value ?: return it.problem }
    return if (count == 1) tap(screen, a, longPressMs = null, notes, locateGraceMs)
    else multiTap(screen, a, count, notes, locateGraceMs)
}

/**
 * 在目标上快速连点 [count] 下：要真的触摸才认得出双击，所以控件也按它的中心点，不让它自己处理点击；优先走常驻 `multi_tap` 注入，仅 `UNAVAILABLE`
 * 时回落无障碍手势。返回问题。
 */
private fun PhoneTools.multiTap(
    screen: Screen,
    a: JsonObject,
    count: Int,
    notes: MutableList<String>,
    locateGraceMs: Long = 0L,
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
                        locate(
                            screen,
                            target.selector,
                            ControlPurpose.TAP,
                            notes,
                            locateGraceMs = locateGraceMs,
                        ),
                        touching = true,
                        notes,
                    )
                    .let { it.centerX to it.centerY }
            is ControlTarget.Point ->
                resolvePoint(target.x, target.y, target.space, screen).let {
                    it.value ?: return it.problem
                }
            ControlTarget.Unset -> return "要给出 node（控件编号）、match / id（按文字或 id 找控件），或坐标 x/y"
        }
    val targetDisplay = requireLiveDisplayId()
    mark(screen, x, y)
    val outcome =
        if (onAgentDisplay) {
            screenRef?.injectMultiTap(x, y, count) ?: InjectOutcome.UNAVAILABLE
        } else if (isRpcPermDenied(PhoneTools.OP_MULTI_TAP)) {
            InjectOutcome.UNAVAILABLE
        } else {
            injectOnMain(targetDisplay, x, y) {
                if (mainInput === privileged) {
                    when (val res = privileged.injectMultiTapResult(targetDisplay, x, y, count)) {
                        is RpcResult.Err -> {
                            if (res.code == PrivilegedActions.ERR_PERM) {
                                markRpcPermDenied(PhoneTools.OP_MULTI_TAP)
                            }
                            PrivilegedDaemonClient.toInjectOutcome(res)
                        }
                        else -> PrivilegedDaemonClient.toInjectOutcome(res)
                    }
                } else {
                    mainInput.injectMultiTap(targetDisplay, x, y, count)
                }
            }
        }
    when (outcome) {
        InjectOutcome.INJECTED -> return null
        InjectOutcome.UNCERTAIN -> return "连点超时或守护中断（事件可能已送达，未自动重发以防误点），请检查界面状态"
        InjectOutcome.UNAVAILABLE -> Unit
    }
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
    val dur = longPressMs ?: 25L
    // 后台虚拟屏走 VdHelper 常驻 system 通道直接 injectInputEvent（~2ms）
    if (onAgentDisplay) {
        when (screenRef?.injectTap(x, y, dur) ?: InjectOutcome.UNAVAILABLE) {
            InjectOutcome.INJECTED -> return null
            InjectOutcome.UNCERTAIN -> return "点击超时或守护中断（事件可能已送达，未自动重发以防误点），请检查界面状态"
            InjectOutcome.UNAVAILABLE -> Unit
        }
    } else {
        // 主屏优先走常驻 PrivilegedDaemonClient 原生 SOURCE_TOUCHSCREEN 注入（~2ms，绕过 Compose 模态弹窗免疫
        // dispatchGesture）
        when (injectOnMain(targetDisplay, x, y) { mainInput.injectTap(targetDisplay, x, y, dur) }) {
            InjectOutcome.INJECTED -> return null
            InjectOutcome.UNCERTAIN -> return "点击超时或守护中断（事件可能已送达，未自动重发以防误点），请检查界面状态"
            InjectOutcome.UNAVAILABLE -> Unit
        }
    }
    val service = ZetaAccessibilityService.instance
    if (service != null) {
        val path = Path().apply { moveTo(x.toFloat(), y.toFloat()) }
        when (service.gestureOutcome(targetDisplay, path, longPressMs ?: 60)) {
            ZetaAccessibilityService.GestureOutcome.COMPLETED -> return null
            ZetaAccessibilityService.GestureOutcome.CANCELLED ->
                return "点击未完成（目标窗口无响应或手势被系统取消），请检查界面状态"
            ZetaAccessibilityService.GestureOutcome.REJECTED_NOT_DISPATCHED -> Unit
        }
    }
    val liveDisplay = requireLiveDisplayId()
    val command =
        if (longPressMs == null) "input -d $liveDisplay tap $x $y"
        else "input -d $liveDisplay swipe $x $y $x $y $longPressMs"
    return rootError(command)
}

internal fun PhoneTools.swipe(screen: Screen, a: JsonObject): String? {
    val req = SwipeRequest.parse(a).let { it.value ?: return it.problem }
    val p1 = resolvePoint(req.x1, req.y1, req.space, screen).let { it.value ?: return it.problem }
    val p2 = resolvePoint(req.x2, req.y2, req.space, screen).let { it.value ?: return it.problem }
    return drag(
        screen,
        Stroke(p1.first, p1.second, p2.first, p2.second),
        req.durationMs,
        holdMs = if (req.pressMs > 0) GesturePlan.DROP_HOLD_MS else 0,
        pressMs = req.pressMs,
    )
}

/**
 * 沿 [stroke]（屏幕像素）滑一下：优先走常驻 system 注入通道（支持 pressMs/holdMs），其次无障碍手势，最后 input 命令。
 * [pressMs]：先在起点按住多久再走（拖动）；[holdMs]：到终点后按住多久再抬手（不甩出惯性）。返回问题。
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
    if (onAgentDisplay) {
        when (
            screenRef?.injectSwipe(sx1, sy1, sx2, sy2, durationMs, pressMs, holdMs)
                ?: InjectOutcome.UNAVAILABLE
        ) {
            InjectOutcome.INJECTED -> return null
            InjectOutcome.UNCERTAIN -> return "滑动超时或守护中断（事件可能已送达，未自动重发），请检查界面状态"
            InjectOutcome.UNAVAILABLE -> Unit
        }
    } else {
        when (
            injectOnMain(targetDisplay, sx1, sy1, sx2, sy2) {
                mainInput.injectSwipe(
                    targetDisplay,
                    sx1,
                    sy1,
                    sx2,
                    sy2,
                    durationMs,
                    pressMs,
                    holdMs,
                )
            }
        ) {
            InjectOutcome.INJECTED -> return null
            InjectOutcome.UNCERTAIN -> return "滑动超时或守护中断（事件可能已送达，未自动重发），请检查界面状态"
            InjectOutcome.UNAVAILABLE -> Unit
        }
    }
    val service = ZetaAccessibilityService.instance
    if (service != null) {
        val path =
            Path().apply {
                moveTo(sx1.toFloat(), sy1.toFloat())
                lineTo(sx2.toFloat(), sy2.toFloat())
            }
        when (service.gestureOutcome(targetDisplay, path, durationMs, holdMs, pressMs)) {
            ZetaAccessibilityService.GestureOutcome.COMPLETED -> return null
            ZetaAccessibilityService.GestureOutcome.CANCELLED ->
                return "滑动未完成（目标窗口无响应或手势被系统取消），请检查界面状态"
            ZetaAccessibilityService.GestureOutcome.REJECTED_NOT_DISPATCHED -> Unit
        }
    }
    val liveDisplay = requireLiveDisplayId()
    if (pressMs > 0) return rootError(DragCommand.motionEvents(liveDisplay, stroke, pressMs))
    return rootError("input -d $liveDisplay swipe $sx1 $sy1 $sx2 $sy2 $durationMs")
}

private inline fun <T> injectOnMain(
    displayId: Int,
    x1: Int,
    y1: Int,
    x2: Int = x1,
    y2: Int = y1,
    block: () -> T,
): T {
    val svc = ZetaAccessibilityService.instance
    return if (svc != null) svc.clearCapsuleForRegion(displayId, x1, y1, x2, y2, block) else block()
}
