package com.dzshzx.zeta.assistant

import androidx.compose.runtime.CompositionLocalProvider
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.dzshzx.zeta.core.voice.SpeechEngine
import com.dzshzx.zeta.core.voice.SpeechInputError
import com.dzshzx.zeta.core.voice.SpeechPhase
import com.dzshzx.zeta.core.voice.SpeechState
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.voice.Talk
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class VoiceWaveMotionScaleTest : ComposeUiTest(motionScale = 1f) {
    @Test
    fun voiceWaveAdvancesWhileStartedAndPausesWhenStopped() {
        compose.mainClock.autoAdvance = false
        val owner =
            object : LifecycleOwner {
                val registry =
                    LifecycleRegistry.createUnsafe(this).apply {
                        currentState = Lifecycle.State.RESUMED
                    }
                override val lifecycle: Lifecycle
                    get() = registry
            }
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
        compose.setContent {
            CompositionLocalProvider(LocalLifecycleOwner provides owner) {
                VoiceWave(talk = talk, onPhaseChange = { phases += it })
            }
        }
        compose.mainClock.advanceTimeBy(320L)
        val whileStarted = phases.size
        assertTrue("1x 且 STARTED 时声波相位应推进", whileStarted > 0 && phases.last() > 0f)

        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.CREATED }
        compose.waitForIdle()
        val atStop = phases.size
        compose.mainClock.advanceTimeBy(500L)
        assertEquals("退到后台后声波帧循环应停止", atStop, phases.size)

        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.RESUMED }
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(200L)
        assertTrue("回到前台后声波帧循环应恢复推进", phases.size > atStop)
    }
}
