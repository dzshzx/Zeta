package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.ToastSink
import com.dzshzx.zeta.core.voice.SpeechPhase
import com.dzshzx.zeta.core.voice.SpeechState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** 按住说话手势给读屏用户的自定义操作与点击替代。 */
class HoldToTalkA11yTest : ComposeUiTest() {
    private class FakeTalkInput : TalkInput {
        override val state = MutableStateFlow(SpeechState())
        var starts = 0
        var finishes = 0
        var cancels = 0

        override fun start(onResult: (String) -> Unit, onError: (String) -> Unit): Boolean {
            starts++
            state.value = SpeechState(phase = SpeechPhase.Listening)
            return true
        }

        override fun finish() {
            finishes++
            state.value = SpeechState(phase = SpeechPhase.Idle)
        }

        override fun cancel() {
            cancels++
            state.value = SpeechState(phase = SpeechPhase.Idle)
        }
    }

    @Test
    fun customActionsStartFinishAndCancelVoiceInput() {
        val fake = FakeTalkInput()
        val voice = HoldToTalk(fake, ToastSink { _, _ -> })
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                val talk by fake.state.collectAsState()
                val haptics = LocalHapticFeedback.current
                Box(
                    Modifier.size(36.dp).testTag("mic-${talk.active}").holdToTalk(
                        voice,
                        haptics,
                    ) {},
                )
            }
        }
        compose.waitForIdle()

        val idleActions =
            compose
                .onNodeWithTag("mic-false")
                .fetchSemanticsNode()
                .config
                .getOrNull(SemanticsActions.CustomActions)
        assertNotNull(idleActions)
        val start = idleActions!!.firstOrNull { it.label == Strings.composerStartVoiceInput() }
        assertNotNull(start)
        assertTrue(start!!.action())
        compose.waitForIdle()
        assertEquals(1, fake.starts)

        val activeActions =
            compose
                .onNodeWithTag("mic-true")
                .fetchSemanticsNode()
                .config
                .getOrNull(SemanticsActions.CustomActions)
        assertNotNull(activeActions)
        val finish = activeActions!!.firstOrNull { it.label == Strings.composerFinishVoiceInput() }
        val cancel = activeActions.firstOrNull { it.label == Strings.composerCancelVoiceInput() }
        assertNotNull(finish)
        assertNotNull(cancel)

        assertTrue(finish!!.action())
        compose.waitForIdle()
        assertEquals(1, fake.finishes)

        // 再次进入录音态测试取消操作
        fake.start({}, {})
        compose.waitForIdle()
        val cancelAgain =
            compose
                .onNodeWithTag("mic-true")
                .fetchSemanticsNode()
                .config
                .getOrNull(SemanticsActions.CustomActions)!!
                .first { it.label == Strings.composerCancelVoiceInput() }
        assertTrue(cancelAgain.action())
        compose.waitForIdle()
        assertEquals(1, fake.cancels)
    }
}
