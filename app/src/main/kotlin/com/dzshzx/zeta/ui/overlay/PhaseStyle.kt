package com.dzshzx.zeta.ui.overlay

import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.ui.components.StatusMarkKind
import com.dzshzx.zeta.ui.components.statusColor
import top.yukonga.miuix.kmp.theme.Colors
import top.yukonga.miuix.kmp.theme.MiuixTheme

/*
 * 胶囊、展开画面和主屏边缘光共用的阶段配色与说法。
 * 暂停是“Claude 停下等你”，接管是“你在操作”：颜色、指示和文字都分开，一眼能看出是哪种。
 * 颜色按阶段的状态记号的语义取（[phaseMark]）：接管单独一种颜色，和运行、暂停、完成都分得开。
 */

@Composable
internal fun phaseAccent(phase: OverlayPhase): Color = phaseAccent(phase, MiuixTheme.colorScheme)

internal fun phaseAccent(phase: OverlayPhase, colors: Colors): Color =
    statusColor(phaseMark(phase).tone, colors)

/** 胶囊标题行前的状态记号：运行中、暂停等你、你在接管、完成。 */
internal fun phaseMark(phase: OverlayPhase): StatusMarkKind =
    when (phase) {
        OverlayPhase.RUNNING -> StatusMarkKind.Running
        OverlayPhase.PAUSED -> StatusMarkKind.AwaitingUser
        OverlayPhase.CONTROLLING -> StatusMarkKind.UserControl
        OverlayPhase.FINISHED -> StatusMarkKind.Done
    }

/** 胶囊上没有具体步骤时的那句。 */
internal fun phaseLabel(phase: OverlayPhase) =
    when (phase) {
        OverlayPhase.RUNNING -> Strings.overlayPhaseRunning()
        OverlayPhase.PAUSED -> Strings.overlayPhasePaused()
        OverlayPhase.CONTROLLING -> Strings.overlayPhaseControlling()
        OverlayPhase.FINISHED -> Strings.overlayPhaseFinished()
    }

/** 展开画面下方那一行的模式：后台画布 / 已暂停，等你继续 / 手动接管中。 */
internal fun stageModeLabel(phase: OverlayPhase) =
    when (phase) {
        OverlayPhase.PAUSED -> Strings.overlayStagePaused()
        OverlayPhase.CONTROLLING -> Strings.overlayStageControlling()
        OverlayPhase.RUNNING,
        OverlayPhase.FINISHED -> Strings.overlayStageCanvas()
    }
