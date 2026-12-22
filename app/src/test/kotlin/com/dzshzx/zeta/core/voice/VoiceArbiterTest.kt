package com.dzshzx.zeta.core.voice

import android.media.AudioManager
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** 语音全局单活状态机与音频焦点策略不变量单测（纯 JVM）。 */
class VoiceArbiterTest {
    @Test
    fun singleActiveArbiterPreemptsPreviousOwnerBeforeGrantingNewSlot() {
        val arbiter = VoiceSessionArbiter()
        val chat = Any()
        val assistant = Any()
        val events = mutableListOf<String>()

        assertFalse(arbiter.active)
        arbiter.acquire(chat) {
            events += "chat-preempted"
            // 抢占回调重入 release 必须安全且不破坏新席位
            assertFalse(arbiter.release(chat))
            assertFalse(arbiter.active)
        }
        assertTrue(arbiter.active)
        assertTrue(arbiter.isOwner(chat))

        arbiter.acquire(assistant) { events += "assistant-preempted" }
        assertEquals(listOf("chat-preempted"), events)
        assertTrue(arbiter.active)
        assertFalse(arbiter.isOwner(chat))
        assertTrue(arbiter.isOwner(assistant))

        // 过期释放不得影响当前持有者
        assertFalse(arbiter.release(chat))
        assertTrue(arbiter.active)
        assertTrue(arbiter.isOwner(assistant))

        // 幂等释放当前持有者
        assertTrue(arbiter.release(assistant))
        assertFalse(arbiter.active)
        assertFalse(arbiter.release(assistant))
    }

    @Test
    fun reAcquiringBySameOwnerDoesNotSelfPreempt() {
        val arbiter = VoiceSessionArbiter()
        val owner = Any()
        var preempted = 0

        arbiter.acquire(owner) { preempted++ }
        arbiter.acquire(owner) { preempted++ }
        assertEquals(0, preempted)
        assertTrue(arbiter.active)
        assertTrue(arbiter.isOwner(owner))
    }

    @Test
    fun audioFocusPolicyUsesExclusiveGainAndToleratesCanDuck() {
        assertEquals(
            AudioManager.AUDIOFOCUS_GAIN_TRANSIENT_EXCLUSIVE,
            VoiceAudioFocusPolicy.GAIN_TYPE,
        )
        assertTrue(VoiceAudioFocusPolicy.isFatalLoss(AudioManager.AUDIOFOCUS_LOSS))
        assertTrue(VoiceAudioFocusPolicy.isFatalLoss(AudioManager.AUDIOFOCUS_LOSS_TRANSIENT))
        assertFalse(
            "CAN_DUCK (-3) 不应中断语音输入",
            VoiceAudioFocusPolicy.isFatalLoss(AudioManager.AUDIOFOCUS_LOSS_TRANSIENT_CAN_DUCK),
        )
        assertFalse(VoiceAudioFocusPolicy.isFatalLoss(AudioManager.AUDIOFOCUS_GAIN))
        assertFalse(VoiceAudioFocusPolicy.isFatalLoss(AudioManager.AUDIOFOCUS_GAIN_TRANSIENT))
    }
}
