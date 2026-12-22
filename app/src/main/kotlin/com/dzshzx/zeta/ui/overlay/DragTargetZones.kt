package com.dzshzx.zeta.ui.overlay

import com.dzshzx.zeta.phone.OverlayPhase
import kotlin.math.hypot
import kotlin.math.roundToInt

/** 底部拖曳伴生磁吸圆环的命中分区。 */
internal enum class DragTargetZone {
    NONE,
    PAUSE_TOGGLE,
    HIDE_EDGE,
}

/** 松手命中左环时对焦点执行的控制动作。 */
internal enum class DragPauseAction {
    NONE,
    PAUSE,
    RESUME,
    RESUME_AUTO,
}

/** 松手命中底部磁吸环后的结构化执行结果。 */
internal data class DragDropOutcome(
    val pauseAction: DragPauseAction,
    val landingSpot: CapsuleSpot,
    val persistSpot: Boolean,
    val protectedHeldTask: Boolean = false,
)

/** 底部双磁吸圆环的屏幕像素几何布局（居中并排，位于导航栏安全区上方）。 */
internal data class DragTargetGeometry(
    val pauseCenterX: Float,
    val pauseCenterY: Float,
    val hideCenterX: Float,
    val hideCenterY: Float,
    val ringRadiusPx: Float,
    val enterRadiusPx: Float,
    val exitRadiusPx: Float,
    val overlayWidthPx: Int,
    val overlayHeightPx: Int,
)

/** 单帧拖拽采样对底部磁吸环的命中评估与软磁吸牵引偏移。 */
internal data class DragTargetEvaluation(
    val activeZone: DragTargetZone,
    val pullX: Float,
    val pullY: Float,
)

/**
 * 底部拖曳磁吸隐藏/暂停双环的纯几何与状态判定（纯 JVM 单测全覆盖）：
 * - 左环（暂停/继续/交还）与右环（贴边收起）水平居中并排，圆环直径 `64dp`、间距 `44dp`；
 * - 捕获半径 `72dp`、退出迟滞半径 `88dp`（`16dp` 迟滞带防止边界抖动）；
 * - 软磁吸牵引系数 `0.35f`；
 * - 暂停/接管态保护：松手命中右环或左环后绝不隐藏已暂停任务，始终落位至可见的 `SideMini`。
 */
internal object DragTargetZones {
    const val RING_DIAMETER_DP = 64f
    const val RING_SPACING_DP = 44f
    const val BOTTOM_OFFSET_DP = 24f
    const val LABEL_GAP_DP = 6f
    const val LABEL_PILL_HEIGHT_DP = 28f
    const val LABEL_AREA_HEIGHT_DP = LABEL_GAP_DP + LABEL_PILL_HEIGHT_DP
    const val ENTER_RADIUS_DP = 72f
    const val EXIT_RADIUS_DP = 88f
    const val MAGNETIC_PULL_FACTOR = 0.35f
    const val OVERLAY_WIDTH_DP = 256f
    const val OVERLAY_HEIGHT_DP = 144f

    fun geometry(
        screenWidthPx: Int,
        screenHeightPx: Int,
        safeBottomPx: Int,
        density: Float,
    ): DragTargetGeometry {
        val d = density.coerceAtLeast(0.5f)
        val ringRadius = (RING_DIAMETER_DP / 2f) * d
        val halfCenterSpan = ((RING_DIAMETER_DP + RING_SPACING_DP) / 2f) * d
        val centerX = screenWidthPx / 2f
        val centerY =
            (screenHeightPx -
                    safeBottomPx -
                    ((BOTTOM_OFFSET_DP + LABEL_AREA_HEIGHT_DP) * d) -
                    ringRadius)
                .coerceAtLeast(ringRadius)
        return DragTargetGeometry(
            pauseCenterX = centerX - halfCenterSpan,
            pauseCenterY = centerY,
            hideCenterX = centerX + halfCenterSpan,
            hideCenterY = centerY,
            ringRadiusPx = ringRadius,
            enterRadiusPx = ENTER_RADIUS_DP * d,
            exitRadiusPx = EXIT_RADIUS_DP * d,
            overlayWidthPx = (OVERLAY_WIDTH_DP * d).roundToInt(),
            overlayHeightPx = (OVERLAY_HEIGHT_DP * d).roundToInt() + safeBottomPx.coerceAtLeast(0),
        )
    }

    fun evaluate(
        capsuleCenterX: Float,
        capsuleCenterY: Float,
        previousZone: DragTargetZone,
        geom: DragTargetGeometry,
    ): DragTargetEvaluation {
        val distPause =
            hypot(capsuleCenterX - geom.pauseCenterX, capsuleCenterY - geom.pauseCenterY)
        val distHide = hypot(capsuleCenterX - geom.hideCenterX, capsuleCenterY - geom.hideCenterY)

        val nextZone =
            when (previousZone) {
                DragTargetZone.PAUSE_TOGGLE ->
                    when {
                        distHide <= geom.enterRadiusPx && distHide < distPause ->
                            DragTargetZone.HIDE_EDGE
                        distPause <= geom.exitRadiusPx -> DragTargetZone.PAUSE_TOGGLE
                        distHide <= geom.enterRadiusPx -> DragTargetZone.HIDE_EDGE
                        else -> DragTargetZone.NONE
                    }
                DragTargetZone.HIDE_EDGE ->
                    when {
                        distPause <= geom.enterRadiusPx && distPause < distHide ->
                            DragTargetZone.PAUSE_TOGGLE
                        distHide <= geom.exitRadiusPx -> DragTargetZone.HIDE_EDGE
                        distPause <= geom.enterRadiusPx -> DragTargetZone.PAUSE_TOGGLE
                        else -> DragTargetZone.NONE
                    }
                DragTargetZone.NONE -> {
                    val inPause = distPause <= geom.enterRadiusPx
                    val inHide = distHide <= geom.enterRadiusPx
                    when {
                        inPause && inHide ->
                            if (distPause <= distHide) DragTargetZone.PAUSE_TOGGLE
                            else DragTargetZone.HIDE_EDGE
                        inPause -> DragTargetZone.PAUSE_TOGGLE
                        inHide -> DragTargetZone.HIDE_EDGE
                        else -> DragTargetZone.NONE
                    }
                }
            }

        return when (nextZone) {
            DragTargetZone.PAUSE_TOGGLE ->
                DragTargetEvaluation(
                    activeZone = nextZone,
                    pullX = (geom.pauseCenterX - capsuleCenterX) * MAGNETIC_PULL_FACTOR,
                    pullY = (geom.pauseCenterY - capsuleCenterY) * MAGNETIC_PULL_FACTOR,
                )
            DragTargetZone.HIDE_EDGE ->
                DragTargetEvaluation(
                    activeZone = nextZone,
                    pullX = (geom.hideCenterX - capsuleCenterX) * MAGNETIC_PULL_FACTOR,
                    pullY = (geom.hideCenterY - capsuleCenterY) * MAGNETIC_PULL_FACTOR,
                )
            DragTargetZone.NONE -> DragTargetEvaluation(DragTargetZone.NONE, 0f, 0f)
        }
    }

    /**
     * 计算松手命中底部磁吸环后的落地动作：
     * - 未命中返回 null（回落正常 `CapsulePlacement.release`）；
     * - 左环：执行暂停/继续/交还，并稳态落位于可见的 `SideMini`（绝不隐藏暂停态任务）；
     * - 右环：运行态收为 `EdgePeek`；若当前处于暂停/接管态（`phase.held`），安全降级为可见的 `SideMini` 保护恢复入口。
     */
    fun resolveDropAction(
        hitZone: DragTargetZone,
        phase: OverlayPhase,
        edgeSide: Float,
        defaultPeekY: Float,
    ): DragDropOutcome? =
        when (hitZone) {
            DragTargetZone.NONE -> null
            DragTargetZone.PAUSE_TOGGLE -> {
                val action =
                    when (phase) {
                        OverlayPhase.RUNNING -> DragPauseAction.PAUSE
                        OverlayPhase.PAUSED -> DragPauseAction.RESUME
                        OverlayPhase.CONTROLLING -> DragPauseAction.RESUME_AUTO
                        OverlayPhase.FINISHED -> DragPauseAction.NONE
                    }
                DragDropOutcome(
                    pauseAction = action,
                    landingSpot = CapsuleSpot.docked(edgeSide, CapsuleLayout.AUTO_DOCK_Y),
                    persistSpot = false,
                    protectedHeldTask = action == DragPauseAction.PAUSE || phase.held,
                )
            }
            DragTargetZone.HIDE_EDGE ->
                if (phase.held) {
                    DragDropOutcome(
                        pauseAction = DragPauseAction.NONE,
                        landingSpot = CapsuleSpot.docked(edgeSide, defaultPeekY),
                        persistSpot = true,
                        protectedHeldTask = true,
                    )
                } else {
                    DragDropOutcome(
                        pauseAction = DragPauseAction.NONE,
                        landingSpot = CapsuleSpot.edgePeek(edgeSide, defaultPeekY),
                        persistSpot = true,
                        protectedHeldTask = false,
                    )
                }
        }
}
