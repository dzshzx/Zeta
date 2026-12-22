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
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.input.pointer.SuspendingPointerInputModifierNode
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.node.DelegatingNode
import androidx.compose.ui.node.GlobalPositionAwareModifierNode
import androidx.compose.ui.node.ModifierNodeElement
import androidx.compose.ui.platform.InspectorInfo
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
import kotlin.math.abs
import kotlinx.coroutines.flow.StateFlow

/** 语音输入没成的原因；[configure] 时给一个去语音输入设置的入口。 */
@Immutable data class TalkProblem(val message: String, val configure: Boolean)

/** 按住说话四态扇区：默认居中松手发送，左滑取消，右滑转草稿，上滑立刻进入免提锁定。 */
enum class HoldZone {
    CenterSend,
    LeftCancel,
    RightDraft,
    UpLock,
}

/** 麦克风手势显式状态机相位。 */
sealed interface VoiceGesturePhase {
    data object Idle : VoiceGesturePhase

    /** 轻点听写或上滑锁定免提录音。 */
    data object Dictating : VoiceGesturePhase

    /** 手指按住录音中，位于 [zone] 扇区。 */
    data class Holding(val zone: HoldZone) : VoiceGesturePhase

    /** 收尾等待最终识别文本；[directSend] 为真时拿到结果后直接发送。 */
    data class Finishing(val directSend: Boolean) : VoiceGesturePhase
}

/**
 * 以按下瞬间坐标为锚点的四态扇区判定：
 * - 进入左/右/上扇区阈值 [enterPx]（64dp），返回 [HoldZone.CenterSend] 迟滞阈值 [exitPx]（52dp）；
 * - 水平与垂直按主导轴分割，避免对角线抖动误触；向下滑不触发任何退出动作，留在中心区。
 */
internal fun resolveHoldZone(
    dx: Float,
    dy: Float,
    current: HoldZone,
    enterPx: Float,
    exitPx: Float,
): HoldZone {
    val absX = abs(dx)
    val absY = abs(dy)
    val entered =
        when {
            dx <= -enterPx && absX >= absY -> HoldZone.LeftCancel
            dx >= enterPx && absX >= absY -> HoldZone.RightDraft
            dy <= -enterPx && absY > absX -> HoldZone.UpLock
            else -> null
        }
    if (entered != null) return entered
    return when (current) {
        HoldZone.CenterSend -> HoldZone.CenterSend
        HoldZone.LeftCancel ->
            if (-dx >= exitPx && absX >= absY) HoldZone.LeftCancel else HoldZone.CenterSend
        HoldZone.RightDraft ->
            if (dx >= exitPx && absX >= absY) HoldZone.RightDraft else HoldZone.CenterSend
        HoldZone.UpLock ->
            if (-dy >= exitPx && absY > absX) HoldZone.UpLock else HoldZone.CenterSend
    }
}

/**
 * 麦克风键背后的一场语音输入，聊天的输入栏和助理浮窗共用：
 * - 轻点：开始听写，再点一次（或点「完成」）说完，文字进草稿；[autoSend] 时说完一句就自己收尾并直接发送。
 * - 按住：默认松手直接发送；左滑（≥64dp）松手取消；右滑（≥64dp）松手转草稿不直发；上滑（≥64dp）立刻锁定进入免提听写，松手为空操作。
 * - 没等松手就自己停了的（录满时长、静音太久）只进草稿。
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

    /** 这一场是按住说的，松手后等结果时也还算（上滑锁定时转为免提听写，此项为 false）。 */
    var holding by mutableStateOf(false)
        private set

    /** 已通过上滑锁定进入免提听写：抬手不再结束录音，由状态条显式操作取消 / 转草稿 / 发送。 */
    var locked by mutableStateOf(false)
        private set

    /** 手指正按在麦克风键上（含进入按住前的 150ms 窗口），避免助理自动聚焦在按下瞬间顶走按钮。 */
    var pressing by mutableStateOf(false)
        internal set

    /** 按住说话当前所处扇区。 */
    var holdZone by mutableStateOf(HoldZone.CenterSend)
        internal set

    /** 兼容读取：手指是否位于左滑取消扇区。 */
    val cancelling: Boolean
        get() = holdZone == HoldZone.LeftCancel

    /** 显式四态手势相位视图。 */
    val gesturePhase: VoiceGesturePhase
        get() =
            when (state.value.phase) {
                SpeechPhase.Idle -> VoiceGesturePhase.Idle
                SpeechPhase.Finishing -> VoiceGesturePhase.Finishing(directSend = send)
                SpeechPhase.Starting,
                SpeechPhase.Listening ->
                    if (holding) VoiceGesturePhase.Holding(holdZone)
                    else VoiceGesturePhase.Dictating
            }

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

    /** 上滑锁定进入免提听写态：保持持续录音且不自动收尾，松手变为无操作。 */
    fun lockHandsFree() {
        val phase = state.value.phase
        if (!holding || phase == SpeechPhase.Idle || phase == SpeechPhase.Finishing) return
        holding = false
        locked = true
        holdZone = HoldZone.CenterSend
        send = false
        engine.setAutoEnd(false)
    }

    /** 说完了，等最后的文字；[send] 时收到就发送。引擎已自行进入收尾态时不再把结果改写成自动发送。 */
    fun finish(send: Boolean = false) {
        val phase = state.value.phase
        if (phase == SpeechPhase.Idle || phase == SpeechPhase.Finishing) return
        if (send) this.send = true
        engine.finish()
    }

    /** 显式收尾并写入草稿，绝不自动发送（用于右滑转草稿与免提锁定「转草稿」按钮）。 */
    fun finishDraft() {
        val phase = state.value.phase
        if (phase == SpeechPhase.Idle || phase == SpeechPhase.Finishing) return
        this.send = false
        engine.finish()
    }

    /** 按住的手松开了：按当前扇区决定直发、取消或转草稿；若已上滑锁定免提则松手为空操作。 */
    fun release() {
        if (!holding) return
        when (holdZone) {
            HoldZone.LeftCancel -> cancel()
            HoldZone.RightDraft -> finishDraft()
            HoldZone.CenterSend -> finish(send = true)
            HoldZone.UpLock -> lockHandsFree()
        }
    }

    /** 按了一下就松手（150–350ms 窗口）：当成轻点，接着听写并同步引擎 autoEnd 策略（P1-02）。 */
    fun settle() {
        holding = false
        locked = false
        holdZone = HoldZone.CenterSend
        send = autoSend
        engine.setAutoEnd(autoSend)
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
        locked = false
        holdZone = HoldZone.CenterSend
        send = false
        problem = null
    }

    companion object {
        /** 按住多久开始录音。 */
        const val HOLD_MS = 150L

        /** 从按下算，这么久之内松手的都当轻点。 */
        const val TAP_MS = 350L

        /** 轻点结束听写时按钮周边的容错外扩。 */
        val CancelMargin = 36.dp

        /** 进入左/右/上扇区的位移阈值（以按下点为锚点）。 */
        val HoldZoneEnter = 64.dp

        /** 离开左/右/上扇区回到中心区的迟滞阈值（12dp 防抖死区）。 */
        val HoldZoneExit = 52.dp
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

/** 麦克风键上的手势：轻点、按住四态扇区说话（居中发送 / 左滑取消 / 右滑转草稿 / 上滑免提锁定）。手势被打断（页面切走、来电）时丢掉按住的这一场。 */
internal fun Modifier.talkGesture(talk: Talk, haptics: HapticFeedback): Modifier =
    this then TalkGestureElement(talk, haptics)

private data class TalkGestureElement(
    val talk: Talk,
    val haptics: HapticFeedback,
) : ModifierNodeElement<TalkGestureNode>() {
    override fun create(): TalkGestureNode = TalkGestureNode(talk, haptics)

    override fun update(node: TalkGestureNode) {
        node.update(talk, haptics)
    }

    override fun InspectorInfo.inspectableProperties() {
        name = "talkGesture"
    }
}

/** 每个麦克风节点独立持有自己的 [LayoutCoordinates]，避免底栏与全屏编辑器共用同一 [Talk] 时坐标互相覆盖退化。 */
private class TalkGestureNode(
    private var talk: Talk,
    private var haptics: HapticFeedback,
) : DelegatingNode(), GlobalPositionAwareModifierNode {
    private var coordinates: LayoutCoordinates? = null

    private val pointerNode =
        delegate(
            SuspendingPointerInputModifierNode {
                handleTalkGestures(
                    talk = { talk },
                    haptics = { haptics },
                    coordinates = { coordinates },
                )
            },
        )

    fun update(newTalk: Talk, newHaptics: HapticFeedback) {
        val talkChanged = talk !== newTalk
        talk = newTalk
        haptics = newHaptics
        if (talkChanged) pointerNode.resetPointerInputHandler()
    }

    override fun onGloballyPositioned(coordinates: LayoutCoordinates) {
        this.coordinates = coordinates
    }

    override fun onDetach() {
        coordinates = null
    }
}

private suspend fun PointerInputScope.handleTalkGestures(
    talk: () -> Talk,
    haptics: () -> HapticFeedback,
    coordinates: () -> LayoutCoordinates?,
) {
    val margin = Talk.CancelMargin.toPx()
    val enterPx = Talk.HoldZoneEnter.toPx()
    val exitPx = Talk.HoldZoneExit.toPx()
    awaitEachGesture {
        val currentTalk = talk()
        val currentHaptics = haptics()
        val down = awaitFirstDown()
        down.consume()
        val anchorRoot = down.rootPosition(coordinates)
        currentTalk.pressing = true
        try {
            val before = currentTalk.state.value
            when {
                before.phase == SpeechPhase.Finishing -> Unit
                before.active -> {
                    if (awaitUp(down)?.position?.nearby(size, margin) == true) {
                        currentHaptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                        currentTalk.finish()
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
                            currentHaptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                            currentTalk.tap()
                        }
                    } else if (currentTalk.hold()) {
                        currentHaptics.performHapticFeedback(HapticFeedbackType.LongPress)
                        followHold(
                            down = down,
                            anchorRoot = anchorRoot,
                            talk = currentTalk,
                            haptics = currentHaptics,
                            coordinates = coordinates,
                            enterPx = enterPx,
                            exitPx = exitPx,
                        )
                    }
                }
            }
        } finally {
            currentTalk.pressing = false
        }
    }
}

private fun PointerInputChange.rootPosition(coordinates: () -> LayoutCoordinates?): Offset? =
    coordinates()?.takeIf { it.isAttached }?.localToRoot(position)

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
    anchorRoot: Offset?,
    talk: Talk,
    haptics: HapticFeedback,
    coordinates: () -> LayoutCoordinates?,
    enterPx: Float,
    exitPx: Float,
) {
    var done = false
    var anchor = anchorRoot
    try {
        while (true) {
            val change = awaitPointerEvent().changes.firstOrNull { it.id == down.id } ?: return
            change.consume()
            if (
                !talk.holding ||
                    !talk.state.value.active ||
                    talk.state.value.phase == SpeechPhase.Finishing
            ) {
                // 已锁定免提、正在收尾、自己停了或被全局单活抢占：等这根手指抬起即可，松手不触发额外动作
                done = true
                if (change.pressed) continue else return
            }
            val currentRoot = change.rootPosition(coordinates)
            if (currentRoot != null) {
                if (anchor == null) {
                    anchor = currentRoot
                } else {
                    val delta = currentRoot - anchor
                    val nextZone =
                        resolveHoldZone(
                            dx = delta.x,
                            dy = delta.y,
                            current = talk.holdZone,
                            enterPx = enterPx,
                            exitPx = exitPx,
                        )
                    if (nextZone == HoldZone.UpLock) {
                        talk.lockHandsFree()
                        haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                        done = true
                        if (!change.pressed) return
                        continue
                    }
                    if (nextZone != talk.holdZone) {
                        talk.holdZone = nextZone
                        haptics.performHapticFeedback(HapticFeedbackType.SegmentTick)
                    }
                }
            }
            if (!change.pressed) {
                done = true
                if (
                    talk.holdZone == HoldZone.CenterSend &&
                        change.uptimeMillis - down.uptimeMillis < Talk.TAP_MS
                ) {
                    talk.settle()
                } else {
                    talk.release()
                }
                return
            }
        }
    } finally {
        if (!done) talk.cancel()
    }
}

internal fun Talk.isDictating(): Boolean {
    val s = state.value
    return s.active && s.phase != SpeechPhase.Finishing && !holding
}

internal fun Offset.nearby(size: IntSize, margin: Float): Boolean =
    x in -margin..size.width + margin && y in -margin..size.height + margin
