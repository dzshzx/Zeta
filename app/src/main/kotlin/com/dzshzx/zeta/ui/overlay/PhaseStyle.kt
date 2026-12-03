package com.dzshzx.zeta.ui.overlay

import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.statusColor
import com.dzshzx.zeta.ui.components.statusTextColor
import top.yukonga.miuix.kmp.theme.Colors
import top.yukonga.miuix.kmp.theme.MiuixTheme

/*
 * 胶囊、展开画面和主屏边缘光共用的阶段配色与说法。
 * 暂停是“Claude 停下等你”，接管是“你在操作”：颜色、指示和文字都分开，一眼能看出是哪种。
 * 颜色按状态语义取（[phaseTone]）：接管单独一种颜色，和运行、暂停、完成都分得开。
 */

@Composable
internal fun phaseAccent(phase: OverlayPhase): Color = phaseAccent(phase, MiuixTheme.colorScheme)

internal fun phaseAccent(phase: OverlayPhase, colors: Colors): Color =
    statusColor(phaseTone(phase), colors)

/** 阶段写字用的颜色（展开画面下方的模式和「继续」）；[phaseAccent] 是画指示、描边和光效用的。 */
@Composable
internal fun phaseTextAccent(phase: OverlayPhase): Color = statusTextColor(phaseTone(phase))

/** 阶段的语义：运行是进行中，暂停是停下等用户，接管是用户接管，完成是成功。 */
private fun phaseTone(phase: OverlayPhase): StatusTone =
    when (phase) {
        OverlayPhase.RUNNING -> StatusTone.Running
        OverlayPhase.PAUSED -> StatusTone.AwaitingUser
        OverlayPhase.CONTROLLING -> StatusTone.UserControl
        OverlayPhase.FINISHED -> StatusTone.Success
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
