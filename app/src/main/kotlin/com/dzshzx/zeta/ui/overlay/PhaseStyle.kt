package com.dzshzx.zeta.ui.overlay

import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.ui.components.StatusMarkKind
import com.dzshzx.zeta.ui.components.statusColor
import top.yukonga.miuix.kmp.theme.Colors
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Composable
internal fun phaseAccent(phase: OverlayPhase): Color = phaseAccent(phase, MiuixTheme.colorScheme)

internal fun phaseAccent(phase: OverlayPhase, colors: Colors): Color =
    statusColor(phaseMark(phase).tone, colors)

internal fun phaseMark(phase: OverlayPhase): StatusMarkKind =
    when (phase) {
        OverlayPhase.RUNNING -> StatusMarkKind.Running
        OverlayPhase.PAUSED -> StatusMarkKind.AwaitingUser
        OverlayPhase.CONTROLLING -> StatusMarkKind.UserControl
        OverlayPhase.FINISHED -> StatusMarkKind.Done
    }

internal fun phaseLabel(phase: OverlayPhase) =
    when (phase) {
        OverlayPhase.RUNNING -> Strings.overlayPhaseRunning()
        OverlayPhase.PAUSED -> Strings.overlayPhasePaused()
        OverlayPhase.CONTROLLING -> Strings.overlayPhaseControlling()
        OverlayPhase.FINISHED -> Strings.overlayPhaseFinished()
    }

internal fun stageModeLabel(phase: OverlayPhase) =
    when (phase) {
        OverlayPhase.PAUSED -> Strings.overlayStagePaused()
        OverlayPhase.CONTROLLING -> Strings.overlayStageControlling()
        OverlayPhase.RUNNING,
        OverlayPhase.FINISHED -> Strings.overlayStageCanvas()
    }
