package com.dzshzx.zeta.shots

import com.dzshzx.zeta.core.voice.SpeechPhase
import com.dzshzx.zeta.core.voice.SpeechState
import com.dzshzx.zeta.ui.chat.HoldToTalk
import com.dzshzx.zeta.ui.chat.TalkInput
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.Test

/** 输入栏的按住说话：输入框空着时发送键是麦克风；按住时识别出的字显示在输入框里、卡片描主题色的边、底栏换成提示； 往上滑进取消区时换成红色。JVM 上没有识别服务，状态直接摆上去。 */
class HoldToTalkShots : ShotTest() {
    private fun voice(state: SpeechState, cancelling: Boolean = false): HoldToTalk {
        val input =
            object : TalkInput {
                override val state = MutableStateFlow(state)

                override fun start(onResult: (String) -> Unit, onError: (String) -> Unit) = false

                override fun finish() = Unit

                override fun cancel() = Unit
            }
        return HoldToTalk(input) { _, _ -> }.also { it.cancelling = cancelling }
    }

    @Test fun idle() = shootComposer("hold-to-talk-idle", voice = voice(SpeechState()))

    @Test
    fun listening() =
        shootComposer(
            "hold-to-talk-listening",
            voice =
                voice(
                    SpeechState(
                        SpeechPhase.Listening,
                        text = "帮我看看今天下午的日程，顺便",
                        level = 0.6f,
                    ),
                ),
        )

    @Test
    fun cancelling() =
        shootComposer(
            "hold-to-talk-cancelling",
            voice =
                voice(
                    SpeechState(SpeechPhase.Listening, text = "帮我看看今天下午的日程", level = 0.3f),
                    cancelling = true,
                ),
        )
}
