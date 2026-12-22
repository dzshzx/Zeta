package com.dzshzx.zeta.ui.overlay

import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.ui.components.StatusMarkKind
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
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

internal data class PhaseActionStyle(val icon: ImageVector, val label: String)

internal fun phaseControlAction(phase: OverlayPhase): PhaseActionStyle? =
    when (phase) {
        OverlayPhase.RUNNING -> PhaseActionStyle(MiuixSymbolIcons.Pause, Strings.overlayPause())
        OverlayPhase.PAUSED -> PhaseActionStyle(MiuixSymbolIcons.Play, Strings.overlayResume())
        OverlayPhase.CONTROLLING ->
            PhaseActionStyle(MiuixSymbolIcons.Play, Strings.overlayHandBack())
        OverlayPhase.FINISHED -> null
    }

internal fun phaseLabel(phase: OverlayPhase) =
    when (phase) {
        OverlayPhase.RUNNING -> Strings.overlayPhaseRunning()
        OverlayPhase.PAUSED -> Strings.overlayPhasePaused()
        OverlayPhase.CONTROLLING -> Strings.overlayPhaseControlling()
        OverlayPhase.FINISHED -> Strings.overlayPhaseFinished()
    }
