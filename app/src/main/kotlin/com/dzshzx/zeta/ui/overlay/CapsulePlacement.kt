package com.dzshzx.zeta.ui.overlay

import com.dzshzx.zeta.phone.Box
import kotlin.math.abs
import kotlin.math.roundToInt

/**
 * 胶囊放在哪：[x]、[y] 是在能放的范围里走了几成（0 是贴左、贴上，1 是贴右、贴下），不是像素：转屏、展开变大以后照样算得出地方。 [docked] 是停靠在侧边，收成一个小标记（x
 * 只会是 0 或 1）。
 */
internal data class CapsuleSpot(val x: Float, val y: Float, val docked: Boolean = false) {
    fun encode(): String = "$x,$y,$docked"

    companion object {
        /** 没挪过时的位置：状态栏下面正中。 */
        val Home = CapsuleSpot(0.5f, 0f)

        fun decode(text: String): CapsuleSpot {
            val parts = text.split(',')
            val x = parts.getOrNull(0)?.toFloatOrNull()?.takeIf { it in 0f..1f } ?: return Home
            val y = parts.getOrNull(1)?.toFloatOrNull()?.takeIf { it in 0f..1f } ?: return Home
            val docked = parts.getOrNull(2) == "true"
            return CapsuleSpot(if (docked) x.roundToInt().toFloat() else x, y, docked)
        }
    }
}

/** 屏幕四边要让开的宽度（像素）。 */
internal data class Edges(
    val left: Int = 0,
    val top: Int = 0,
    val right: Int = 0,
    val bottom: Int = 0,
)

/** 胶囊的位置怎么算，只看数。[Box] 里的尺寸都是像素，胶囊的宽高含四周留的空。 */
internal object CapsulePlacement {
    /**
     * 能放的范围：上面让开状态栏和挖孔，下面让开导航条，左右让开挖孔和返回手势的热区（[gestures]）； [sideMargin]
     * 是胶囊自己左右已经留的空，热区里算上它。[imeTop] 是键盘的上沿，开着时下面到它为止。
     */
    fun area(
        width: Int,
        height: Int,
        safe: Edges,
        gestures: Edges,
        sideMargin: Int,
        imeTop: Int?,
    ): Box {
        val left = maxOf(safe.left, gestures.left - sideMargin, 0)
        val right = width - maxOf(safe.right, gestures.right - sideMargin, 0)
        val bottom = minOf(height - safe.bottom, imeTop ?: Int.MAX_VALUE)
        return Box(left, safe.top, right, maxOf(bottom, safe.top))
    }

    /** 宽 [size] 的东西放在 [from]..[to] 里 [fraction] 那个位置时的起点；放不下时从 [from] 起。 */
    fun start(from: Int, to: Int, size: Int, fraction: Float): Int =
        from + (maxOf(0, to - from - size) * fraction).roundToInt()

    /** [start] 的反算；没有余地可走时返回 [otherwise]。 */
    fun fraction(from: Int, to: Int, size: Int, start: Int, otherwise: Float): Float {
        val room = to - from - size
        return if (room <= 0) otherwise else ((start - from) / room.toFloat()).coerceIn(0f, 1f)
    }

    /**
     * 拖到 ([left], [top]) 松手后放在哪。被推到侧边，或者带着速度甩向侧边（[velocity]，像素每秒）就停靠；放回顶部正中附近时归位。 [width] ×
     * [height] 是拖着的胶囊，[restWidth] 是它展成普通胶囊时的宽（从停靠处拖出来的这时还小），按中心对齐。
     */
    fun release(
        area: Box,
        left: Int,
        top: Int,
        width: Int,
        height: Int,
        restWidth: Int,
        velocity: Float,
        snap: Int,
        canDock: Boolean,
    ): CapsuleSpot {
        val y = fraction(area.top, area.bottom, height, top, 0f)
        if (canDock) {
            val landing = left + velocity * FLING_S
            if (landing <= area.left) return CapsuleSpot(0f, y, docked = true)
            if (landing + width >= area.right) return CapsuleSpot(1f, y, docked = true)
        }
        val center = left + width / 2
        if (abs(center - (area.left + area.right) / 2) <= snap && top - area.top <= snap)
            return CapsuleSpot.Home
        return CapsuleSpot(
            fraction(area.left, area.right, restWidth, center - restWidth / 2, 0.5f),
            y,
        )
    }

    /** 松手后按当时的速度再滑出去这么久，看会不会碰到侧边。 */
    private const val FLING_S = 0.12f
}
