package com.dzshzx.zeta.core.voice

import android.media.AudioManager

/**
 * 语音输入全局单活仲裁器：保证全进程任意时刻至多存在一个活跃录音会话（例如主界面聊天输入栏与透明数字助理浮窗之间）。
 *
 * 不变量：
 * 1. [active] 与唯一持有者槽位严格等价，不存在可能失配或大于 1 的引用计数；
 * 2. 新会话 [acquire] 时先清空槽位再同步抢占取消旧会话，避免重入 [release] 误伤新会话；
 * 3. [release] 按持有者身份幂等释放，过期回调无法清掉后续新会话的席位。
 */
internal class VoiceSessionArbiter {
    private data class Slot(val owner: Any, val onPreempt: () -> Unit)

    private var current: Slot? = null

    val active: Boolean
        get() = current != null

    fun isOwner(owner: Any): Boolean = current?.owner === owner

    fun acquire(owner: Any, onPreempt: () -> Unit) {
        val previous = current
        if (previous != null && previous.owner !== owner) {
            current = null
            previous.onPreempt()
        }
        current = Slot(owner, onPreempt)
    }

    fun release(owner: Any): Boolean {
        if (current?.owner !== owner) return false
        current = null
        return true
    }

    fun reset() {
        current = null
    }
}

/**
 * 语音输入音频焦点策略：
 * - 所有语音引擎（系统识别与云端识别）统一申请 [GAIN_TYPE]（`AUDIOFOCUS_GAIN_TRANSIENT_EXCLUSIVE`）；
 * - 仅真正失去焦点（`AUDIOFOCUS_LOSS` / `AUDIOFOCUS_LOSS_TRANSIENT`）视为打断，允许短暂降音（`CAN_DUCK = -3`）继续录音。
 */
internal object VoiceAudioFocusPolicy {
    const val GAIN_TYPE = AudioManager.AUDIOFOCUS_GAIN_TRANSIENT_EXCLUSIVE

    fun isFatalLoss(focusChange: Int): Boolean =
        focusChange < 0 && focusChange != AudioManager.AUDIOFOCUS_LOSS_TRANSIENT_CAN_DUCK
}
