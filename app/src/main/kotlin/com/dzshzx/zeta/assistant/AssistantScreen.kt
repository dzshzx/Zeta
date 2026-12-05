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
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.i18n.Strings
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Job
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.anim.folmeSpring
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.squircle.LocalSquircleEnabled
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 内容层在状态栏下面再让出的高度：面板最高长到这里。 */
private val TopClearance = 88.dp

/** 唤起态整列上推这么多松手，打开 Zeta。 */
private val IdleOpenDistance = 56.dp

/** 唤起态整列往上拖时的跟手比例。 */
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
) {
    val palette = assistantPalette()
    val latest = rememberUpdatedState(reply)
    val readReply = remember { { latest.value } }
    val hasReply = reply != null
    val busy = reply?.busy == true
    val motion = remember { EntryMotion() }
    LaunchedEffect(motion) { motion.play() }
    val exit = animateFloatAsState(if (visible) 0f else 1f, tween(210, easing = ExitEasing))
    val panel =
        animateFloatAsState(
            if (hasReply) 1f else 0f,
            tween(220, easing = LinearOutSlowInEasing),
        )
    val actions = rememberActions(onSend, onToggleScreen, onOpen, onDismiss, onStop, sending)
    val focus = remember { FocusRequester() }
    val editable = !busy && !sending
    val composer =
        remember(draft, busy, editable, inputHint) {
            ComposerState(
                draft = draft,
                busy = busy,
                editable = editable,
                hint = inputHint,
                focus = focus,
                submit = { actions.submit(draft) },
                stop = actions.stop,
            )
        }
    val layers = remember(motion, exit, panel) { ContentLayers(motion, exit, panel) }
    AutoFocus(motion, autoFocus && visible && !hasReply && editable, focus)
    Box(modifier = Modifier.fillMaxSize()) {
        Scrim(palette, motion, panel, exit)
        Spacer(
            modifier =
                Modifier.fillMaxSize().pointerInput(Unit) {
                    detectTapGestures { actions.dismiss() }
                },
        )
        WakeGlow(visible = visible, bottomCornerRadius = bottomCornerRadius)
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
            InputBar(composer, keyboardUp(), palette)
        }
    }
}

/** 浮窗的几个动作。组合之间是同一个实例、同一组函数，里面总是调最新传进来的回调：往下传给输入栏、建议行时不因回调换了实例而重组， 流式出字时这些子项都能跳过。 */
private class AssistantActions(
    private val latest: State<Callbacks>,
    private val keyboard: () -> SoftwareKeyboardController?,
) {
    /** 用户要发一句话：先收起软键盘，再交给调用方。 */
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

/** 调用方这一次组合传进来的回调和发送状态。 */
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

/** 软键盘弹着：键盘底部高度大于导航栏。只在这个布尔值变化时引起重组。 */
@Composable
private fun keyboardUp(): Boolean {
    val ime = WindowInsets.ime
    val nav = WindowInsets.navigationBars
    val density = LocalDensity.current
    val up by
        remember(density) { derivedStateOf { ime.getBottom(density) > nav.getBottom(density) } }
    return up
}

/** 进场动画：压暗、内容淡入、内容上移，外加一段弹键盘前的等待。都服从动画倍率。 */
private class EntryMotion {
    val dim = Animatable(0f)
    val fade = Animatable(0f)
    val rise = Animatable(0f)
    private val hold = Animatable(0f)

    /** 进场放完、弹键盘前的等待也过去了。 */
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
            launch { hold.animateTo(1f, tween(850)) }
        }
        settled = true
    }
}

/** 进场放完以后，[wanted] 为真时等窗口真正拿到焦点，再把焦点交给输入框并弹键盘。只做一次。 */
@Composable
private fun AutoFocus(motion: EntryMotion, wanted: Boolean, focus: FocusRequester) {
    val window = LocalWindowInfo.current
    val keyboard = LocalSoftwareKeyboardController.current
    var done by remember { mutableStateOf(false) }
    LaunchedEffect(motion.settled, wanted) {
        if (done || !motion.settled || !wanted) return@LaunchedEffect
        snapshotFlow { window.isWindowFocused }.first { it }
        done = true
        runCatching { focus.requestFocus() }
        keyboard?.show()
    }
}

/** 压暗与托底：压暗在唤起态和面板态两种颜色之间插值；托底只在唤起态，垫在输入栏和键盘交界处。 */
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

/** 内容层要跟的几个动画值。 */
private class ContentLayers(
    val motion: EntryMotion,
    val exit: State<Float>,
    val panel: State<Float>,
)

/** 贴底的一列：先让出状态栏和 [TopClearance]，剩下的是可用区；底部让出键盘和导航栏，左右让出导航栏和刘海。面板态时面板底色画在这些内边距外面， 一直铺到屏幕底边。 */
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
    // 拖动阈值按密度换成像素：密度变了要重新建
    val drag = remember(density, haptics) { IdleDrag(haptics, density) }
    val squircle = LocalSquircleEnabled.current
    val shape = remember(squircle) { PanelShape(PanelCorner, squircle) }
    val strokes = remember(density) { PanelStrokes(density) }
    // 面板外形的绘制缓存按配色、形状和描边记住：外层重组时修饰符不变，缓存的路径和渐变不重建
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
                    // 列内的点按都在这里吃掉，只有列以外的压暗区才关浮窗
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

/**
 * 唤起态整列的竖向拖动：往上有阻尼，往下 1:1；松手时上推够了打开 Zeta、下拉够了关掉，然后回到原位。
 *
 * 拖动中的位移直接写进状态，由图层在绘制时读；只有松手归位交给动画。
 */
private class IdleDrag(private val haptics: HapticFeedback, density: Density) {
    private val openAt = with(density) { IdleOpenDistance.toPx() }
    private val dismissAt = with(density) { AssistantDismissDistance.toPx() }
    private var raw = 0f
    private var armed = false

    /** 手指拖出的位移（往上已乘阻尼）。 */
    private var dragged by mutableFloatStateOf(0f)

    /** 松手后归位的动画；[returning] 为真时位移取它。 */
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
                    // 归位途中又按住：从此刻的位置接着跟手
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

/** 面板上半截：把手加回答区，高度由 [SheetState] 定，超出部分裁掉。 */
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

/** 面板顶上的把手：点了或从最高档再上拉够了打开 Zeta；上拉时下面淡入提示，拉够了把手变宽变主色并振动一次。 */
@Composable
private fun Handle(
    sheet: SheetState,
    palette: AssistantPalette,
    onOpen: () -> Unit,
    onRelease: (SheetRelease) -> Unit,
) {
    val haptics = LocalHapticFeedback.current
    // 拉取位置每次手指移动都变，这里只在够不够打开 Zeta 翻转时重组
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

/** 把手下面的上拉提示：没拉够时是次文字色的「继续上拉」，拉够了是主色的「松手进入」。[alpha] 只在绘制时读。 */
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
        fontWeight = FontWeight.Medium,
        color = if (ready) MiuixTheme.colorScheme.primary else palette.secondary,
        maxLines = 1,
        modifier = modifier.graphicsLayer { this.alpha = alpha() },
    )
}
