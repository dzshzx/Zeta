package com.dzshzx.zeta.phone

import android.view.accessibility.AccessibilityNodeInfo
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.phone.PhoneTools.Screen
import kotlinx.serialization.json.JsonObject

internal fun PhoneTools.record(a: JsonObject): JsonObject {
    if (a.str("action") != "start") return recorder.stop(a.str("action"))
    readyFailure()?.let {
        return it
    }
    val target =
        if (onAgentDisplay)
            RecordTarget.Background(
                (screenRef as? VirtualScreen)?.takeIf { it.alive }
                    ?: return lostAgentDisplayUnavailable()
                        ?: CanvasRouter.displayUnavailableFailure(
                            DisconnectReason.HELPER_EXITED,
                            display,
                        ),
            )
        else RecordTarget.Main(mainDisplay)
    return recorder.start(target, a.int("time_limit_seconds"))
}

internal class ScrollOutcome(
    val error: String? = null,
    val afterRoots: Pair<Int, List<AccessibilityNodeInfo>>? = null,
)

/**
 * 按内容方向滚动（down 露出下面的内容）：给了 node、match 或 id 就滚那个控件所在的列表，否则滚屏上的主列表。 滚完核对有没有真的动、动了多少、到没到头，写进 [notes]。
 */
internal fun PhoneTools.scroll(
    screen: Screen,
    a: JsonObject,
    notes: MutableList<String>,
    fastVisionOverride: Boolean = false,
    settleAfterFastVision: Boolean = true,
): ScrollOutcome {
    val direction =
        ScrollDirection.parse(a.str("direction"))
            ?: return ScrollOutcome(error = "direction 要是 up、down、left 或 right")
    val amount =
        ScrollAmount.parse(a.str("amount"))
            ?: return ScrollOutcome(error = "amount 只能是 page 或 small")
    val target =
        ControlTarget.parse(a, allowPoint = false).let {
            it.value ?: return ScrollOutcome(error = it.problem)
        }
    val targetDisplay = requireLiveDisplayId()
    val whole = Box(0, 0, screen.width, screen.height)
    // fast_vision（含 run_steps 顶层透传）且未指定控件目标时走零无障碍树直滑快车道：绕开 ANR 应用的 roots() 级联超时
    if (
        (fastVisionOverride || parseObserveMode(a) == ObserveMode.FAST_VISION) &&
            target == ControlTarget.Unset
    ) {
        val stroke =
            ScrollPlan.stroke(whole.inset(0.1f, 0.15f), direction, amount)
                ?: return ScrollOutcome(error = "可滚动的区域太小，滑不动")
        val settleState =
            if (settleAfterFastVision) {
                val pinned = pinTargetForAction()
                Triple(
                    pinned,
                    pinned.screen?.frameCount ?: 0L,
                    UiSettleTracker.beginAction(pinned.displayId),
                )
            } else null
        drag(screen, stroke, GestureMotionSpec.DEFAULT_SCROLL_ACTION_MS, holdMs = SCROLL_HOLD_MS)
            ?.let {
                return ScrollOutcome(error = it)
            }
        // 单步 scroll 在 PhoneToolsDispatch 中 settleMs=0 需显式等落定；run_steps 已有步间/末步等待时不重复 settle
        if (settleState != null) {
            fastSettleAfterAction(
                settleState.first,
                settleState.second,
                settleState.third,
                fallbackMs = 180L,
                maxWaitMs = 350L,
            )
        }
        notes += "已${direction.word}滑动"
        return ScrollOutcome()
    }
    val roots =
        observer.roots(targetDisplay, dropCache = true, enableIfOff = true)
            ?: return ScrollOutcome(error = "无障碍服务没有开启，滚动以后核对不了；可以先用 swipe")
    val container =
        when (target) {
            is ControlTarget.Index,
            is ControlTarget.Find -> {
                val item =
                    if (target is ControlTarget.Index) {
                        val resolved = target(screen, target.index, notes)
                        if (resolved == null && latest.isEmpty()) {
                            notes += "当前无控件树编号，已改为滚动主列表；视觉模式下 scroll 可省略 node"
                            null
                        } else {
                            resolved
                                ?: return ScrollOutcome(
                                    error = "没有编号 ${target.index} 的控件，先用 screen 重新看一下屏幕",
                                )
                        }
                    } else
                        locate(
                            screen,
                            (target as ControlTarget.Find).selector,
                            ControlPurpose.SCROLL,
                            notes,
                        )
                if (item == null) {
                    ScreenControls.mainScrollable(roots, direction, whole)
                } else {
                    // 有的列表（自绘的、包了一层的）不报可滚动：照样在整屏中间滑，看内容动没动
                    val around = item.node?.let { ScreenControls.scrollableAround(it, direction) }
                    if (around == null) notes += "这个控件外面没有报可滚动的列表，改为在整屏中间滑"
                    around
                }
            }
            else -> ScreenControls.mainScrollable(roots, direction, whole)
        }
    // 后台虚拟屏树模式滚后改用 awaitFrameStable 替代重型 UiSettleTracker(240/160/1600)，并复用滚后 roots 消除二次 dropCache
    val bgScreen = if (onAgentDisplay) screenRef?.takeIf { it.alive } else null
    val frameBefore = bgScreen?.frameCount ?: 0L
    val waitAfterScroll: (() -> Unit)? =
        if (bgScreen != null) {
            {
                bgScreen.awaitFrameStable(
                    afterFrameCount = frameBefore,
                    quietMs = 110L,
                    initialWaitMs = 140L,
                    maxWaitMs = 450L,
                )
                Unit
            }
        } else {
            null
        }
    val liveDisplayAfter = requireLiveDisplayId()
    val (report, problem) =
        ScreenControls.scroll(
            roots = {
                observer
                    .roots(requireLiveDisplayId(), dropCache = false, enableIfOff = false)
                    .orEmpty()
            },
            container = container,
            direction = direction,
            amount = amount,
            screen = whole,
            displayId = liveDisplayAfter,
            onActionScroll = { stroke ->
                requireLiveDisplayId()
                mark(
                    screen = screen,
                    x = stroke.x1,
                    y = stroke.y1,
                    endX = stroke.x2,
                    endY = stroke.y2,
                    swipe = true,
                    durationMs = GestureMotionSpec.DEFAULT_SCROLL_ACTION_MS,
                    isScrollAction = true,
                )
            },
            beforeRoots = roots,
            waitAfterScroll = waitAfterScroll,
            afterRootsProvider = {
                observer
                    .roots(requireLiveDisplayId(), dropCache = true, enableIfOff = false)
                    .orEmpty()
            },
        ) { stroke, ms ->
            drag(screen, stroke, ms, holdMs = SCROLL_HOLD_MS) == null
        }
    if (report == null) return ScrollOutcome(error = problem ?: "滚动失败")
    notes += scrollSummary(report.result, report.atEnd, direction)
    return ScrollOutcome(afterRoots = report.afterRoots?.let { liveDisplayAfter to it })
}

private const val SCROLL_HOLD_MS = 150L
