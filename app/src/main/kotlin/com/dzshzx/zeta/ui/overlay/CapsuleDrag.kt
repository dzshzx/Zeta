package com.dzshzx.zeta.ui.overlay

import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.input.pointer.motionEventSpy
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.util.VelocityTracker
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.semantics
import com.dzshzx.zeta.i18n.Strings

/** 手指在屏幕上的位置。窗口跟着手指走，窗口里的坐标量不出走了多远。 */
private class RawPointer {
    var at = Offset.Zero
}

/**
 * 拖动胶囊：只挂在标题那一行上，展开画面里的画布不归它管，在画布上划是操作后台屏幕。挪动超过系统的触摸容差才算拖，之前仍是点按。 转屏/窗口尺寸变化或宿主外部重置拖曳时自动重建手势协程，经
 * [CapsuleControls.onDragCancel] 干净复位本地状态，防止拖曳僵死。
 */
@OptIn(ExperimentalComposeUiApi::class)
@Composable
internal fun rememberCapsuleDrag(controls: CapsuleControls): Modifier {
    val configuration = LocalConfiguration.current
    val resetKey =
        remember(
            configuration.orientation,
            configuration.screenWidthDp,
            configuration.screenHeightDp,
            controls.dragResetGeneration,
        ) {
            listOf(
                configuration.orientation,
                configuration.screenWidthDp,
                configuration.screenHeightDp,
                controls.dragResetGeneration,
            )
        }
    return remember(controls, resetKey) {
        val raw = RawPointer()
        Modifier.motionEventSpy { raw.at = Offset(it.rawX, it.rawY) }
            .pointerInput(controls, resetKey) { dragCapsule(raw, controls) }
    }
}

private suspend fun PointerInputScope.dragCapsule(raw: RawPointer, controls: CapsuleControls) =
    awaitEachGesture {
        val down = awaitFirstDown(requireUnconsumed = false)
        val start = raw.at
        val speed = VelocityTracker()
        var dragging = false
        var completed = false
        var velocityX = 0f
        var velocityY = 0f
        try {
            while (true) {
                val event = awaitPointerEvent()
                val change = event.changes.firstOrNull { it.id == down.id } ?: break
                speed.addPosition(change.uptimeMillis, raw.at)
                val moved = raw.at - start
                if (!change.pressed) {
                    if (dragging) {
                        change.consume()
                        val v = speed.calculateVelocity()
                        velocityX = v.x
                        velocityY = v.y
                        completed = true
                    }
                    break
                }
                if (!dragging && moved.getDistance() > viewConfiguration.touchSlop) {
                    dragging = true
                    controls.onDragStart()
                }
                if (dragging) {
                    change.consume()
                    controls.onDrag(moved.x, moved.y)
                }
            }
        } finally {
            if (dragging) {
                if (completed) controls.onDragEnd(velocityX, velocityY) else controls.onDragCancel()
            }
        }
    }

/** 读屏用户拖不了：给出停靠和归位的动作。 */
internal fun Modifier.capsuleMoves(state: CapsuleState, controls: CapsuleControls): Modifier =
    semantics {
        fun action(label: String, spot: CapsuleSpot) =
            CustomAccessibilityAction(label) {
                controls.moveTo(spot)
                true
            }
        val y = state.spot.y.takeIf { it > 0f } ?: DOCK_Y
        val side = state.spot.edgeSide
        customActions =
            listOfNotNull(
                action(Strings.overlayCapsuleDockLeft(), CapsuleSpot.docked(0f, y)),
                action(Strings.overlayCapsuleDockRight(), CapsuleSpot.docked(1f, y)),
                action(Strings.overlayEdgePeek(), CapsuleSpot.edgePeek(side, y)).takeIf {
                    !state.spot.isEdgePeek
                },
                action(Strings.overlayCapsuleHome(), CapsuleSpot.Home).takeIf {
                    state.spot != CapsuleSpot.Home
                },
            )
    }

private const val DOCK_Y = 0.3f
