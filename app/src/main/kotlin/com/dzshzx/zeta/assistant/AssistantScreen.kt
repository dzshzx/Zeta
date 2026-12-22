package com.dzshzx.zeta.assistant

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.layout.Arrangement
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
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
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
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.drawOutline
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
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
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.PredictiveBackHandler
import com.dzshzx.zeta.ui.components.ZetaAlpha
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.ZetaStroke
import com.dzshzx.zeta.ui.components.ZetaType
import com.dzshzx.zeta.ui.components.currentMotionScale
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.scaledDelay
import com.dzshzx.zeta.ui.layout.rememberWindowLayout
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
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val TopClearance = 88.dp
private val CompactTopClearance = 16.dp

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
            animationSpec = ZetaMotion.effectsStandard(),
            finishedListener = { value ->
                if (value >= 1f && !latestVisible.value) latestExitSettled.value()
            },
        )
    val panel =
        animateFloatAsState(
            if (hasReply) 1f else 0f,
            ZetaMotion.effectsStandard(),
        )
    val actions = rememberActions(onSend, onToggleScreen, onOpen, onDismiss, onStop, sending)
    val backProgress = remember { Animatable(0f) }
    val backScope = rememberCoroutineScope()
    var backCancelJob by remember { mutableStateOf<Job?>(null) }
    PredictiveBackHandler(
        enabled = visible,
        onProgress = { progress, _ ->
            backCancelJob?.cancel()
            backProgress.snapTo(progress)
        },
        onCancel = {
            backCancelJob?.cancel()
            backCancelJob = backScope.launch {
                if (currentMotionScale() <= 0f) backProgress.snapTo(0f)
                else backProgress.animateTo(0f, ZetaMotion.SpatialSnappy)
            }
        },
        onBack = {
            backCancelJob?.cancel()
            actions.dismiss()
        },
    )
    LaunchedEffect(visible) {
        if (visible && backProgress.value > 0f) {
            backCancelJob?.cancel()
            backProgress.snapTo(0f)
        }
    }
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
    val layers =
        remember(motion, exit, panel, backProgress) {
            ContentLayers(motion, exit, panel, backProgress.asState())
        }
    AutoFocus(motion, autoFocus && visible && !hasReply && editable, talk, focus)
    Box(modifier = Modifier.fillMaxSize()) {
        Scrim(motion, panel, exit, layers.back)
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
            reply = readReply,
            hasReply = hasReply,
            onOpen = actions.open,
            onDismiss = actions.dismiss,
        ) {
            if (!hasReply) screen?.let { ScreenRow(it, actions.toggle) }
            problem?.let { ProblemBlock(it) }
            SuggestionRow(suggestions, shown = !hasReply, actions.pick)
            ComposerRow(composer, keyboardUp())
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
        scaledDelay(50)
        coroutineScope {
            launch { dim.animateTo(1f, ZetaMotion.EffectsStandard) }
            launch { fade.animateTo(1f, ZetaMotion.EffectsStandard) }
            launch { rise.animateTo(1f, ZetaMotion.SpatialSnappy) }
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
    motion: EntryMotion,
    panel: State<Float>,
    exit: State<Float>,
    back: State<Float>,
) {
    val colors = MiuixTheme.colorScheme
    val dark = colors.isDark
    val idleDimAlpha = ZetaAlpha.scrimIdle(dark)
    val panelDimAlpha = ZetaAlpha.scrimPanel(dark)
    val scrimBase = colors.windowDimming
    val backingColor = colors.surface.copy(alpha = ZetaAlpha.Backing)
    val ime = WindowInsets.ime
    val nav = WindowInsets.navigationBars
    Spacer(
        modifier =
            Modifier.fillMaxSize().drawWithCache {
                val backingBandPx = 136.dp.toPx()
                var cachedTop = Float.NaN
                var cachedBrush: Brush? = null
                onDrawBehind {
                    val backDim = 1f - 0.45f * back.value
                    val shown = motion.dim.value * (1f - exit.value) * backDim
                    val p = panel.value
                    val dimAlpha = (idleDimAlpha + (panelDimAlpha - idleDimAlpha) * p) * shown
                    if (dimAlpha >= 0.002f) drawRect(scrimBase.copy(alpha = dimAlpha))
                    val backing = shown * (1f - p)
                    if (backing < 0.005f) return@onDrawBehind
                    val lift = maxOf(ime.getBottom(this), nav.getBottom(this)).toFloat()
                    val top = size.height - lift - backingBandPx
                    val brush =
                        if (cachedBrush != null && cachedTop == top) {
                            cachedBrush!!
                        } else {
                            cachedTop = top
                            Brush.verticalGradient(
                                    0f to backingColor.copy(alpha = 0f),
                                    0.58f to backingColor.copy(alpha = backingColor.alpha * 0.5f),
                                    1f to backingColor,
                                    startY = top,
                                    endY = size.height,
                                )
                                .also { cachedBrush = it }
                        }
                    drawRect(brush = brush, topLeft = Offset(0f, top), alpha = backing)
                }
            },
    )
}

/** 回答面板 B2 纯实色底板：`surfaceContainer` 实底 + `0.5dp` 细描边，随 [progress] 淡入淡出，无 8 层软件投影。 */
private fun Modifier.assistantPanelSurface(
    fill: Color,
    outlineColor: Color,
    shape: Shape,
    progress: State<Float>,
): Modifier = drawWithCache {
    val outline = shape.createOutline(size, layoutDirection, this)
    val stroke = Stroke(ZetaStroke.Hairline.toPx())
    onDrawWithContent {
        val p = progress.value
        if (p > 0f) drawOutline(outline, fill, alpha = p)
        drawContent()
        if (p > 0f && size.height >= 8f) {
            drawOutline(outline, outlineColor, alpha = p, style = stroke)
        }
    }
}

private class ContentLayers(
    val motion: EntryMotion,
    val exit: State<Float>,
    val panel: State<Float>,
    val back: State<Float>,
)

@Composable
private fun ContentColumn(
    layers: ContentLayers,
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
    val shape = remember { RoundedCornerShape(ZetaCorner.Sheet, ZetaCorner.Sheet, 0.dp, 0.dp) }
    val colors = MiuixTheme.colorScheme
    val panelFill = colors.surfaceContainer
    val panelOutline = colors.outline
    val frame =
        remember(panelFill, panelOutline, shape, layers) {
            Modifier.assistantPanelSurface(panelFill, panelOutline, shape, layers.panel)
        }
    val framed by remember(hasReply) { derivedStateOf { hasReply || layers.panel.value > 0.001f } }
    val topClearance =
        if (rememberWindowLayout().isLandscapeCompact) CompactTopClearance else TopClearance
    Box(
        modifier =
            Modifier.fillMaxSize()
                .windowInsetsPadding(WindowInsets.statusBars.only(WindowInsetsSides.Top))
                .padding(top = topClearance)
                .onSizeChanged { sheet.room = it.height },
        contentAlignment = Alignment.BottomCenter,
    ) {
        Column(
            modifier =
                Modifier.fillMaxWidth()
                    .graphicsLayer {
                        val exit = layers.exit.value
                        val back = layers.back.value
                        val backScale = 1f - 0.05f * back
                        alpha = layers.motion.fade.value * (1f - exit)
                        scaleX = backScale
                        scaleY = backScale
                        transformOrigin = TransformOrigin(0.5f, 1f)
                        translationY =
                            (1f - layers.motion.rise.value) * 14.dp.toPx() +
                                exit * 22.dp.toPx() +
                                size.height * 0.24f * back +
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
                back.animateTo(0f, ZetaMotion.SpatialSnappy)
            }
    }
}

@Composable
private fun PanelTop(
    sheet: SheetState,
    reply: () -> ReplyView?,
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
        Handle(sheet, onOpen, onRelease)
        ReplyArea(sheet, reply, onOpen, onRelease, Modifier.weight(1f))
    }
}

@Composable
private fun Handle(
    sheet: SheetState,
    onOpen: () -> Unit,
    onRelease: (SheetRelease) -> Unit,
) {
    val haptics = LocalHapticFeedback.current
    val ready by remember(sheet) { derivedStateOf { sheet.handoffReady } }
    val hinting by
        remember(sheet) { derivedStateOf { sheet.handoffProgress > HandoffHintProgress } }
    val hint = animateFloatAsState(if (hinting) 1f else 0f, ZetaMotion.effectsFast())
    val hintShown by remember { derivedStateOf { hint.value > 0f } }
    val width by animateDpAsState(if (ready) 52.dp else 36.dp, ZetaMotion.spatialSnappy())
    val colors = MiuixTheme.colorScheme
    val handleColor = colors.onBackground.copy(alpha = ZetaAlpha.handle(colors.isDark))
    val barColor by
        animateColorAsState(if (ready) colors.primary else handleColor, ZetaMotion.effectsFast())
    LaunchedEffect(sheet) {
        snapshotFlow { sheet.handoffReady }
            .collect { if (it) haptics.performHapticFeedback(HapticFeedbackType.LongPress) }
    }
    val description = Strings.assistantContinueInZeta()
    Column(
        modifier =
            Modifier.fillMaxWidth()
                .heightIn(min = 38.dp)
                .sheetDrag(sheet, null, onRelease)
                .clickable(
                    interactionSource = null,
                    indication = null,
                    role = Role.Button,
                    onClick = onOpen,
                )
                .semantics { contentDescription = description }
                .padding(horizontal = 16.dp, vertical = 6.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        Box(
            modifier =
                Modifier.padding(
                        top = if (hintShown) 2.dp else 9.dp,
                        bottom = if (hintShown) 4.dp else 9.dp,
                    )
                    .size(width = width, height = 4.dp)
                    .background(barColor, CircleShape),
        )
        if (hintShown) {
            HandoffHint(
                ready,
                { hint.value },
                Modifier.padding(bottom = 2.dp),
            )
        }
    }
}

@Composable
private fun HandoffHint(
    ready: Boolean,
    alpha: () -> Float,
    modifier: Modifier,
) {
    val colors = MiuixTheme.colorScheme
    Text(
        text = if (ready) Strings.assistantReleaseToOpen() else Strings.assistantPullToOpen(),
        style = ZetaType.Micro.copy(fontWeight = ZetaFontWeight.Label),
        color = if (ready) colors.primary else colors.onSurfaceVariantSummary,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
        modifier = modifier.graphicsLayer { this.alpha = alpha() },
    )
}
