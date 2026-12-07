package com.dzshzx.zeta.ui.overlay

import android.os.SystemClock
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.SizeTransform
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.FastOutLinearInEasing
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.VectorConverter
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.snap
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.clickable
import androidx.compose.foundation.indication
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.wrapContentHeight
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.State
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.layout
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.constrain
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.OverlayFocus
import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.phone.TouchMark
import com.dzshzx.zeta.phone.VirtualScreen
import com.dzshzx.zeta.ui.components.FoldEnter
import com.dzshzx.zeta.ui.components.FoldExit
import com.dzshzx.zeta.ui.components.StatusMark
import com.dzshzx.zeta.ui.components.StatusMarkSize
import com.dzshzx.zeta.ui.components.foldFadeSpec
import com.dzshzx.zeta.ui.components.foldSpec
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.LabelPill
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.RowArrow
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.TextField
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.floatSurface
import kotlin.math.roundToInt
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme
import top.yukonga.miuix.kmp.utils.SinkFeedback

/**
 * 顶部状态胶囊（照 Eta）：收起时一句当前步骤 + 思考尾句，后台屏幕在用时右侧镶一块 18×32dp 的实时微缩画面，宽度跟着内容走、有上限（照 HyperOS
 * 超级岛收起时的比例）；点一下原地展开：后台屏幕的画廊式展开画面（可以直接点、滑来接管）、“全屏”，以及补充 / 暂停·继续 / 停止。位置固定在状态栏下方、相对屏幕水平居中，不跟着 Claude
 * 的点按位置走，免得和目标控件重叠。
 */
@Composable
internal fun StatusCapsule(state: CapsuleState, controls: CapsuleControls) {
    val focus = state.focus ?: return
    val phase = focus.phase
    val screen = focus.screen
    val expanded = state.expanded
    val scope = rememberCoroutineScope()
    val keyboard = LocalSoftwareKeyboardController.current
    val focusManager = LocalFocusManager.current
    val supplement = remember(focus) { mutableStateOf("") }
    var supplementText by supplement
    var leavingInput by remember(focus) { mutableStateOf(false) }

    // 先收输入法再改窗口焦点，免得输入法在窗口失焦的一瞬间闪一下或留在屏上
    fun leaveInput(then: () -> Unit = {}) {
        if (leavingInput) return
        leavingInput = true
        supplementText = ""
        focusManager.clearFocus(force = true)
        keyboard?.hide()
        scope.launch {
            try {
                delay(80)
                controls.setInputMode(false)
                then()
            } finally {
                leavingInput = false
            }
        }
    }
    LaunchedEffect(expanded) {
        if (!expanded && state.inputMode) leaveInput()
    }
    // 转屏以后窗口拿到新配置时，状态栏下沿和屏幕高都要重新量（横屏时展开画面跟着收小）
    val configuration = LocalConfiguration.current
    LaunchedEffect(
        configuration.orientation,
        configuration.screenWidthDp,
        configuration.screenHeightDp,
    ) {
        controls.onScreenChanged()
    }

    // 只关心后台屏幕上的触摸（主屏上的由边缘流光表现）；刚出现时不补放旧的
    val touch = rememberAgentDisplayTouch(focus)

    // 进场、退场；退场放完告诉窗口（焦点没了就移除窗口）
    val visibility = remember { MutableTransitionState(false) }
    val target = state.shown && !state.materializing
    LaunchedEffect(target) { visibility.targetState = target }
    LaunchedEffect(visibility) {
        snapshotFlow { visibility.isIdle && !visibility.currentState }
            .collect { hidden -> if (hidden) controls.onExitSettled() }
    }

    // 收起时的宽度跟着内容走：标题行排版时量出来（见 CapsuleHeader），没量过时是 null
    val collapsedWidth = remember { mutableStateOf<Dp?>(null) }
    val motion =
        rememberCapsuleMotion(
            yielded = state.yielded,
            expanded = expanded,
            hasScreen = screen != null,
            collapsedWidth = collapsedWidth.value,
            onCollapsedSettled = controls::onCollapsedSettled,
        )
    val accent = animateColorAsState(phaseAccent(phase), tween(240), label = "capsule_accent")
    val step = focus.step.ifBlank { phaseLabel(phase) }
    // 后台屏幕没了时微缩画面还要淡出一下，留着上一块
    var lensScreen by remember(focus) { mutableStateOf(screen) }
    if (screen != null) lensScreen = screen

    AnimatedVisibility(
        visibleState = visibility,
        enter =
            slideInVertically(spring(Spring.DampingRatioLowBouncy, Spring.StiffnessMediumLow)) {
                -it
            } + fadeIn(tween(160)),
        exit = slideOutVertically(tween(160)) { -it } + fadeOut(tween(140)),
    ) {
        val headerSource = remember { MutableInteractionSource() }
        val toggle = capsuleToggle(expanded, step, headerSource, controls::toggle)
        CapsuleCard(motion, expanded, headerSource, toggle, controls) {
            CapsuleHeader(
                focus = focus,
                step = step,
                expanded = expanded,
                hasScreen = screen != null,
                lensScreen = lensScreen,
                touch = touch,
                accent = accent,
                toggle = toggle,
                collapsedWidth = collapsedWidth,
                controls = controls,
            )
            CapsulePanelFold(
                expanded = expanded,
                state = state,
                focus = focus,
                motion = motion,
                touch = touch,
                accent = accent,
                supplement = supplement,
                controls = controls,
                onCancelInput = { leaveInput() },
                onSendInput = { text -> leaveInput { focus.supplement(text) } },
            )
        }
    }
}

/** 控制区的单轴纵向展开/收起容器：不用 AnimatedVisibility(FoldEnter/FoldExit)，避免其二维 IntSize 动画被外框宽度逐帧变化重置计时而拖尾。 */
@Composable
private fun CapsulePanelFold(
    expanded: Boolean,
    state: CapsuleState,
    focus: OverlayFocus,
    motion: CapsuleMotion,
    touch: State<TouchMark?>,
    accent: State<Color>,
    supplement: MutableState<String>,
    controls: CapsuleControls,
    onCancelInput: () -> Unit,
    onSendInput: (String) -> Unit,
) {
    val panelAlpha =
        animateFloatAsState(
            targetValue = if (expanded) 1f else 0f,
            animationSpec = foldFadeSpec(expanded),
            label = "capsule_panel_alpha",
        )
    val keepPanel by remember(motion) { derivedStateOf { motion.expansion > 0f } }
    if (!expanded && !keepPanel) return
    Box(
        modifier = Modifier.capsuleFoldReveal({ motion.expansion }, { panelAlpha.value }),
    ) {
        CapsulePanel(
            state = state,
            focus = focus,
            motion = motion,
            touch = touch,
            accent = accent,
            supplement = supplement,
            controls = controls,
            onCancelInput = onCancelInput,
            onSendInput = onSendInput,
        )
    }
}

/** 后台屏幕上最近的一下触摸（主屏上的由边缘流光表现）；刚出现时不补放旧的。 */
@Composable
private fun rememberAgentDisplayTouch(focus: OverlayFocus): State<TouchMark?> {
    val touch = remember(focus) { mutableStateOf<TouchMark?>(null) }
    LaunchedEffect(focus) {
        focus.touches.collect { mark ->
            if (mark.onAgentDisplay && SystemClock.uptimeMillis() - mark.at < StaleTouchMs)
                touch.value = mark
        }
    }
    return touch
}

/** 胶囊的几个动画值；都是状态，在用到的地方才读（宽度和展开度在测量阶段，其余在绘制层），动画途中不重组。 */
private class CapsuleMotion(
    clearance: State<Float>,
    expansion: State<Float>,
    width: State<Dp>,
    corner: State<Dp>,
) {
    /** 为 Claude 的手势让路的进度：上移、收小、淡出。 */
    val clearance by clearance

    /** 展开进度，驱动控制区单轴纵向裁切、位移与微压回弹，与宽度、圆角共用 [foldSpec]。 */
    val expansion by expansion
    val width by width
    private val corner by corner

    /** 跟着圆角动画变的外形：取轮廓时才读圆角，阴影、裁切、底色和描边各自在绘制层跟着更新。 */
    val shape: Shape =
        object : Shape {
            override fun createOutline(
                size: Size,
                layoutDirection: LayoutDirection,
                density: Density,
            ) =
                SquircleShape(this@CapsuleMotion.corner)
                    .createOutline(size, layoutDirection, density)
        }
}

/**
 * 为 Claude 的手势让路时快速上移、收小、淡出，回来时弹簧落回；展开、收起及 [collapsedWidth] 变化时，展开度、宽度和圆角共用全应用统一的 [foldSpec]
 * 固定时长（后台屏幕展开时是画廊的外框圆角）；第一次量出宽度时直接就位，不从零长出来。收起放完调 [onCollapsedSettled]。
 */
@Composable
private fun rememberCapsuleMotion(
    yielded: Boolean,
    expanded: Boolean,
    hasScreen: Boolean,
    collapsedWidth: Dp?,
    onCollapsedSettled: () -> Unit,
): CapsuleMotion {
    val clearance =
        animateFloatAsState(
            targetValue = if (yielded) 1f else 0f,
            animationSpec =
                if (yielded) tween(180, easing = FastOutLinearInEasing)
                else spring(0.82f, Spring.StiffnessMediumLow),
            label = "capsule_clearance",
        )
    // 展开度、宽度与圆角同用 foldSpec(expanded)，确保展开(180ms)/收起(150ms)同帧到位且无过冲回弹
    val expansion =
        animateFloatAsState(
            targetValue = if (expanded) 1f else 0f,
            animationSpec = foldSpec(expanded),
            label = "capsule_expansion",
            finishedListener = { value -> if (value == 0f) onCollapsedSettled() },
        )
    val width =
        rememberCapsuleWidth(
            target =
                if (expanded) CapsuleLayout.capsuleWidth(true, hasScreen, 0f).dp
                else collapsedWidth,
            expanding = expanded,
        )
    val corner =
        animateDpAsState(
            targetValue = if (expanded && hasScreen) StageOuterCorner else CapsuleCorner,
            animationSpec = foldSpec(expanded),
            label = "capsule_corner",
        )
    return remember { CapsuleMotion(clearance, expansion, width, corner) }
}

/** 胶囊宽度的动画；[target] 为 null 时还没量出来，先不动。第一次有宽度时直接就位，不从零长出来。 */
@Composable
private fun rememberCapsuleWidth(target: Dp?, expanding: Boolean): State<Dp> {
    // 0dp 表示还没有过宽度
    val width = remember { Animatable(0.dp, Dp.VectorConverter) }
    LaunchedEffect(target) {
        if (target == null) return@LaunchedEffect
        if (width.value == 0.dp) width.snapTo(target)
        else width.animateTo(target, foldSpec(expanding))
    }
    return width.asState()
}

/**
 * 点一下展开或收起，读屏念「展开 / 收起」加当前步骤。收起时接在胶囊带阴影边距的外层上（胶囊只有 36dp 高，连同上下透明的边距一起算才够 48dp 的点按区域）， 展开后接在标题行上。
 */
private fun capsuleToggle(
    expanded: Boolean,
    step: String,
    source: MutableInteractionSource,
    onToggle: () -> Unit,
): Modifier =
    Modifier.clickable(source, indication = null, onClick = onToggle).semantics {
        contentDescription =
            if (expanded) Strings.overlayCapsuleCollapse(step)
            else Strings.overlayCapsuleExpand(step)
    }

/** 按展开进度纵向裁切并淡入淡出（底边对齐，与 [FoldEnter]/[FoldExit] 一致），不受外框宽度逐帧变化干扰。 */
private fun Modifier.capsuleFoldReveal(
    expansion: () -> Float,
    alpha: () -> Float,
): Modifier =
    clipToBounds()
        .layout { measurable, constraints ->
            val placeable = measurable.measure(constraints)
            val height = (placeable.height * expansion()).roundToInt().coerceAtLeast(0)
            layout(placeable.width, height) {
                placeable.placeRelative(0, height - placeable.height)
            }
        }
        .graphicsLayer { this.alpha = alpha() }

/**
 * 胶囊本身：浮层面板的底色、阴影和描边，宽度和圆角跟着展开变；收起时点按整个下沉，让路时上移收小淡出。胶囊在窗口里水平居中，左右留一样宽的阴影边距（窗口本身在屏幕上居中，见
 * [CapsuleLayout]）。收起时 [toggle] 接在含阴影边距的外层上。
 */
@Composable
private fun CapsuleCard(
    motion: CapsuleMotion,
    expanded: Boolean,
    headerSource: MutableInteractionSource,
    toggle: Modifier,
    controls: CapsuleControls,
    content: @Composable ColumnScope.() -> Unit,
) {
    // 宽度在测量阶段读，宽度动画途中只重新测量、不重组
    val sized =
        Modifier.padding(horizontal = CapsuleLayout.SIDE_MARGIN_DP.dp, vertical = 6.dp).layout {
            measurable,
            constraints ->
            val width = motion.width.roundToPx().coerceAtLeast(0)
            val placeable = measurable.measure(constraints.constrain(Constraints.fixedWidth(width)))
            layout(placeable.width, placeable.height) { placeable.placeRelative(0, 0) }
        }
    Box(
        modifier =
            Modifier.fillMaxWidth()
                // 量内容本来的高度（不受窗口高度限制），窗口档位放不下时由窗口那边撑大
                .wrapContentHeight(align = Alignment.Top, unbounded = true)
                .onSizeChanged { controls.reportContentHeight(it.height) },
        contentAlignment = Alignment.TopCenter,
    ) {
        Column(
            modifier =
                // 收起时点按胶囊，整个胶囊轻轻下沉（下沉只作用在胶囊本身，幅度按胶囊的尺寸算）；展开后点标题行只是收起
                (if (expanded) sized
                    else toggle.then(sized).indication(headerSource, CapsulePressFeedback))
                    .graphicsLayer {
                        // 展开、收起途中轻轻回弹，到头保持原尺寸；让路时上移收小淡出
                        val expansion = motion.expansion
                        val clearance = motion.clearance
                        val press = 1f - 0.03f * (1f - expansion) * expansion * 4f
                        val shrink = 1f - 0.08f * clearance
                        scaleX = press * shrink
                        scaleY = press * shrink
                        translationY = -12.dp.toPx() * clearance
                        alpha = 1f - clearance
                        transformOrigin = TransformOrigin(0.5f, 0f)
                    }
                    .floatSurface(motion.shape, elevation = 12.dp),
            content = content,
        )
    }
}

/**
 * 标题行：阶段指示、当前步骤和思考尾句；右侧同一个位置，收起时是微缩画面，展开时换成对话标题。展开时 [toggle] 接在这一行上，点它收起。排版时顺带量出收起时胶囊要多宽，写进
 * [collapsedWidth]。
 */
@Composable
private fun CapsuleHeader(
    focus: OverlayFocus,
    step: String,
    expanded: Boolean,
    hasScreen: Boolean,
    lensScreen: VirtualScreen?,
    touch: State<TouchMark?>,
    accent: State<Color>,
    toggle: Modifier,
    collapsedWidth: MutableState<Dp?>,
    controls: CapsuleControls,
) {
    val phase = focus.phase
    val lensShown = hasScreen && !expanded
    val end =
        when {
            lensShown -> HeaderEndLens
            // 对话标题胶囊离右上角的距离和上下一样，和胶囊外框的圆角同心
            expanded && focus.inZeta -> HeaderPadV
            else -> HeaderEnd
        }
    // 行里字以外的东西（两头留白、状态记号、微缩画面）一共多宽，按像素加：和 Row 摆放时取整的方式一样
    val density = LocalDensity.current
    val chrome =
        remember(hasScreen, density) {
            with(density) {
                HeaderStart.roundToPx() +
                    StatusMarkSize.Compact.diameter.roundToPx() +
                    MarkGap.roundToPx() +
                    if (hasScreen) {
                        LensGap.roundToPx() + MicroLensWidth.roundToPx() + HeaderEndLens.roundToPx()
                    } else {
                        HeaderEnd.roundToPx()
                    }
            }
        }
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .then(if (expanded) toggle else Modifier)
                .heightIn(min = CollapsedMinHeight)
                .padding(start = HeaderStart, end = end, top = HeaderPadV, bottom = HeaderPadV),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        StatusMark(phaseMark(phase), StatusMarkSize.Compact)
        Spacer(Modifier.width(MarkGap))
        Column(
            Modifier.weight(1f).layout { measurable, constraints ->
                // 两行字不受限时有多宽，加上行里别的东西，就是收起时胶囊要的宽（到上限为止，再长的省略）。
                // 都是整像素，字刚好放得下，不会差一像素被省略
                val text = measurable.maxIntrinsicWidth(constraints.maxHeight)
                val width =
                    CapsuleLayout.capsuleWidth(false, hasScreen, (chrome + text).toDp().value).dp
                if (collapsedWidth.value != width) collapsedWidth.value = width
                val placeable = measurable.measure(constraints)
                layout(placeable.width, placeable.height) { placeable.place(0, 0) }
            },
        ) {
            StepText(step)
            ThoughtLine(focus.thought)
        }
        // 右侧同一个位置：收起时是微缩画面，展开时换成对话标题
        Box(contentAlignment = Alignment.CenterEnd) {
            // 在 Row 里面的 Box 中，要用不带作用域的那个版本
            androidx.compose.animation.AnimatedVisibility(
                visible = lensShown,
                enter = fadeIn(tween(180)),
                exit = fadeOut(tween(120)),
            ) {
                lensScreen?.let { lens ->
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Spacer(Modifier.width(LensGap))
                        MicroLens(lens, touch.value, accent.value)
                    }
                }
            }
            // 外部客户端不在 Zeta 里，没有可打开的对话
            androidx.compose.animation.AnimatedVisibility(
                visible = expanded && focus.inZeta,
                enter = fadeIn(tween(180, delayMillis = 60)),
                exit = fadeOut(tween(90)),
            ) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Spacer(Modifier.width(8.dp))
                    TitlePill(focus.title, onClick = controls::openInZeta)
                }
            }
        }
    }
}

/** 当前步骤，换步骤时新的从下面滑上来。 */
@Composable
private fun StepText(step: String) {
    AnimatedContent(
        targetState = step,
        transitionSpec = {
            (slideInVertically(tween(220)) { it / 2 } + fadeIn(tween(220))) togetherWith
                (slideOutVertically(tween(180)) { -it / 2 } + fadeOut(tween(160))) using
                SizeTransform(clip = true) { _, _ -> snap() }
        },
        label = "capsule_step",
    ) { text ->
        Text(
            text = text,
            color = MiuixTheme.colorScheme.onBackground,
            style = MiuixTheme.textStyles.footnote1,
            fontWeight = FontWeight.Medium,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

/** 展开后的控制区：后台屏幕在用时是展开画面（输入补充时让开），下面是补充输入框或补充、暂停·继续、停止。 */
@Composable
private fun CapsulePanel(
    state: CapsuleState,
    focus: OverlayFocus,
    motion: CapsuleMotion,
    touch: State<TouchMark?>,
    accent: State<Color>,
    supplement: MutableState<String>,
    controls: CapsuleControls,
    onCancelInput: () -> Unit,
    onSendInput: (String) -> Unit,
) {
    val screen = focus.screen
    Column(
        modifier =
            Modifier.padding(
                    start = CapsuleLayout.CONTROLS_PADDING_DP.dp,
                    end = CapsuleLayout.CONTROLS_PADDING_DP.dp,
                    bottom = 10.dp,
                )
                .graphicsLayer {
                    translationY = (1f - motion.expansion) * -6.dp.toPx()
                },
    ) {
        if (screen != null && !state.inputMode) {
            AgentDisplayStage(
                focus = focus,
                screen = screen,
                canvas = state.stageCanvas,
                touch = touch.value,
                accent = accent.value,
                onTakeOver = controls::takeOver,
                onFullscreen = controls::fullscreen,
            )
            Spacer(Modifier.height(10.dp))
        }
        if (state.inputMode) {
            SupplementInput(
                value = supplement.value,
                onValueChange = { supplement.value = it },
                onCancel = onCancelInput,
                onSend = {
                    val text = supplement.value.trim()
                    if (text.isNotEmpty()) onSendInput(text)
                },
            )
        } else {
            ActionRow(focus, focus.phase, onSupplement = { controls.setInputMode(true) })
        }
    }
}

@Composable
private fun ActionRow(focus: OverlayFocus, phase: OverlayPhase, onSupplement: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    Row(
        Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterHorizontally),
    ) {
        // 外部客户端没有一轮对话可补充
        if (focus.inZeta)
            CapsuleAction(
                MiuixSymbolIcons.Edit,
                Strings.overlaySupplement(),
                colors.onBackground,
                onSupplement,
            )
        when (phase) {
            OverlayPhase.RUNNING ->
                CapsuleAction(MiuixSymbolIcons.Pause, Strings.overlayPause(), colors.onBackground) {
                    focus.pause()
                }
            // 点了暂停的就继续；接管着的交还给 Claude
            OverlayPhase.PAUSED ->
                CapsuleAction(MiuixSymbolIcons.Play, Strings.overlayResume(), colors.primary) {
                    focus.resume()
                }
            OverlayPhase.CONTROLLING ->
                CapsuleAction(MiuixSymbolIcons.Play, Strings.overlayHandBack(), colors.primary) {
                    focus.resumeAuto()
                }
            OverlayPhase.FINISHED -> Unit
        }
        CapsuleAction(ZetaIcons.Stop, Strings.overlayStop(), colors.error) { focus.stop() }
    }
}

/**
 * 思考尾句：单行，从左边裁掉旧内容，最新的字始终看得见。流式增量只换文字不做逐字动画。 没有尾句时这一行不占位，标题和两侧的状态记号、对话标题按一行垂直居中；
 * 尾句出现、消失时这一行展开、收起并淡入淡出。
 */
@Composable
private fun ColumnScope.ThoughtLine(thought: String) {
    val shown = thought.isNotBlank()
    // 收起的过程中还显示最后一句
    var last by remember { mutableStateOf("") }
    if (shown) last = thought
    AnimatedVisibility(
        visible = shown,
        enter = FoldEnter,
        exit = FoldExit,
    ) {
        Text(
            text = last,
            color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
            fontSize = 11.sp,
            lineHeight = 14.sp,
            maxLines = 1,
            overflow = TextOverflow.StartEllipsis,
            modifier = Modifier.padding(top = 1.dp),
        )
    }
}

/**
 * 展开时右上角的对话标题：Zeta 可以同时开好几个对话，点它回到 Zeta 的这个对话。用共用的小胶囊；要在字后面放一个「›」表示点了会跳过去，只有 [LabelPill]
 * 带尾部内容，[ActionPill] 没有。
 */
@Composable
private fun TitlePill(title: String, onClick: () -> Unit) {
    LabelPill(
        text = title.ifBlank { Strings.overlayNewConversation() },
        modifier = Modifier.widthIn(max = TitlePillMaxWidth),
        onClick = onClick,
        onClickLabel = Strings.overlayOpenInZeta(),
        trailing = { RowArrow(leadingGap = false) },
    )
}

/** 胶囊上的操作键：常驻浅底，胶囊浮在别的应用上面，靠底色认出这是按钮。 */
@Composable
private fun CapsuleAction(icon: ImageVector, label: String, tint: Color, onClick: () -> Unit) {
    FlatIconButton(
        icon,
        label,
        IconButtonSize.Medium,
        backgroundColor = MiuixTheme.colorScheme.secondaryVariant,
        tint = tint,
        onClick = onClick,
    )
}

/** 补充输入：窗口这时已可获焦点。系统返回键（targetSdk 37 走 OnBackInvokedCallback）和窗口失去焦点（点到了别的应用）都算取消。 */
@Composable
private fun SupplementInput(
    value: String,
    onValueChange: (String) -> Unit,
    onCancel: () -> Unit,
    onSend: () -> Unit,
) {
    val focusRequester = remember { FocusRequester() }
    val keyboard = LocalSoftwareKeyboardController.current
    val cancel by rememberUpdatedState(onCancel)

    LaunchedEffect(Unit) {
        // 等窗口变成可获焦点再要焦点、弹输入法
        delay(180)
        focusRequester.requestFocus()
        keyboard?.show()
    }
    OverlayBackHandler { cancel() }
    val windowInfo = LocalWindowInfo.current
    LaunchedEffect(windowInfo) {
        var focused = false
        snapshotFlow { windowInfo.isWindowFocused }
            .collect { now ->
                if (now) focused = true else if (focused) cancel()
            }
    }

    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        TextField(
            value = value,
            onValueChange = onValueChange,
            modifier = Modifier.fillMaxWidth().focusRequester(focusRequester),
            label = Strings.overlaySupplementHint(),
            compact = true,
            showClearButton = true,
            maxLines = 4,
        )
        ButtonBar(
            ButtonBarAction(Strings.commonCancel(), onClick = onCancel),
            ButtonBarAction(
                Strings.overlaySend(),
                enabled = value.isNotBlank(),
                role = ButtonRole.Primary,
                onClick = onSend,
            ),
        )
    }
}

/** 订阅前就发生的触摸不补放。 */
private const val StaleTouchMs = 1_500L

/** 收起时和只有按钮的展开卡片的圆角：收起时不到 45dp 高，等于整圆头。 */
private val CapsuleCorner = 22.dp
private val StageOuterCorner = 28.dp
private val TitlePillMaxWidth = 128.dp

// 标题行（照 HyperOS 超级岛收起时的比例）：一行字时 36dp 高，状态记号的圆心正好在左边半圆的圆心上；两行字时 45dp
private val CollapsedMinHeight = 36.dp
private val HeaderPadV = 6.dp
private val HeaderStart = 12.dp
private val HeaderEnd = 14.dp
private val HeaderEndLens = 10.dp
private val MarkGap = 8.dp
private val LensGap = 8.dp

/** 收起的胶囊被点按时下沉的幅度：面积大，比小按钮（SinkFeedback 默认 0.94）沉得少。 */
private val CapsulePressFeedback = SinkFeedback(sinkAmount = 0.97f)
