package com.dzshzx.zeta.ui.overlay

import android.accessibilityservice.AccessibilityService
import android.view.Gravity
import android.view.WindowManager
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.ZetaStroke
import com.dzshzx.zeta.ui.components.ZetaType
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.platformMotionScale
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 折叠态胶囊拖拽期间短暂出现的底部伴生双磁吸圆环窗口（左：暂停/继续/交还；右：贴边收起）。
 *
 * 硬安全与性能约束：
 * - 紧凑底部伴生窗（256dp × (128dp + safe.bottom)），严禁创建全屏透明窗；
 * - 始终携带 `FLAG_NOT_FOCUSABLE | FLAG_NOT_TOUCHABLE | FLAG_LAYOUT_IN_SCREEN`，不吞触摸、不抢焦点；
 * - 仅在 `onDragStart` 创建并在 `onDragEnd`/`onDragCancel`/`onScreenChanged`/`detach` 立刻 `destroy()`；
 * - `platformMotionScale() <= 0f` 时瞬间显现/缩放，零空绘帧；全部配色取自 `MiuixTheme` B2 纯实色令牌，零硬编码色。
 */
internal class DismissTargetOverlay {
    private var window: OverlayWindow? = null
    private var activeZone by mutableStateOf(DragTargetZone.NONE)
    private var phase by mutableStateOf(OverlayPhase.RUNNING)
    private var safeBottomDp by mutableStateOf(0f)
    private var visible by mutableStateOf(false)

    val isShowing: Boolean
        get() = window?.isAttached == true

    fun show(
        service: AccessibilityService,
        geometry: DragTargetGeometry,
        safeBottomPx: Int,
        density: Float,
        currentPhase: OverlayPhase,
    ) {
        phase = currentPhase
        activeZone = DragTargetZone.NONE
        safeBottomDp = if (density > 0f) safeBottomPx / density else 0f
        visible = true
        val existing = window
        if (existing != null) {
            val lp = existing.params
            if (lp.width != geometry.overlayWidthPx || lp.height != geometry.overlayHeightPx) {
                lp.width = geometry.overlayWidthPx
                lp.height = geometry.overlayHeightPx
                existing.update()
            }
            if (!existing.isAttached) existing.show()
            return
        }
        val params = createParams(geometry.overlayWidthPx, geometry.overlayHeightPx)
        val created =
            OverlayWindow(service, OverlayWindow.mainDisplay(service), params) {
                DismissTargetContent(
                    visible = visible,
                    activeZone = activeZone,
                    phase = phase,
                    safeBottomDp = safeBottomDp,
                )
            }
        if (created.show()) {
            window = created
        } else {
            created.destroy()
        }
    }

    fun update(zone: DragTargetZone, currentPhase: OverlayPhase) {
        if (activeZone != zone) activeZone = zone
        if (phase != currentPhase) phase = currentPhase
    }

    fun dismiss() {
        visible = false
        activeZone = DragTargetZone.NONE
        window?.destroy()
        window = null
    }

    companion object {
        const val WINDOW_TITLE = "ZetaDragTargets"
        const val WINDOW_FLAGS =
            WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE or
                WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE or
                WindowManager.LayoutParams.FLAG_LAYOUT_IN_SCREEN

        internal fun isCompactNonInteractiveFlags(flags: Int): Boolean =
            (flags and WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE) != 0 &&
                (flags and WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE) != 0 &&
                (flags and WindowManager.LayoutParams.FLAG_LAYOUT_IN_SCREEN) != 0

        internal fun createParams(widthPx: Int, heightPx: Int): WindowManager.LayoutParams =
            OverlayWindow.params(
                    width = widthPx,
                    height = heightPx,
                    flags = WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE,
                    gravity = Gravity.BOTTOM or Gravity.CENTER_HORIZONTAL,
                )
                .apply {
                    windowAnimations = 0
                    fitInsetsTypes = 0
                    layoutInDisplayCutoutMode =
                        WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_ALWAYS
                    title = WINDOW_TITLE
                }
    }
}

@Composable
internal fun DismissTargetContent(
    visible: Boolean,
    activeZone: DragTargetZone,
    phase: OverlayPhase,
    safeBottomDp: Float,
) {
    val zeroMotion = platformMotionScale() <= 0f
    val revealTarget = if (visible) 1f else 0f
    val reveal =
        if (zeroMotion) {
            revealTarget
        } else {
            animateFloatAsState(
                    targetValue = revealTarget,
                    animationSpec = ZetaMotion.effectsFast(),
                    label = "drag_targets_reveal",
                )
                .value
        }

    val pauseIcon =
        when (phase) {
            OverlayPhase.RUNNING -> MiuixSymbolIcons.Pause
            OverlayPhase.PAUSED,
            OverlayPhase.CONTROLLING,
            OverlayPhase.FINISHED -> MiuixSymbolIcons.Play
        }
    val pauseLabel =
        when (phase) {
            OverlayPhase.RUNNING -> Strings.overlayPause()
            OverlayPhase.PAUSED -> Strings.overlayResume()
            OverlayPhase.CONTROLLING -> Strings.overlayHandBack()
            OverlayPhase.FINISHED -> Strings.overlayPause()
        }
    val hideLabel = Strings.overlayEdgePeek()
    val colors = MiuixTheme.colorScheme

    Box(
        modifier =
            Modifier.fillMaxSize()
                .padding(bottom = (DragTargetZones.BOTTOM_OFFSET_DP + safeBottomDp).dp)
                .graphicsLayer {
                    alpha = reveal
                    translationY = (1f - reveal) * 16.dp.toPx()
                },
        contentAlignment = Alignment.BottomCenter,
    ) {
        Row(
            horizontalArrangement = Arrangement.spacedBy(DragTargetZones.RING_SPACING_DP.dp),
            verticalAlignment = Alignment.Bottom,
        ) {
            DragTargetRing(
                icon = pauseIcon,
                label = pauseLabel,
                captured = activeZone == DragTargetZone.PAUSE_TOGGLE,
                zeroMotion = zeroMotion,
                activeContainer = colors.primary,
                activeContent = colors.onPrimary,
                activeBorder = colors.primary,
                circleTestTag = "drag_target_pause_circle",
            )
            DragTargetRing(
                icon = ZetaIcons.EdgePeek,
                label = hideLabel,
                captured = activeZone == DragTargetZone.HIDE_EDGE,
                zeroMotion = zeroMotion,
                activeContainer = colors.error,
                activeContent = colors.onPrimary,
                activeBorder = colors.error,
                circleTestTag = "drag_target_hide_circle",
            )
        }
    }
}

@Composable
private fun DragTargetRing(
    icon: ImageVector,
    label: String,
    captured: Boolean,
    zeroMotion: Boolean,
    activeContainer: Color,
    activeContent: Color,
    activeBorder: Color,
    circleTestTag: String,
) {
    val colors = MiuixTheme.colorScheme
    val scaleTarget = if (captured) 1.18f else 1f
    val scale =
        if (zeroMotion) {
            scaleTarget
        } else {
            animateFloatAsState(
                    targetValue = scaleTarget,
                    animationSpec = ZetaMotion.spatialSnappy(),
                    label = "drag_target_ring_scale",
                )
                .value
        }
    val bg = if (captured) activeContainer else colors.surfaceContainer
    val fg = if (captured) activeContent else colors.onBackground
    val borderColor = if (captured) activeBorder else colors.outline

    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        modifier = Modifier.semantics(mergeDescendants = true) { contentDescription = label },
    ) {
        Box(
            modifier =
                Modifier.testTag(circleTestTag)
                    .size(DragTargetZones.RING_DIAMETER_DP.dp)
                    .graphicsLayer {
                        scaleX = scale
                        scaleY = scale
                    }
                    .clip(CircleShape)
                    .background(bg)
                    .border(ZetaStroke.Hairline, borderColor, CircleShape),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                tint = fg,
                modifier = Modifier.size(24.dp),
            )
        }
        // 固定占位高度对齐 DragTargetZones.LABEL_AREA_HEIGHT_DP，保证视觉圆心与几何磁吸圆心严格重合；
        // B2 纯实色胶囊底衬确保在任意浅色/深色第三方应用之上保持高对比度。
        Box(
            modifier =
                Modifier.height(DragTargetZones.LABEL_AREA_HEIGHT_DP.dp)
                    .padding(top = DragTargetZones.LABEL_GAP_DP.dp),
            contentAlignment = Alignment.Center,
        ) {
            Box(
                modifier =
                    Modifier.heightIn(max = DragTargetZones.LABEL_PILL_HEIGHT_DP.dp)
                        .clip(CircleShape)
                        .background(bg)
                        .border(ZetaStroke.Hairline, borderColor, CircleShape)
                        .padding(horizontal = 8.dp, vertical = 2.dp),
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    text = label,
                    color = fg,
                    style = ZetaType.Caption,
                    fontWeight = ZetaFontWeight.Label,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}
