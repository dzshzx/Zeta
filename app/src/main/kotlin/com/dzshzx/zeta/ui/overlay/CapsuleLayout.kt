package com.dzshzx.zeta.ui.overlay

internal data class StageSize(val width: Float, val height: Float)

internal object CapsuleLayout {
    const val COLLAPSED_MAX_WIDTH_DP = 232f
    const val COLLAPSED_MIN_HEIGHT_DP = 36f

    /** 无虚拟屏时的侧边磁吸挂件：44×44dp 正圆灵动扣。 */
    const val DOCKED_WIDTH_DP = 44f
    const val DOCKED_HEIGHT_DP = 44f
    const val DOCKED_CORNER_DP = 22f

    /** 有虚拟屏时的侧边磁吸挂件：48×86dp 竖向画中画卡片（3dp 留白衬底 + 8dp 内画框 + 顶部 14×5dp 微型状态岛）。 */
    const val DOCKED_PIP_WIDTH_DP = 48f
    const val DOCKED_PIP_HEIGHT_DP = 86f
    const val DOCKED_PIP_CORNER_DP = 12f
    const val DOCKED_PIP_PAD_DP = 3f
    const val DOCKED_PIP_INNER_CORNER_DP = 8f
    const val DOCKED_PIP_ISLAND_WIDTH_DP = 14f
    const val DOCKED_PIP_ISLAND_HEIGHT_DP = 5f

    /** 贴物理屏边的半隐光刃耳标：20×58dp（外边直切 0dp、内角 12dp），居中 3×22dp 呼吸光刃，触摸时脉冲至 4.2×28dp。 */
    const val EDGE_PEEK_WIDTH_DP = 20f
    const val EDGE_PEEK_HEIGHT_DP = 58f
    const val EDGE_PEEK_CORNER_DP = 12f
    const val EDGE_PEEK_BLADE_WIDTH_DP = 3f
    const val EDGE_PEEK_BLADE_HEIGHT_DP = 22f
    const val EDGE_PEEK_BLADE_ACTIVE_WIDTH_DP = 4.2f
    const val EDGE_PEEK_BLADE_ACTIVE_HEIGHT_DP = 28f
    const val EDGE_PEEK_INNER_BLEED_DP = 28f
    const val EDGE_PEEK_VERTICAL_BLEED_DP = 12f

    /** 拖动时相对顶中锚点位移进入/完成 Smoothstep 流变的距离（dp）。 */
    const val MORPH_START_DP = 20f
    const val MORPH_END_DP = 108f

    /** 后台虚拟屏激活且处于 Home 未手动定位时，自动归边延迟与纵向比例。 */
    const val AUTO_DOCK_DELAY_MS = 1_600L
    const val AUTO_DOCK_Y = 0.12f

    /** 胶囊卡片内自带上下 6dp 触控留白；窗口再加顶部 8dp、底部 10dp 投影 bleed，合计顶部 14dp / 底部 16dp，不裁切 12dp 投影。 */
    const val CARD_TOUCH_PAD_V_DP = 6f
    const val CARD_TOUCH_PAD_TOTAL_V_DP = CARD_TOUCH_PAD_V_DP * 2
    const val WINDOW_SHADOW_BLEED_TOP_DP = 8f
    const val WINDOW_SHADOW_BLEED_BOTTOM_DP = 10f
    const val WINDOW_SHADOW_BLEED_V_DP = WINDOW_SHADOW_BLEED_TOP_DP + WINDOW_SHADOW_BLEED_BOTTOM_DP
    const val CARD_TOP_OFFSET_DP = WINDOW_SHADOW_BLEED_TOP_DP + CARD_TOUCH_PAD_V_DP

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

    /** 侧边磁吸挂件（SideMini）的宽：无屏 44dp 正圆，有屏 48dp 竖向画中画。 */
    fun dockedWidth(hasScreen: Boolean): Float =
        if (hasScreen) DOCKED_PIP_WIDTH_DP else DOCKED_WIDTH_DP

    /** 侧边磁吸挂件（SideMini）的高：无屏 44dp 正圆，有屏 86dp 竖向画中画。 */
    fun dockedHeight(hasScreen: Boolean): Float =
        if (hasScreen) DOCKED_PIP_HEIGHT_DP else DOCKED_HEIGHT_DP

    /** 侧边磁吸挂件（SideMini）的圆角：无屏 22dp 正圆，有屏 12dp（ZetaCorner.Nested）。 */
    fun dockedCorner(hasScreen: Boolean): Float =
        if (hasScreen) DOCKED_PIP_CORNER_DP else DOCKED_CORNER_DP

    fun dockedWindowWidth(hasScreen: Boolean): Float = dockedWidth(hasScreen) + 2 * SIDE_MARGIN_DP

    fun dockedWindowHeight(hasScreen: Boolean): Float =
        dockedHeight(hasScreen) + CARD_TOUCH_PAD_TOTAL_V_DP + WINDOW_SHADOW_BLEED_V_DP

    fun edgePeekWindowWidth(): Float = EDGE_PEEK_WIDTH_DP + EDGE_PEEK_INNER_BLEED_DP

    fun edgePeekWindowHeight(): Float = EDGE_PEEK_HEIGHT_DP + 2 * EDGE_PEEK_VERTICAL_BLEED_DP

    fun windowWidth(expanded: Boolean, hasScreen: Boolean): Float =
        capsuleWidth(expanded, hasScreen, COLLAPSED_MAX_WIDTH_DP) + 2 * SIDE_MARGIN_DP
}
