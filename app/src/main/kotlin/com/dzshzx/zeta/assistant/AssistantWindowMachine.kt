package com.dzshzx.zeta.assistant

import kotlin.math.roundToLong

/**
 * 数字助理透明窗口的显式生命周期状态。
 *
 * 状态不变量：
 * - 对外宣称的 [AssistantWindowMachine.isShowing] 仅在 [Foreground] 与 [AskingMicPermission] 为真；
 * - 权限弹窗期间切到后台（`onStop`）转入 [StoppedWhileAskingMic]，立即放下 `showing`，防止后续唤起被误合并丢弃；
 * - 回到前台（`onResume`）或收到新唤起（`onNewIntent`）必清僵尸权限态；
 * - 退场（[Dismissing]）立即放下 `showing`；当动画倍率为 0 时直接进 [Closed]，不留 200ms 不可见死窗。
 */
internal enum class AssistantWindowPhase {
    Foreground,
    AskingMicPermission,
    StoppedWhileAskingMic,
    Dismissing,
    Closed,
}

internal data class StopDecision(val closeWindow: Boolean, val releaseSession: Boolean)

internal data class NewIntentDecision(val replaceChat: Boolean, val cancelDismiss: Boolean)

internal data class DismissDecision(
    val ignored: Boolean,
    val closeImmediately: Boolean,
    val fallbackDelayMs: Long,
)

internal class AssistantWindowMachine {
    var phase: AssistantWindowPhase = AssistantWindowPhase.Foreground
        private set

    val isShowing: Boolean
        get() =
            phase == AssistantWindowPhase.Foreground ||
                phase == AssistantWindowPhase.AskingMicPermission

    val isClosed: Boolean
        get() = phase == AssistantWindowPhase.Closed

    val isDismissing: Boolean
        get() = phase == AssistantWindowPhase.Dismissing

    fun onAskingMic(asking: Boolean) {
        phase =
            when {
                asking && phase == AssistantWindowPhase.Foreground ->
                    AssistantWindowPhase.AskingMicPermission
                !asking && phase == AssistantWindowPhase.AskingMicPermission ->
                    AssistantWindowPhase.Foreground
                else -> phase
            }
    }

    /** 恢复到前台交互态：此时系统权限框必然已不在窗口之上，强制清除任何滞留的权限请求态，防止再次 `onStop` 跳过关窗。 */
    fun onResume() {
        if (
            phase == AssistantWindowPhase.AskingMicPermission ||
                phase == AssistantWindowPhase.StoppedWhileAskingMic
        ) {
            phase = AssistantWindowPhase.Foreground
        }
    }

    fun onStop(isChangingConfigurations: Boolean, isFinishing: Boolean): StopDecision {
        if (isChangingConfigurations || isFinishing || phase == AssistantWindowPhase.Closed) {
            return StopDecision(closeWindow = false, releaseSession = false)
        }
        return when (phase) {
            AssistantWindowPhase.AskingMicPermission -> {
                phase = AssistantWindowPhase.StoppedWhileAskingMic
                StopDecision(closeWindow = false, releaseSession = true)
            }
            AssistantWindowPhase.StoppedWhileAskingMic ->
                StopDecision(closeWindow = false, releaseSession = false)
            AssistantWindowPhase.Foreground,
            AssistantWindowPhase.Dismissing -> {
                phase = AssistantWindowPhase.Closed
                StopDecision(closeWindow = true, releaseSession = true)
            }
            AssistantWindowPhase.Closed -> StopDecision(closeWindow = false, releaseSession = false)
        }
    }

    fun onNewIntent(): NewIntentDecision {
        return when (phase) {
            AssistantWindowPhase.StoppedWhileAskingMic -> {
                phase = AssistantWindowPhase.Foreground
                NewIntentDecision(replaceChat = true, cancelDismiss = false)
            }
            AssistantWindowPhase.Dismissing -> {
                phase = AssistantWindowPhase.Foreground
                NewIntentDecision(replaceChat = true, cancelDismiss = true)
            }
            AssistantWindowPhase.AskingMicPermission -> {
                phase = AssistantWindowPhase.Foreground
                NewIntentDecision(replaceChat = false, cancelDismiss = false)
            }
            AssistantWindowPhase.Foreground,
            AssistantWindowPhase.Closed ->
                NewIntentDecision(replaceChat = false, cancelDismiss = false)
        }
    }

    fun beginDismiss(animationScale: Float): DismissDecision {
        if (phase == AssistantWindowPhase.Closed || phase == AssistantWindowPhase.Dismissing) {
            return DismissDecision(ignored = true, closeImmediately = false, fallbackDelayMs = 0L)
        }
        val safeScale = if (animationScale.isFinite() && animationScale > 0f) animationScale else 0f
        if (safeScale == 0f) {
            phase = AssistantWindowPhase.Closed
            return DismissDecision(ignored = false, closeImmediately = true, fallbackDelayMs = 0L)
        }
        phase = AssistantWindowPhase.Dismissing
        val fallbackMs = ((EXIT_ANIMATION_MS + EXIT_FALLBACK_GRACE_MS) * safeScale).roundToLong()
        return DismissDecision(
            ignored = false,
            closeImmediately = false,
            fallbackDelayMs = fallbackMs,
        )
    }

    fun onExitSettled(): Boolean {
        if (phase != AssistantWindowPhase.Dismissing) return false
        phase = AssistantWindowPhase.Closed
        return true
    }

    fun close(): Boolean {
        if (phase == AssistantWindowPhase.Closed) return false
        phase = AssistantWindowPhase.Closed
        return true
    }

    companion object {
        const val EXIT_ANIMATION_MS = 210L
        const val EXIT_FALLBACK_GRACE_MS = 50L
    }
}
