package com.dzshzx.zeta.devicetest.kit

class ZetaWindows(
    val overlays: Set<String>,
    /** 测试版自己的 Activity 窗口有几个；force-stop、finish 后还要挂一阵、标着 EXITING 正在撤的不算。 */
    val activities: Int,
) {
    override fun toString() = "悬浮层 $overlays，界面窗口 $activities 个"

    companion object {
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
