package com.dzshzx.zeta.ui.overlay

import android.view.WindowManager

internal data class ExclusionBounds(
    val left: Int,
    val top: Int,
    val right: Int,
    val bottom: Int,
) {
    val isEmpty: Boolean
        get() = right <= left || bottom <= top

    val height: Int
        get() = (bottom - top).coerceAtLeast(0)
}

internal enum class OverlayGestureForm {
    Normal,
    SideMini,
    EdgePeek,
}

/** `SideMini` 外侧透明延伸布局：在保持视觉卡片像素位不变的前提下，将窗口透明外缘延至物理屏边（或横屏挖孔边界），消除系统侧滑手势盲区。 */
internal data class SideMiniPlacement(
    val windowWidthPx: Int,
    val windowXPx: Int,
    val bleedLeftPx: Int,
    val bleedRightPx: Int,
)

internal fun Int.withWindowFlag(flag: Int, enabled: Boolean): Int =
    if (enabled) this or flag else this and flag.inv()

/**
 * 悬浮窗口焦点与手势排除不变量（纯逻辑，独立于 Android 运行时以便 JVM 单测守护）：
 * 1. 结果卡片窗口始终携带 `FLAG_NOT_FOCUSABLE` 与 `FLAG_NOT_TOUCH_MODAL`，且不带
 *    `FLAG_ALT_FOCUSABLE_IM`，绝不抢夺焦点或打断外部/胶囊输入；
 * 2. 侧边贴靠的 [OverlayGestureForm.EdgePeek] 与 [OverlayGestureForm.SideMini] 在稳态可见时均须申报高度 ≤ 200dp
 *    的系统手势排除区， 防止侧滑返回误触退回桌面；展开、拖曳、全屏接力、避让或退场时清空排除区；
 * 3. 横屏 [OverlayGestureForm.EdgePeek] 水平坐标须避开 `displayCutout`，防止耳标压进前摄挖孔。
 */
internal object OverlayWindowPolicy {
    fun resultCardFlags(baseFlags: Int, touchable: Boolean = true): Int =
        (baseFlags or
                WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE or
                WindowManager.LayoutParams.FLAG_NOT_TOUCH_MODAL)
            .withWindowFlag(WindowManager.LayoutParams.FLAG_ALT_FOCUSABLE_IM, false)
            .withWindowFlag(WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE, !touchable)

    fun isResultCardNonFocusable(flags: Int): Boolean =
        (flags and WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE) != 0 &&
            (flags and WindowManager.LayoutParams.FLAG_NOT_TOUCH_MODAL) != 0 &&
            (flags and WindowManager.LayoutParams.FLAG_ALT_FOCUSABLE_IM) == 0

    fun edgePeekWindowX(
        screenWidth: Int,
        width: Int,
        leftEdge: Boolean,
        cutoutLeft: Int = 0,
        cutoutRight: Int = 0,
    ): Int {
        val centerOffset = (screenWidth - width) / 2
        val maxInset = (screenWidth - width).coerceAtLeast(0)
        val safeLeft = cutoutLeft.coerceIn(0, maxInset)
        val safeRight = cutoutRight.coerceIn(0, maxInset)
        return if (leftEdge) safeLeft - centerOffset
        else screenWidth - safeRight - width - centerOffset
    }

    /**
     * 计算稳态 `SideMini` 的窗口宽度、相对居中 `lp.x` 与外侧透明延伸像素：
     * - 竖屏/无挖孔侧：外缘直抵物理屏边（左 `0` / 右 `screenWidth`），使 `systemGestureExclusionRects` 完整覆盖侧缘消除盲区；
     * - 横屏有挖孔侧：外缘严格止于 `cutoutLeft` / `screenWidth - cutoutRight`，绝不侵入前摄挖孔区；
     * - 视觉卡片仍稳留在 `[areaLeft, areaLeft + baseWidth]` / `[areaRight - baseWidth, areaRight]`
     *   原像素位，零视觉偏移。
     */
    fun sideMiniWindowPlacement(
        screenWidth: Int,
        baseWidth: Int,
        areaLeft: Int,
        areaRight: Int,
        leftEdge: Boolean,
        cutoutLeft: Int = 0,
        cutoutRight: Int = 0,
    ): SideMiniPlacement {
        val safeBase = baseWidth.coerceAtLeast(1)
        if (screenWidth <= 0) return SideMiniPlacement(safeBase, 0, 0, 0)
        return if (leftEdge) {
            val cardLeft = areaLeft.coerceIn(0, (screenWidth - safeBase).coerceAtLeast(0))
            val outerEdge = cutoutLeft.coerceIn(0, cardLeft)
            val bleedLeft = (cardLeft - outerEdge).coerceAtLeast(0)
            val winW = safeBase + bleedLeft
            val centerOffset = (screenWidth - winW) / 2
            SideMiniPlacement(
                windowWidthPx = winW,
                windowXPx = outerEdge - centerOffset,
                bleedLeftPx = bleedLeft,
                bleedRightPx = 0,
            )
        } else {
            val cardRight = areaRight.coerceIn(safeBase.coerceAtMost(screenWidth), screenWidth)
            val cardLeft = (cardRight - safeBase).coerceAtLeast(0)
            val outerEdge =
                (screenWidth - cutoutRight.coerceAtLeast(0)).coerceIn(cardRight, screenWidth)
            val bleedRight = (outerEdge - cardRight).coerceAtLeast(0)
            val winW = safeBase + bleedRight
            val centerOffset = (screenWidth - winW) / 2
            SideMiniPlacement(
                windowWidthPx = winW,
                windowXPx = cardLeft - centerOffset,
                bleedLeftPx = 0,
                bleedRightPx = bleedRight,
            )
        }
    }

    fun sideMiniExclusionBounds(
        windowWidthPx: Int,
        windowHeightPx: Int,
        topBleedPx: Int,
        bottomBleedPx: Int,
        maxHeightPx: Int,
        sideMiniRect: ExclusionBounds? = null,
    ): ExclusionBounds? {
        if (windowWidthPx <= 0 || windowHeightPx <= 0 || maxHeightPx <= 0) return null
        val rawTop =
            sideMiniRect?.takeIf { !it.isEmpty }?.top?.coerceIn(0, windowHeightPx)
                ?: topBleedPx.coerceIn(0, windowHeightPx)
        val rawBottom =
            sideMiniRect?.takeIf { !it.isEmpty }?.bottom?.coerceIn(rawTop, windowHeightPx)
                ?: (windowHeightPx - bottomBleedPx).coerceIn(rawTop, windowHeightPx)
        val top = if (rawBottom > rawTop) rawTop else 0
        val bottom = if (rawBottom > rawTop) rawBottom else windowHeightPx
        val (clampedTop, clampedBottom) =
            CapsulePlacement.clampExclusionHeight(top, bottom, maxHeightPx)
        return ExclusionBounds(0, clampedTop, windowWidthPx, clampedBottom).takeIf { !it.isEmpty }
    }

    fun gestureExclusionBounds(
        shown: Boolean,
        expanded: Boolean,
        dragging: Boolean,
        materializing: Boolean,
        yielded: Boolean,
        form: OverlayGestureForm,
        edgePeekRect: ExclusionBounds?,
        windowWidthPx: Int,
        windowHeightPx: Int,
        topBleedPx: Int,
        bottomBleedPx: Int,
        maxHeightPx: Int,
        sideMiniRect: ExclusionBounds? = null,
    ): ExclusionBounds? {
        if (!shown || expanded || dragging || materializing || yielded || maxHeightPx <= 0) {
            return null
        }
        return when (form) {
            OverlayGestureForm.EdgePeek ->
                edgePeekRect
                    ?.takeIf { !it.isEmpty }
                    ?.let { raw ->
                        val (top, bottom) =
                            CapsulePlacement.clampExclusionHeight(raw.top, raw.bottom, maxHeightPx)
                        ExclusionBounds(raw.left, top, raw.right, bottom).takeIf { !it.isEmpty }
                    }
            OverlayGestureForm.SideMini ->
                sideMiniExclusionBounds(
                    windowWidthPx = windowWidthPx,
                    windowHeightPx = windowHeightPx,
                    topBleedPx = topBleedPx,
                    bottomBleedPx = bottomBleedPx,
                    maxHeightPx = maxHeightPx,
                    sideMiniRect = sideMiniRect,
                )
            OverlayGestureForm.Normal -> null
        }
    }
}
