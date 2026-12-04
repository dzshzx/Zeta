package com.dzshzx.zeta.ui.overlay

/** 展开画面里后台屏幕画布的尺寸（dp）。 */
internal data class StageSize(val width: Float, val height: Float)

/**
 * 胶囊和它的窗口的尺寸计算（纯函数，单元测试覆盖）。
 *
 * 宽度：收起时跟着内容走，最宽 [COLLAPSED_MAX_WIDTH_DP]（照 HyperOS 超级岛收起时的比例，一句步骤加一行尾句放得下）；展开后是固定的两档，只有按钮时
 * [CONTROLS_WIDTH_DP]，有后台屏幕画面时 [STAGE_WIDTH_DP]。窗口比胶囊左右各宽 [SIDE_MARGIN_DP] 给阴影，胶囊在窗口里水平居中，窗口按
 * Gravity.CENTER_HORIZONTAL 在屏幕上居中，两层都左右对称，所以胶囊相对屏幕严格居中。
 *
 * 展开画面：竖屏时画布高 336dp（照 Eta）；横屏时屏幕只有三百多dp 高，按固定高度会把下面的按钮挤出屏幕，
 * 所以画布高度按屏幕剩下的高度收小。宽度受展开胶囊的内宽限制：后台屏幕是横的时候按宽度算高，比例不变形。
 */
internal object CapsuleLayout {
    /** 收起时最宽多少：再长的步骤和尾句省略。 */
    const val COLLAPSED_MAX_WIDTH_DP = 232f

    /** 展开后只有补充、暂停·继续、停止几个键（和补充输入）时的宽度。 */
    const val CONTROLS_WIDTH_DP = 272f

    /** 展开后有后台屏幕画面时的宽度。 */
    const val STAGE_WIDTH_DP = 296f

    /** 胶囊左右各留给阴影的透明边距。 */
    const val SIDE_MARGIN_DP = 12f

    /** 展开画面窗口里画布以外的高度：标题行、画框留白、下方一行、按钮行和阴影边距（照 Eta 的字体量出来的 523 - 336）。 */
    const val STAGE_CHROME_DP = 187f

    const val STAGE_CANVAS_MAX_HEIGHT_DP = 336f

    /** 再矮就看不清了：宁可让窗口超出屏幕底边一点，也不把画布缩成一条。 */
    const val STAGE_CANVAS_MIN_HEIGHT_DP = 96f

    /** 展开后控制区左右各留的内边距。 */
    const val CONTROLS_PADDING_DP = 12f

    /** 展开画面里画框左右各留的空。 */
    const val STAGE_FRAME_PADDING_DP = 10f

    /** 画布最宽：展开胶囊减去控制区和画框两侧的留白。 */
    const val STAGE_CANVAS_MAX_WIDTH_DP =
        STAGE_WIDTH_DP - 2 * CONTROLS_PADDING_DP - 2 * STAGE_FRAME_PADDING_DP

    /** 窗口下沿离屏幕底边至少留这么多。 */
    const val BOTTOM_GAP_DP = 8f

    /** 后台屏幕的宽高比读不到时，按常见手机屏算。 */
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

    /** 展开画面时窗口的高度档（dp）。 */
    fun stageWindowHeight(canvas: StageSize): Float = STAGE_CHROME_DP + canvas.height

    /** 胶囊本身的宽度（dp）。[contentWidth] 是收起时内容本来要多宽（不受限时量出来的）。 */
    fun capsuleWidth(expanded: Boolean, hasScreen: Boolean, contentWidth: Float): Float =
        when {
            expanded && hasScreen -> STAGE_WIDTH_DP
            expanded -> CONTROLS_WIDTH_DP
            else -> contentWidth.coerceAtMost(COLLAPSED_MAX_WIDTH_DP)
        }

    /** 窗口的宽度（dp）：这一档胶囊最宽时加上两侧阴影边距。收起时按上限给，不跟着内容一起变：每次改窗口尺寸都要整窗重新布局，内容一变就改会卡。 */
    fun windowWidth(expanded: Boolean, hasScreen: Boolean): Float =
        capsuleWidth(expanded, hasScreen, COLLAPSED_MAX_WIDTH_DP) + 2 * SIDE_MARGIN_DP
}
