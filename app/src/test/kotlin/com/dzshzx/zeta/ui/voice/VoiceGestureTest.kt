package com.dzshzx.zeta.ui.voice

import com.dzshzx.zeta.core.voice.SpeechEngine
import com.dzshzx.zeta.core.voice.SpeechInputError
import com.dzshzx.zeta.core.voice.SpeechPhase
import com.dzshzx.zeta.core.voice.SpeechState
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** 语音按住四态扇区手势（64dp 进入 / 52dp 退出迟滞）与 `Talk` 显式状态机、P1-02 `settle()` 纯单测。 */
class VoiceGestureTest {
    private class StubEngine : SpeechEngine {
        override val state = MutableStateFlow(SpeechState())
        var starts = 0
        var autoEnd = false
            private set

        val autoEndHistory = mutableListOf<Boolean>()
        var finishes = 0
        var cancels = 0
        var onResult: ((String) -> Unit)? = null

        override fun start(
            autoEnd: Boolean,
            onResult: (String) -> Unit,
            onError: (SpeechInputError) -> Unit,
        ) {
            starts++
            this.autoEnd = autoEnd
            autoEndHistory += autoEnd
            this.onResult = onResult
            state.value = SpeechState(SpeechPhase.Listening)
        }

        override fun setAutoEnd(enabled: Boolean) {
            this.autoEnd = enabled
            autoEndHistory += enabled
        }

        override fun finish() {
            finishes++
            state.value = state.value.copy(phase = SpeechPhase.Finishing)
        }

        override fun cancel() {
            cancels++
            state.value = SpeechState()
        }

        fun deliver(text: String) {
            state.value = SpeechState()
            onResult?.invoke(text)
        }
    }

    @Test
    fun holdZoneDeadzoneAndHysteresisAllFourZones() {
        val enter = 64f
        val exit = 52f

        // 未越过 64px 保持 CenterSend
        assertEquals(
            HoldZone.CenterSend,
            resolveHoldZone(-63f, 0f, HoldZone.CenterSend, enter, exit),
        )
        assertEquals(
            HoldZone.CenterSend,
            resolveHoldZone(63f, 0f, HoldZone.CenterSend, enter, exit),
        )
        assertEquals(
            HoldZone.CenterSend,
            resolveHoldZone(0f, -63f, HoldZone.CenterSend, enter, exit),
        )
        assertEquals(
            HoldZone.CenterSend,
            resolveHoldZone(0f, 120f, HoldZone.CenterSend, enter, exit),
        )

        // 左滑进入 LeftCancel，52px 迟滞内不跳回，低于 52px 回到 CenterSend
        assertEquals(
            HoldZone.LeftCancel,
            resolveHoldZone(-64f, 0f, HoldZone.CenterSend, enter, exit),
        )
        assertEquals(
            HoldZone.LeftCancel,
            resolveHoldZone(-52f, 0f, HoldZone.LeftCancel, enter, exit),
        )
        assertEquals(
            HoldZone.CenterSend,
            resolveHoldZone(-51f, 0f, HoldZone.LeftCancel, enter, exit),
        )

        // 右滑进入 RightDraft + 迟滞
        assertEquals(
            HoldZone.RightDraft,
            resolveHoldZone(64f, 0f, HoldZone.CenterSend, enter, exit),
        )
        assertEquals(
            HoldZone.RightDraft,
            resolveHoldZone(52f, 0f, HoldZone.RightDraft, enter, exit),
        )
        assertEquals(
            HoldZone.CenterSend,
            resolveHoldZone(51f, 0f, HoldZone.RightDraft, enter, exit),
        )

        // 上滑进入 UpLock + 迟滞
        assertEquals(HoldZone.UpLock, resolveHoldZone(0f, -64f, HoldZone.CenterSend, enter, exit))
        assertEquals(HoldZone.UpLock, resolveHoldZone(0f, -52f, HoldZone.UpLock, enter, exit))
        assertEquals(HoldZone.CenterSend, resolveHoldZone(0f, -51f, HoldZone.UpLock, enter, exit))

        // 对角边界与向下滑
        assertEquals(
            HoldZone.LeftCancel,
            resolveHoldZone(-64f, -64f, HoldZone.CenterSend, enter, exit),
        )
        assertEquals(HoldZone.UpLock, resolveHoldZone(-63f, -64f, HoldZone.CenterSend, enter, exit))
        assertEquals(
            HoldZone.CenterSend,
            resolveHoldZone(-64f, 100f, HoldZone.CenterSend, enter, exit),
        )
    }

    @Test
    fun rightDraftFinishesToDraftWithoutAutoSendingEvenWhenAutoSendEnabled() {
        val engine = StubEngine()
        val talk = Talk(engine, autoSend = true)
        val delivered = mutableListOf<Pair<String, Boolean>>()
        talk.onText = { text, send -> delivered += text to send }

        assertTrue(talk.hold())
        assertEquals(VoiceGesturePhase.Holding(HoldZone.CenterSend), talk.gesturePhase)
        talk.holdZone = HoldZone.RightDraft
        assertEquals(VoiceGesturePhase.Holding(HoldZone.RightDraft), talk.gesturePhase)

        talk.release()
        assertEquals(1, engine.finishes)
        assertEquals(VoiceGesturePhase.Finishing(directSend = false), talk.gesturePhase)

        engine.deliver("先存到草稿改改")
        assertEquals(listOf("先存到草稿改改" to false), delivered)
        assertEquals(VoiceGesturePhase.Idle, talk.gesturePhase)
    }

    @Test
    fun leftCancelDiscardsWithoutFinishing() {
        val engine = StubEngine()
        val talk = Talk(engine)
        assertTrue(talk.hold())
        talk.holdZone = HoldZone.LeftCancel
        assertTrue(talk.cancelling)

        talk.release()
        assertEquals(1, engine.cancels)
        assertEquals(0, engine.finishes)
        assertEquals(VoiceGesturePhase.Idle, talk.gesturePhase)
        assertFalse(talk.cancelling)
    }

    @Test
    fun upLockTransitionsImmediatelyToHandsFreeDictatingAndReleaseIsNoOp() {
        val engine = StubEngine()
        val talk = Talk(engine, autoSend = true)
        val delivered = mutableListOf<Pair<String, Boolean>>()
        talk.onText = { text, send -> delivered += text to send }

        assertTrue(talk.hold())
        talk.lockHandsFree()
        assertFalse(talk.holding)
        assertTrue(talk.locked)
        assertEquals(VoiceGesturePhase.Dictating, talk.gesturePhase)
        assertFalse("免提锁定不得自动静音收尾", engine.autoEnd)

        // 手指抬起必须是完全空操作
        talk.release()
        assertEquals(0, engine.finishes)
        assertEquals(0, engine.cancels)
        assertTrue(talk.locked)
        assertTrue(engine.state.value.active)

        // 显式「转草稿」写入草稿不直发
        talk.finishDraft()
        assertEquals(1, engine.finishes)
        engine.deliver("免提转草稿")
        assertEquals(listOf("免提转草稿" to false), delivered)
        assertFalse(talk.locked)
    }

    @Test
    fun settleSynchronizesAutoEndForShortPressInAutoSendMode() {
        val engine = StubEngine()
        val talk = Talk(engine, autoSend = true)
        val delivered = mutableListOf<Pair<String, Boolean>>()
        talk.onText = { text, send -> delivered += text to send }

        // 150ms 后进入 hold（启动时 autoEnd = false）
        assertTrue(talk.hold())
        assertEquals(listOf(false), engine.autoEndHistory)

        // 350ms 内松手触发 settle()：必须把 autoEnd = true 同步给正在运行的引擎（P1-02）
        talk.settle()
        assertFalse(talk.holding)
        assertEquals(VoiceGesturePhase.Dictating, talk.gesturePhase)
        assertTrue("settle() 必须动态开启引擎 autoEnd", engine.autoEnd)
        assertEquals(listOf(false, true), engine.autoEndHistory)

        // 引擎静音自动收尾后直接发送
        engine.deliver("今天天气怎样")
        assertEquals(listOf("今天天气怎样" to true), delivered)
    }
}
