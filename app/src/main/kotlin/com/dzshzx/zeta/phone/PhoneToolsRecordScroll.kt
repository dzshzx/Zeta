// PhoneTools 的录屏（screen_record）和滚动（scroll，滚完核对动没动、到没到头）。

package com.dzshzx.zeta.phone

import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.phone.PhoneTools.Screen
import com.dzshzx.zeta.phone.tools.toolFailure
import kotlinx.serialization.json.JsonObject

/** screen_record：start 录当前屏幕（后台屏幕或主屏），stop 停下、把 mp4 交给 Claude。 */
internal fun PhoneTools.record(a: JsonObject): JsonObject {
    if (a.str("action") != "start") return recorder.stop(a.str("action"))
    ready()?.let {
        return toolFailure(it)
    }
    val target =
        if (onAgentDisplay)
            RecordTarget.Background(
                (screenRef as? VirtualScreen)?.takeIf { it.alive }
                    ?: return toolFailure(lostAgentDisplay() ?: "后台屏幕没了"),
            )
        else RecordTarget.Main(mainDisplay)
    return recorder.start(target, a.int("time_limit_seconds"))
}

/**
 * 按内容方向滚动（down 露出下面的内容）：给了 node、match 或 id 就滚那个控件所在的列表，否则滚屏上的主列表。 滚完核对有没有真的动、动了多少、到没到头，写进 [notes]。
 */
internal fun PhoneTools.scroll(screen: Screen, a: JsonObject, notes: MutableList<String>): String? {
    val direction =
        ScrollDirection.parse(a.str("direction")) ?: return "direction 要是 up、down、left 或 right"
    val amount = ScrollAmount.parse(a.str("amount")) ?: return "amount 只能是 page 或 small"
    val target = ControlTarget.parse(a, allowPoint = false).let { it.value ?: return it.problem }
    val roots =
        observer.roots(display, dropCache = true, enableIfOff = true)
            ?: return "无障碍服务没有开启，滚动以后核对不了；可以先用 swipe"
    val whole = Box(0, 0, screen.width, screen.height)
    val container =
        when (target) {
            is ControlTarget.Index,
            is ControlTarget.Find -> {
                val item =
                    if (target is ControlTarget.Index) {
                        listed(target.index) ?: return "没有编号 ${target.index} 的控件，先用 screen 重新看一下屏幕"
                    } else
                        locate(
                            screen,
                            (target as ControlTarget.Find).selector,
                            ControlPurpose.SCROLL,
                            notes,
                        )
                // 有的列表（自绘的、包了一层的）不报可滚动：照样在整屏中间滑，看内容动没动
                val around = item.node?.let(ScreenControls::scrollableAround)
                if (around == null) notes += "这个控件外面没有报可滚动的列表，改为在整屏中间滑"
                around
            }
            else -> ScreenControls.mainScrollable(roots, direction, whole)
        }
    // 滑到头按住一下再抬手：不甩出惯性，滚多少就是手指走的那么多
    val (report, problem) =
        ScreenControls.scroll(
            { observer.roots(display, dropCache = false, enableIfOff = false).orEmpty() },
            container,
            direction,
            amount,
            whole,
        ) { stroke, ms ->
            drag(screen, stroke, ms, holdMs = SCROLL_HOLD_MS) == null
        }
    if (report == null) return problem ?: "滚动失败"
    notes += scrollSummary(report.result, report.atEnd, direction, screen::toModel)
    return null
}

/** 滚动手势滑到头后按住多久再抬手。 */
private const val SCROLL_HOLD_MS = 150L
