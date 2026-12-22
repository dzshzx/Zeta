package com.dzshzx.zeta.ui.voice

import android.Manifest
import android.app.Application
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.hapticfeedback.HapticFeedback
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.AwaitPointerEventScope
import androidx.compose.ui.input.pointer.PointerInputChange
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.core.voice.SpeechConfig
import com.dzshzx.zeta.core.voice.SpeechEngine
import com.dzshzx.zeta.core.voice.SpeechInput
import com.dzshzx.zeta.core.voice.SpeechInputError
import com.dzshzx.zeta.core.voice.SpeechPhase
import com.dzshzx.zeta.core.voice.SpeechSegments
import com.dzshzx.zeta.core.voice.SpeechState
import com.dzshzx.zeta.core.voice.SpeechUsage
import com.dzshzx.zeta.core.voice.VoiceInput
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.MainActivity
import com.dzshzx.zeta.ui.settings.SettingsLink
import com.dzshzx.zeta.ui.settings.SettingsSubPage
import kotlinx.coroutines.flow.StateFlow

/** 语音输入没成的原因；[configure] 时给一个去语音输入设置的入口。 */
@Immutable data class TalkProblem(val message: String, val configure: Boolean)

/**
 * 麦克风键背后的一场语音输入，聊天的输入栏和助理浮窗共用：
 * - 轻点：开始听写，再点一次（或点「完成」）说完，文字进草稿；[autoSend] 时说完一句就自己收尾并直接发送。
 * - 按住：松手就发送，移开再松手是取消。没等松手就自己停了的（录满时长、静音太久）只进草稿。
 *
 * [permitted] 查麦克风权限，没有时去要并返回 false；给了回调的，用户同意后接着做。
 */
@Stable
class Talk(
    private val engine: SpeechEngine,
    private val autoSend: Boolean = false,
    private val permitted: (then: (() -> Unit)?) -> Boolean = { true },
) {
    val state: StateFlow<SpeechState>
        get() = engine.state

    /** 这一场是按住说的，松手后等结果时也还算。 */
    var holding by mutableStateOf(false)
        private set

    /** 手指正按在麦克风键上（含进入按住前的 150ms 窗口），避免助理自动聚焦在按下瞬间顶走按钮。 */
    var pressing by mutableStateOf(false)
        internal set

    /** 手指移开了，这时松手是取消。 */
    var cancelling by mutableStateOf(false)

    var problem by mutableStateOf<TalkProblem?>(null)
        private set

    private var send = false

    /** 识别出的文字（不空）交给谁；第二个参数为真时接着就发送。 */
    var onText: (String, Boolean) -> Unit = { _, _ -> }

    fun tap() {
        if (permitted { begin(hold = false) }) begin(hold = false)
    }

    fun hold(): Boolean {
        if (!permitted(null)) return false
        begin(hold = true)
        return true
    }

    private fun begin(hold: Boolean) {
        reset()
        holding = hold
        send = autoSend && !hold
        engine.start(
            autoEnd = autoSend && !hold,
            onResult = { text ->
                val direct = send
                reset()
                if (text.isBlank()) problem = TalkProblem(Strings.composerNoSpeechHeard(), false)
                else onText(text.trim(), direct)
            },
            onError = { error ->
                reset()
                problem =
                    TalkProblem(error.message, configure = error.code == SpeechInputError.CLOUD)
            },
        )
    }

    /** 说完了，等最后的文字；[send] 时收到就发送。引擎已自行进入收尾态时不再把结果改写成自动发送。 */
    fun finish(send: Boolean = false) {
        val phase = state.value.phase
        if (phase == SpeechPhase.Idle || phase == SpeechPhase.Finishing) return
        if (send) this.send = true
        engine.finish()
    }

    /** 按住的手松开了。 */
    fun release() {
        if (cancelling) cancel() else finish(send = true)
    }

    /** 按了一下就松手：当成轻点，接着听写。 */
    fun settle() {
        holding = false
        cancelling = false
        send = autoSend
    }

    fun cancel() {
        engine.cancel()
        reset()
    }

    fun dismissProblem() {
        problem = null
    }

    private fun reset() {
        holding = false
        cancelling = false
        send = false
        problem = null
    }

    companion object {
        /** 按住多久开始录音。 */
        const val HOLD_MS = 150L

        /** 从按下算，这么久之内松手的都当轻点。 */
        const val TAP_MS = 350L

        val CancelMargin = 36.dp
    }
}

/**
 * 手机上有能用的识别（系统的，或配好了云端的）时给一个 [Talk]，没有时为 null，界面上不出现麦克风键。 界面停下（切走、锁屏）或离开时丢掉进行中的一场。 去要麦克风权限的前后调
 * [onAsking]：系统的权限框会盖住界面。设置按 [config] 取，不给时用存着的（设置页试的是还没保存的）。
 */
@Composable
fun rememberTalk(
    autoSend: Boolean = false,
    onAsking: (Boolean) -> Unit = {},
    config: (() -> SpeechConfig)? = null,
): Talk? {
    val context = LocalContext.current
    val saved by remember(context) { speechConfigs(context).config }.collectAsStateWithLifecycle()
    val current by rememberUpdatedState(config ?: { saved })
    val system = remember { SpeechInput.available(context) }
    var then by remember { mutableStateOf<(() -> Unit)?>(null) }
    val asking by rememberUpdatedState(onAsking)
    val permission =
        rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
            asking(false)
            val next = then
            then = null
            when {
                !granted -> context.showToast(Strings.chatNoMicPermission(), long = true)
                next != null -> next()
                else -> context.showToast(Strings.chatHoldToTalkReady())
            }
        }
    val talk = remember {
        Talk(voiceInput(context) { current() }, autoSend) { next ->
            val granted =
                context.checkSelfPermission(Manifest.permission.RECORD_AUDIO) ==
                    PackageManager.PERMISSION_GRANTED
            if (!granted) {
                then = next
                asking(true)
                permission.launch(Manifest.permission.RECORD_AUDIO)
            }
            granted
        }
    }
    LifecycleEventEffect(Lifecycle.Event.ON_PAUSE) { talk.cancel() }
    DisposableEffect(talk) { onDispose { talk.cancel() } }
    return talk.takeIf { system || current().cloud != null }
}

private fun speechConfigs(context: Context) =
    ZetaRuntime.get(context.applicationContext as Application).speech

private fun voiceInput(context: Context, config: () -> SpeechConfig): VoiceInput {
    val runtime = ZetaRuntime.get(context.applicationContext as Application)
    return VoiceInput(
        context,
        config,
        hub = { runtime.host.hubBridge?.speech },
        usage = SpeechUsage.of(context),
    )
}

internal fun openVoiceSettings(context: Context) {
    context.startActivity(
        Intent(context, MainActivity::class.java)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP)
            .putExtra(SettingsLink.EXTRA, SettingsSubPage.Voice.link),
    )
}

/** 把识别出的文字放进草稿：替换选中的，没有选中就插在光标处；和前后的英文单词之间补上空格。 */
internal fun TextFieldState.insertSpoken(spoken: String) = edit {
    val range = selection
    val before = asCharSequence().subSequence(0, range.min).toString()
    val after = asCharSequence().subSequence(range.max, length).toString()
    val head = SpeechSegments.join(listOf(before, spoken)).substring(before.length)
    val piece = SpeechSegments.join(listOf(head, after)).dropLast(after.length)
    replace(range.min, range.max, piece)
    selection = TextRange(range.min + piece.length)
}

/** 麦克风键上的手势：轻点、按住说话、移开取消（[Talk]）。手势被打断（页面切走、来电）时丢掉按住的这一场。 */
internal fun Modifier.talkGesture(talk: Talk, haptics: HapticFeedback): Modifier =
    pointerInput(talk) {
        val margin = Talk.CancelMargin.toPx()
        awaitEachGesture {
            val down = awaitFirstDown()
            down.consume()
            talk.pressing = true
            try {
                val before = talk.state.value
                when {
                    before.phase == SpeechPhase.Finishing -> Unit
                    before.active -> {
                        if (awaitUp(down)?.position?.nearby(size, margin) == true) {
                            haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                            talk.finish()
                        }
                    }
                    else -> {
                        var lifted = false
                        val quick =
                            withTimeoutOrNull(Talk.HOLD_MS) {
                                lifted = awaitUp(down) != null
                                true
                            } ?: false
                        if (quick) {
                            if (lifted) {
                                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                talk.tap()
                            }
                        } else if (talk.hold()) {
                            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                            followHold(down, talk, haptics, margin)
                        }
                    }
                }
            } finally {
                talk.pressing = false
            }
        }
    }

/** 等这根手指抬起来；手势被别处接走时返回 null。 */
private suspend fun AwaitPointerEventScope.awaitUp(down: PointerInputChange): PointerInputChange? {
    while (true) {
        val change = awaitPointerEvent().changes.firstOrNull { it.id == down.id } ?: return null
        if (change.isConsumed) return null
        change.consume()
        if (!change.pressed) return change
    }
}

private suspend fun AwaitPointerEventScope.followHold(
    down: PointerInputChange,
    talk: Talk,
    haptics: HapticFeedback,
    margin: Float,
) {
    var done = false
    try {
        while (true) {
            val change = awaitPointerEvent().changes.firstOrNull { it.id == down.id } ?: return
            change.consume()
            if (!talk.holding || !talk.state.value.active) {
                // 这一场已经自己停了或被全局单活抢占：等手抬起来，免得同一根手指又开一场
                done = true
                if (change.pressed) continue else return
            }
            val away = !change.position.nearby(size, margin)
            if (away != talk.cancelling) {
                talk.cancelling = away
                haptics.performHapticFeedback(HapticFeedbackType.SegmentTick)
            }
            if (!change.pressed) {
                done = true
                if (!away && change.uptimeMillis - down.uptimeMillis < Talk.TAP_MS) talk.settle()
                else talk.release()
                return
            }
        }
    } finally {
        if (!done) talk.cancel()
    }
}

internal fun Offset.nearby(size: IntSize, margin: Float): Boolean =
    x in -margin..size.width + margin && y in -margin..size.height + margin
