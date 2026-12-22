package com.dzshzx.zeta.assistant

import com.dzshzx.zeta.core.voice.SpeechEngine
import com.dzshzx.zeta.core.voice.SpeechInputError
import com.dzshzx.zeta.core.voice.SpeechPhase
import com.dzshzx.zeta.core.voice.SpeechState
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.voice.Talk
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.Assert.assertTrue
import org.junit.Test

class VoiceWaveZeroScaleTest : ComposeUiTest(motionScale = 0f) {
    @Test
    fun voiceWaveFreezesFrameLoopUnderZeroMotionScale() {
        compose.mainClock.autoAdvance = false
        val engine =
            object : SpeechEngine {
                override val state = MutableStateFlow(SpeechState(SpeechPhase.Listening))

                override fun start(
                    autoEnd: Boolean,
                    onResult: (String) -> Unit,
                    onError: (SpeechInputError) -> Unit,
                ) = Unit

                override fun finish() = Unit

                override fun cancel() = Unit
            }
        val talk = Talk(engine)
        val phases = mutableListOf<Float>()
        compose.setContent { VoiceWave(talk = talk, onPhaseChange = { phases += it }) }
        compose.mainClock.advanceTimeBy(1_000L)
        compose.waitForIdle()
        assertTrue("0x 动画缩放下 VoiceWave 应熔断帧循环：实际触发 ${phases.size} 次", phases.isEmpty())
    }
}
