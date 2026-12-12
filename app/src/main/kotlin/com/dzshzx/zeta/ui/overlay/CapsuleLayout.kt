package com.dzshzx.zeta.ui.overlay

internal data class StageSize(val width: Float, val height: Float)

internal object CapsuleLayout {
    const val COLLAPSED_MAX_WIDTH_DP = 232f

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

    fun windowWidth(expanded: Boolean, hasScreen: Boolean): Float =
        capsuleWidth(expanded, hasScreen, COLLAPSED_MAX_WIDTH_DP) + 2 * SIDE_MARGIN_DP
}
