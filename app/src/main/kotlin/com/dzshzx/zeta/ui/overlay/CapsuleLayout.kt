package com.dzshzx.zeta.ui.overlay

internal data class StageSize(val width: Float, val height: Float)

internal object CapsuleLayout {
    const val COLLAPSED_MAX_WIDTH_DP = 232f

    /** 和胶囊一样高，正好一个圆：12 的标记，两边各留 16。 */
    const val DOCKED_WIDTH_DP = 44f

    /** 12 + 标记 12 + 8 + 缩略画面 18 + 10。 */
    const val DOCKED_WIDTH_LENS_DP = 60f

    const val CONTROLS_WIDTH_DP = 272f

    const val STAGE_WIDTH_DP = 296f

    const val SIDE_MARGIN_DP = 12f

    const val STAGE_CHROME_DP = 187f

    const val STAGE_CANVAS_MAX_HEIGHT_DP = 336f

    const val STAGE_CANVAS_MIN_HEIGHT_DP = 96f

    const val CONTROLS_PADDING_DP = 12f

    const val STAGE_FRAME_PADDING_DP = 10f

    const val STAGE_CANVAS_MAX_WIDTH_DP =
        STAGE_WIDTH_DP - 2 * CONTROLS_PADDING_DP - 2 * STAGE_FRAME_PADDING_DP

    const val BOTTOM_GAP_DP = 8f

    const val DEFAULT_RATIO = 9f / 19.5f

    /** 画布尺寸：[ratio] 是后台屏幕的宽 / 高，[screenHeightDp] 是胶囊所在屏幕的高，[topDp] 是胶囊窗口的上沿（状态栏下沿）。 */
    fun stageCanvas(ratio: Float, screenHeightDp: Float, topDp: Float): StageSize {
        val r = if (ratio.isFinite() && ratio > 0f) ratio.coerceIn(0.3f, 3f) else DEFAULT_RATIO
        val room = screenHeightDp - topDp - STAGE_CHROME_DP - BOTTOM_GAP_DP
        val maxHeight = room.coerceIn(STAGE_CANVAS_MIN_HEIGHT_DP, STAGE_CANVAS_MAX_HEIGHT_DP)
        return if (maxHeight * r <= STAGE_CANVAS_MAX_WIDTH_DP) {
            StageSize(maxHeight * r, maxHeight)
        } else {
            StageSize(STAGE_CANVAS_MAX_WIDTH_DP, STAGE_CANVAS_MAX_WIDTH_DP / r)
        }
    }

    fun stageWindowHeight(canvas: StageSize): Float = STAGE_CHROME_DP + canvas.height

    fun capsuleWidth(expanded: Boolean, hasScreen: Boolean, contentWidth: Float): Float =
        when {
            expanded && hasScreen -> STAGE_WIDTH_DP
            expanded -> CONTROLS_WIDTH_DP
            else -> contentWidth.coerceAtMost(COLLAPSED_MAX_WIDTH_DP)
        }

    /** 停靠时的小标记有多宽：状态标记，有后台屏幕时加上缩略画面。 */
    fun dockedWidth(hasScreen: Boolean): Float =
        if (hasScreen) DOCKED_WIDTH_LENS_DP else DOCKED_WIDTH_DP

    fun dockedWindowWidth(hasScreen: Boolean): Float = dockedWidth(hasScreen) + 2 * SIDE_MARGIN_DP

    fun windowWidth(expanded: Boolean, hasScreen: Boolean): Float =
        capsuleWidth(expanded, hasScreen, COLLAPSED_MAX_WIDTH_DP) + 2 * SIDE_MARGIN_DP
}
