package com.dzshzx.zeta.devicetest.kit

class ZetaWindows(
    val overlays: Set<String>,
    /** 测试版自己的 Activity 窗口有几个；force-stop、finish 后还要挂一阵、标着 EXITING 正在撤的不算。 */
    val activities: Int,
) {
    override fun toString() = "悬浮层 $overlays，界面窗口 $activities 个"

    companion object {
        val FORBIDDEN_OVERLAYS = setOf("ZetaEdgeGlow", "ZetaGestureIndicator")
        val MAIN_NOISE_OVERLAYS = FORBIDDEN_OVERLAYS + "ZetaCapsule"

        fun now(): ZetaWindows =
            parse(Device.sh("dumpsys window windows | grep -E 'Window\\{' || true").lines())

        fun parse(lines: List<String>): ZetaWindows {
            val overlays =
                lines
                    .mapNotNull {
                        Regex("""Window\{.* (Zeta[A-Za-z]+)\}""").find(it)?.groupValues?.get(1)
                    }
                    .toSet()
            val activities = lines.count { it.contains(" ${Zeta.PKG}/") && !it.contains("EXITING") }
            return ZetaWindows(overlays, activities)
        }
    }
}

/**
 * 主屏（屏号 0）上拿着输入焦点的窗口的标题（`dumpsys window displays` 里屏 0 的 mCurrentFocus，Activity 的写成「包名/类名」）；没有时为
 * null。按键（`input keyevent`）发给它：Activity 到了前台、窗口还没画出来拿到焦点时按的键会落到原先有焦点的窗口上。
 */
fun Zeta.focusedWindow(): String? =
    Device.sh(
            "dumpsys window displays | awk '/^ *Display: mDisplayId=/ { d = $2 } d ~ /^mDisplayId=0$/ && /mCurrentFocus=/ { print; exit }'",
        )
        .let { Regex("""Window\{\S+ \S+ ([^}]+)\}""").find(it)?.groupValues?.get(1) }

/** 一个窗口在屏幕上的位置（像素）。 */
data class WindowFrame(val left: Int, val top: Int, val right: Int, val bottom: Int) {
    val width
        get() = right - left

    val height
        get() = bottom - top

    val centerX
        get() = (left + right) / 2

    val centerY
        get() = (top + bottom) / 2

    companion object {
        /** 标题是 [title] 的窗口此刻在哪；没有这个窗口时为 null。 */
        fun of(title: String): WindowFrame? =
            parse(Device.sh("dumpsys window windows").lines(), title)

        internal fun parse(lines: List<String>, title: String): WindowFrame? {
            val head = lines.indexOfFirst {
                Regex("""^\s*Window #\d+ .* $title\}:""").find(it) != null
            }
            if (head < 0) return null
            return lines
                .drop(head + 1)
                .takeWhile { !it.contains(Regex("""^\s*Window #\d+ """)) }
                .firstNotNullOfOrNull {
                    Regex("""[ \[]frame=\[(-?\d+),(-?\d+)\]\[(-?\d+),(-?\d+)\]""").find(it)
                }
                ?.destructured
                ?.let { (l, t, r, b) -> WindowFrame(l.toInt(), t.toInt(), r.toInt(), b.toInt()) }
        }
    }
}
