package com.dzshzx.zeta.assistant

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.LinearOutSlowInEasing
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.hapticfeedback.HapticFeedback
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.platform.SoftwareKeyboardController
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.voice.Talk
import com.dzshzx.zeta.ui.voice.insertSpoken
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Job
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.anim.folmeSpring
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val TopClearance = 88.dp

private val IdleOpenDistance = 56.dp

private const val IdleLiftRatio = 0.45f

/**
 * 数字助理的浮窗整页，铺满透明 activity 的窗口。从下到上：压暗与底部托底、点外面关闭的一层、唤起光效、贴底的一列内容。
 *
 * [reply] 为 null 时是唤起态（带上的屏幕、说明、建议问题、输入栏几颗浮起的胶囊），否则是面板态（贴底铺开的回答面板加输入栏）。回答只在回答区里读，
 * 流式出字时这里和输入栏、建议行都跳过重组；进出场、压暗等动画值只在绘制和布局阶段读。
 */
@Composable
internal fun AssistantScreen(
    screen: ScreenChip?,
    reply: ReplyView?,
    draft: TextFieldState,
    suggestions: List<String>,
    sending: Boolean,
    problem: String?,
    visible: Boolean,
    onSend: (String) -> Unit,
    onToggleScreen: () -> Unit,
    onOpen: () -> Unit,
    onDismiss: () -> Unit,
    autoFocus: Boolean = false,
    onStop: () -> Unit = {},
    bottomCornerRadius: Float = 0f,
    inputHint: String = Strings.assistantInputHint(Harnesses.shortTitle(Harnesses.DEFAULT)),
    talk: Talk? = null,
    onExitSettled: () -> Unit = {},
) {
    val palette = assistantPalette()
    val latest = rememberUpdatedState(reply)
    val readReply = remember { { latest.value } }
    val latestVisible = rememberUpdatedState(visible)
    val latestExitSettled = rememberUpdatedState(onExitSettled)
    val hasReply = reply != null
    val busy = reply?.busy == true
    val motion = remember { EntryMotion() }
    LaunchedEffect(motion) { motion.play() }
    val exit =
        animateFloatAsState(
            targetValue = if (visible) 0f else 1f,
            animationSpec =
                tween(AssistantWindowMachine.EXIT_ANIMATION_MS.toInt(), easing = ExitEasing),
            finishedListener = { value ->
                if (value >= 1f && !latestVisible.value) latestExitSettled.value()
            },
        )
    val panel =
        animateFloatAsState(
            if (hasReply) 1f else 0f,
            tween(220, easing = LinearOutSlowInEasing),
        )
    val actions = rememberActions(onSend, onToggleScreen, onOpen, onDismiss, onStop, sending)
    val focus = remember { FocusRequester() }
    val editable = !busy && !sending
    val composer =
        remember(draft, busy, editable, inputHint, talk) {
            ComposerState(
                draft = draft,
                busy = busy,
                editable = editable,
                hint = inputHint,
                focus = focus,
                submit = { actions.submit(draft) },
                stop = actions.stop,
                talk = talk,
            )
        }
    if (talk != null) {
        SideEffect {
            talk.onText = { text, send ->
                draft.insertSpoken(text)
                if (send) actions.submit(draft)
            }
        }
        LaunchedEffect(visible) { if (!visible) talk.cancel() }
    }
    val layers = remember(motion, exit, panel) { ContentLayers(motion, exit, panel) }
    AutoFocus(motion, autoFocus && visible && !hasReply && editable, talk, focus)
    Box(modifier = Modifier.fillMaxSize()) {
        Scrim(palette, motion, panel, exit)
        Spacer(
            modifier =
                Modifier.fillMaxSize().pointerInput(Unit) {
                    detectTapGestures { actions.dismiss() }
                },
        )
        WakeGlow(visible = visible, bottomCornerRadius = bottomCornerRadius)
        if (talk != null) VoiceWave(talk, Modifier.align(Alignment.BottomCenter))
        ContentColumn(
            layers = layers,
            palette = palette,
            reply = readReply,
            hasReply = hasReply,
            onOpen = actions.open,
            onDismiss = actions.dismiss,
        ) {
            if (!hasReply) screen?.let { ScreenRow(it, palette, actions.toggle) }
            problem?.let { ProblemBlock(it, palette) }
            SuggestionRow(suggestions, shown = !hasReply, palette, actions.pick)
            ComposerRow(composer, keyboardUp(), palette)
        }
    }
}

private class AssistantActions(
    private val latest: State<Callbacks>,
    private val keyboard: () -> SoftwareKeyboardController?,
) {
    private fun send(text: String) {
        keyboard()?.hide()
        latest.value.send(text)
    }

    /** 提交输入栏：取草稿全文，先清空草稿再发。 */
    fun submit(draft: TextFieldState) = send(draft.takeAll())

    /** 点了建议问题：正在发第一问时不算数，草稿不动。 */
    val pick: (String) -> Unit = { if (!latest.value.sending) send(it) }
    val toggle: () -> Unit = { latest.value.toggle() }
    val open: () -> Unit = { latest.value.open() }
    val dismiss: () -> Unit = { latest.value.dismiss() }
    val stop: () -> Unit = { latest.value.stop() }
}

private class Callbacks(
    val send: (String) -> Unit,
    val toggle: () -> Unit,
    val open: () -> Unit,
    val dismiss: () -> Unit,
    val stop: () -> Unit,
    val sending: Boolean,
)

@Composable
private fun rememberActions(
    onSend: (String) -> Unit,
    onToggleScreen: () -> Unit,
    onOpen: () -> Unit,
    onDismiss: () -> Unit,
    onStop: () -> Unit,
    sending: Boolean,
): AssistantActions {
    val latest =
        rememberUpdatedState(Callbacks(onSend, onToggleScreen, onOpen, onDismiss, onStop, sending))
    val keyboard by rememberUpdatedState(LocalSoftwareKeyboardController.current)
    return remember { AssistantActions(latest) { keyboard } }
}

@Composable
private fun keyboardUp(): Boolean {
    val ime = WindowInsets.ime
    val nav = WindowInsets.navigationBars
    val density = LocalDensity.current
    val up by
        remember(density) { derivedStateOf { ime.getBottom(density) > nav.getBottom(density) } }
    return up
}

private class EntryMotion {
    val dim = Animatable(0f)
    val fade = Animatable(0f)
    val rise = Animatable(0f)

    /** 进场动画放完即可聚焦，不再叠加 850ms 空等墙。 */
    var settled by mutableStateOf(false)
        private set

    suspend fun play() {
        coroutineScope {
            launch {
                dim.animateTo(1f, tween(240, delayMillis = 50, easing = LinearOutSlowInEasing))
            }
            launch {
                fade.animateTo(1f, tween(180, delayMillis = 50, easing = FastOutSlowInEasing))
            }
            launch { rise.animateTo(1f, tween(210, delayMillis = 50, easing = EmphasizedEasing)) }
        }
        settled = true
    }
}

@Composable
private fun AutoFocus(motion: EntryMotion, wanted: Boolean, talk: Talk?, focus: FocusRequester) {
    val window = LocalWindowInfo.current
    val keyboard = LocalSoftwareKeyboardController.current
    var done by remember { mutableStateOf(false) }
    val talkActive =
        if (talk != null) {
            val activeFlow = remember(talk) { talk.state.map { it.active }.distinctUntilChanged() }
            val engineActive by activeFlow.collectAsStateWithLifecycle(talk.state.value.active)
            engineActive || talk.holding || talk.pressing
        } else {
            false
        }
    LaunchedEffect(talkActive) { if (talkActive) done = true }
    LaunchedEffect(motion.settled, wanted, talkActive) {
        if (done || !motion.settled || !wanted || talkActive) return@LaunchedEffect
        snapshotFlow { window.isWindowFocused }.first { it }
        val stillTalking =
            talk != null && (talk.state.value.active || talk.holding || talk.pressing)
        if (done || stillTalking) {
            done = true
            return@LaunchedEffect
        }
        done = true
        runCatching { focus.requestFocus() }
        keyboard?.show()
    }
}

@Composable
private fun Scrim(
    palette: AssistantPalette,
    motion: EntryMotion,
    panel: State<Float>,
    exit: State<Float>,
) {
    val ime = WindowInsets.ime
    val nav = WindowInsets.navigationBars
    Spacer(
        modifier =
            Modifier.fillMaxSize().drawBehind {
                val shown = motion.dim.value * (1f - exit.value)
                val dim = lerp(palette.idleDim, palette.panelDim, panel.value)
                val dimAlpha = dim.alpha * shown
                if (dimAlpha >= 0.002f) drawRect(dim.copy(alpha = dimAlpha))
                val backing = shown * (1f - panel.value)
                if (backing < 0.005f) return@drawBehind
                val lift = maxOf(ime.getBottom(this), nav.getBottom(this)).toFloat()
                val top = size.height - lift - 136.dp.toPx()
                val c = palette.backing
                drawRect(
                    brush =
                        Brush.verticalGradient(
                            0f to c.copy(alpha = 0f),
                            0.58f to c.copy(alpha = c.alpha * 0.5f * backing),
                            1f to c.copy(alpha = c.alpha * backing),
                            startY = top,
                            endY = size.height,
                        ),
                    topLeft = Offset(0f, top),
                )
            },
    )
}

private class ContentLayers(
    val motion: EntryMotion,
    val exit: State<Float>,
    val panel: State<Float>,
)

@Composable
private fun ContentColumn(
    layers: ContentLayers,
    palette: AssistantPalette,
    reply: () -> ReplyView?,
    hasReply: Boolean,
    onOpen: () -> Unit,
    onDismiss: () -> Unit,
    content: @Composable ColumnScope.() -> Unit,
) {
    val sheet = rememberSheetState(shown = hasReply)
    val scope = rememberCoroutineScope()
    val haptics = LocalHapticFeedback.current
    val density = LocalDensity.current
    val opener by rememberUpdatedState(onOpen)
    val dismisser by rememberUpdatedState(onDismiss)
    val drag = remember(density, haptics) { IdleDrag(haptics, density) }
    val shape = remember { SquircleShape(PanelCorner, PanelCorner, 0.dp, 0.dp) }
    val strokes = remember(density) { PanelStrokes(density) }
    val frame =
        remember(palette, shape, strokes, layers) {
            Modifier.panelFrame(palette, shape, strokes, layers.panel)
        }
    val framed by remember(hasReply) { derivedStateOf { hasReply || layers.panel.value > 0.001f } }
    Box(
        modifier =
            Modifier.fillMaxSize()
                .windowInsetsPadding(WindowInsets.statusBars.only(WindowInsetsSides.Top))
                .padding(top = TopClearance)
                .onSizeChanged { sheet.room = it.height },
        contentAlignment = Alignment.BottomCenter,
    ) {
        Column(
            modifier =
                Modifier.fillMaxWidth()
                    .graphicsLayer {
                        val exit = layers.exit.value
                        alpha = layers.motion.fade.value * (1f - exit)
                        translationY =
                            (1f - layers.motion.rise.value) * 14.dp.toPx() +
                                exit * 22.dp.toPx() +
                                drag.offset +
                                sheet.rubber
                    }
                    .then(frame)
                    .then(if (framed) Modifier.clip(shape) else Modifier)
                    .pointerInput(Unit) { detectTapGestures {} }
                    .then(
                        if (hasReply) Modifier
                        else
                            Modifier.pointerInput(drag) {
                                drag.attach(this, scope, { opener() }, { dismisser() })
                            },
                    )
                    .onSizeChanged { sheet.panel = it.height }
                    .windowInsetsPadding(
                        WindowInsets.ime
                            .union(WindowInsets.navigationBars)
                            .only(WindowInsetsSides.Bottom),
                    )
                    .windowInsetsPadding(
                        WindowInsets.navigationBars
                            .union(WindowInsets.displayCutout)
                            .only(WindowInsetsSides.Horizontal),
                    ),
        ) {
            if (hasReply) {
                PanelTop(
                    sheet,
                    reply,
                    palette,
                    onOpen,
                    onDismiss,
                    Modifier.weight(1f, fill = false),
                )
            }
            content()
        }
    }
}

private class IdleDrag(private val haptics: HapticFeedback, density: Density) {
    private val openAt = with(density) { IdleOpenDistance.toPx() }
    private val dismissAt = with(density) { AssistantDismissDistance.toPx() }
    private var raw = 0f
    private var armed = false

    private var dragged by mutableFloatStateOf(0f)

    private val back = Animatable(0f)
    private var returning by mutableStateOf(false)
    private var settling: Job? = null

    /** 整列此刻的上下位移。 */
    val offset: Float
        get() = if (returning) back.value else dragged

    suspend fun attach(
        input: PointerInputScope,
        scope: CoroutineScope,
        onOpen: () -> Unit,
        onDismiss: () -> Unit,
    ) {
        try {
            input.detectVerticalDragGestures(
                onDragStart = {
                    settling?.cancel()
                    val now = offset
                    returning = false
                    dragged = now
                    raw = if (now < 0f) now / IdleLiftRatio else now
                    armed = now < -openAt
                },
                onDragEnd = {
                    val at = dragged
                    when {
                        at < -openAt -> onOpen()
                        at > dismissAt -> onDismiss()
                    }
                    settle(scope)
                },
                onDragCancel = { settle(scope) },
            ) { change, dy ->
                change.consume()
                follow(dy)
            }
        } finally {
            // 拖动途中回复到达导致 pointerInput 卸载时，onDragCancel 不会被回调，主动归位避免面板卡在偏移上
            if (dragged != 0f && !returning) settle(scope)
        }
    }

    private fun follow(dy: Float) {
        raw += dy
        val shown = if (raw < 0f) raw * IdleLiftRatio else raw
        dragged = shown
        val ready = shown < -openAt
        if (ready && !armed) haptics.performHapticFeedback(HapticFeedbackType.LongPress)
        armed = ready
    }

    private fun settle(scope: CoroutineScope) {
        val from = dragged
        settling =
            scope.launch(start = CoroutineStart.UNDISPATCHED) {
                back.snapTo(from)
                returning = true
                back.animateTo(0f, tween(220))
            }
    }
}

@Composable
private fun PanelTop(
    sheet: SheetState,
    reply: () -> ReplyView?,
    palette: AssistantPalette,
    onOpen: () -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier,
) {
    val open by rememberUpdatedState(onOpen)
    val dismiss by rememberUpdatedState(onDismiss)
    val onRelease =
        remember<(SheetRelease) -> Unit> {
            { release ->
                when (release) {
                    SheetRelease.Dismiss -> dismiss()
                    SheetRelease.Handoff -> open()
                    is SheetRelease.Settle -> Unit
                }
            }
        }
    Column(modifier = modifier.fillMaxWidth().sheetHeight(sheet).clipToBounds()) {
        Handle(sheet, palette, onOpen, onRelease)
        ReplyArea(sheet, reply, palette, onOpen, onRelease, Modifier.weight(1f))
    }
}

@Composable
private fun Handle(
    sheet: SheetState,
    palette: AssistantPalette,
    onOpen: () -> Unit,
    onRelease: (SheetRelease) -> Unit,
) {
    val haptics = LocalHapticFeedback.current
    val ready by remember(sheet) { derivedStateOf { sheet.handoffReady } }
    val hinting by
        remember(sheet) { derivedStateOf { sheet.handoffProgress > HandoffHintProgress } }
    val hint = animateFloatAsState(if (hinting) 1f else 0f, tween(140))
    val hintShown by remember { derivedStateOf { hint.value > 0f } }
    val width by animateDpAsState(if (ready) 52.dp else 36.dp, folmeSpring(0.88f, 0.26f))
    val primary = MiuixTheme.colorScheme.primary
    val barColor by animateColorAsState(if (ready) primary else palette.handle, tween(160))
    LaunchedEffect(sheet) {
        snapshotFlow { sheet.handoffReady }
            .collect { if (it) haptics.performHapticFeedback(HapticFeedbackType.LongPress) }
    }
    val description = Strings.assistantContinueInZeta()
    Box(
        modifier =
            Modifier.fillMaxWidth()
                .height(38.dp)
                .sheetDrag(sheet, null, onRelease)
                .clickable(
                    interactionSource = null,
                    indication = null,
                    role = Role.Button,
                    onClick = onOpen,
                )
                .semantics { contentDescription = description },
    ) {
        Box(
            modifier =
                Modifier.align(Alignment.TopCenter)
                    .padding(top = 15.dp)
                    .graphicsLayer { translationY = -7.dp.toPx() * hint.value }
                    .size(width = width, height = 4.dp)
                    .background(barColor, CircleShape),
        )
        if (hintShown) {
            HandoffHint(
                ready,
                palette,
                { hint.value },
                Modifier.align(Alignment.BottomCenter).padding(bottom = 3.dp),
            )
        }
    }
}

@Composable
private fun HandoffHint(
    ready: Boolean,
    palette: AssistantPalette,
    alpha: () -> Float,
    modifier: Modifier,
) {
    Text(
        text = if (ready) Strings.assistantReleaseToOpen() else Strings.assistantPullToOpen(),
        fontSize = 11.sp,
        lineHeight = 14.sp,
        fontWeight = ZetaFontWeight.Label,
        color = if (ready) MiuixTheme.colorScheme.primary else palette.secondary,
        maxLines = 1,
        modifier = modifier.graphicsLayer { this.alpha = alpha() },
    )
}
