package com.dzshzx.zeta.ui.overlay

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.SizeTransform
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.animation.core.VectorConverter
import androidx.compose.animation.core.VisibilityThreshold
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.snap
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
import androidx.compose.foundation.layout.PaddingValues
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
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.SideEffect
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
import androidx.compose.ui.BiasAlignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.RoundRect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.Outline
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.boundsInRoot
import androidx.compose.ui.layout.layout
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.constrain
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.lerp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.util.lerp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.dzshzx.zeta.core.NeedsUserQuickResume
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.OverlayFocus
import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.phone.TouchMark
import com.dzshzx.zeta.phone.VirtualScreen
import com.dzshzx.zeta.ui.components.FloatingOverlayEnter
import com.dzshzx.zeta.ui.components.FloatingOverlayExit
import com.dzshzx.zeta.ui.components.FloatingOverlayVisibility
import com.dzshzx.zeta.ui.components.FoldEnter
import com.dzshzx.zeta.ui.components.FoldExit
import com.dzshzx.zeta.ui.components.FrameRate
import com.dzshzx.zeta.ui.components.LiveFrames
import com.dzshzx.zeta.ui.components.StatusMark
import com.dzshzx.zeta.ui.components.StatusMarkSize
import com.dzshzx.zeta.ui.components.ZetaElevation
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.LabelPill
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.RowArrow
import com.dzshzx.zeta.ui.components.miuix.TextField
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.floatSurface
import com.dzshzx.zeta.ui.components.miuix.swallowAll
import com.dzshzx.zeta.ui.components.rememberPredictiveBackProgress
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.components.scaledDelay
import com.dzshzx.zeta.ui.components.tonalFill
import kotlin.math.roundToInt
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme
import top.yukonga.miuix.kmp.utils.SinkFeedback

private enum class HeaderTrailing {
    None,
    Lens,
    TitlePill,
}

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
    var leaveDispatched by remember(focus) { mutableStateOf(false) }

    fun leaveInput(
        clearDraft: Boolean = true,
        explicit: Boolean = clearDraft,
        then: () -> Unit = {},
    ) {
        if (leavingInput) {
            if (!explicit || leaveDispatched) return
            leaveDispatched = true
            if (clearDraft) supplementText = ""
            then()
            return
        }
        leavingInput = true
        leaveDispatched = explicit
        if (clearDraft) supplementText = ""
        focusManager.clearFocus(force = true)
        keyboard?.hide()
        then()
        scope.launch {
            try {
                // 等待系统 InputMethodManager IPC 启动收键盘后再恢复 FLAG_NOT_FOCUSABLE（非 Compose
                // 动效时长，不随动画倍速归零）。
                delay(80)
            } finally {
                controls.setInputMode(false)
                leavingInput = false
                leaveDispatched = false
            }
        }
    }
    LaunchedEffect(expanded, state.inputMode) {
        if (!expanded && state.inputMode) leaveInput(clearDraft = false, explicit = false)
    }
    val configuration = LocalConfiguration.current
    LaunchedEffect(
        configuration.orientation,
        configuration.screenWidthDp,
        configuration.screenHeightDp,
    ) {
        controls.onScreenChanged()
    }

    val touches = rememberActiveTouchFeed(focus)
    val latestTouch = remember(touches) { derivedStateOf { touches.latest } }

    val visibility = remember { MutableTransitionState(false) }
    val target = state.shown && !state.materializing
    LaunchedEffect(target) { visibility.targetState = target }
    LaunchedEffect(visibility) {
        snapshotFlow { visibility.isIdle && !visibility.currentState }
            .collect { hidden -> if (hidden) controls.onExitSettled() }
    }

    val step = focus.step.ifBlank { phaseLabel(phase) }
    val collapsedWidth = rememberCollapsedWidth(step, focus.thought, screen != null, expanded)
    val collapsedHeight = remember(focus) { mutableStateOf<Dp?>(null) }
    val morph =
        rememberMorphProgress(
            state = state,
            onMorphSettled = controls::onMorphSettled,
        )
    val motion =
        rememberCapsuleMotion(
            yielded = state.yielded,
            expanded = expanded,
            inputMode = state.inputMode,
            hasScreen = screen != null,
            collapsedWidth = collapsedWidth,
        )
    val latestOnCollapsedSettled by rememberUpdatedState(controls::onCollapsedSettled)
    val collapsedSettled by
        remember(state, motion) {
            derivedStateOf {
                state.windowExpanded && !state.expanded && motion.expansion <= 0.001f
            }
        }
    LaunchedEffect(collapsedSettled) {
        if (collapsedSettled) latestOnCollapsedSettled()
    }
    val accent =
        animateColorAsState(
            phaseAccent(phase),
            ZetaMotion.effectsStandard(),
            label = "capsule_accent",
        )

    val verticalBleedPx = with(LocalDensity.current) { (CapsuleVerticalBleed * 2).roundToPx() }
    // 在顶部时从屏幕上沿滑进滑出；挪到别处或贴边后原地淡入淡出
    val atTop = state.spot.y == 0f && !state.spot.docked
    // 从 EdgePeek 展开再收起时保持 CapsuleCard 直到折叠动画结束，避免宽窗口第 0 帧突变回光刃耳标
    val showEdgePeek by
        remember(state, motion) {
            derivedStateOf { state.isEdgePeek && !state.dragging && motion.expansion <= 0.001f }
        }
    FloatingOverlayVisibility(
        visibleState = visibility,
        enter =
            if (!atTop) FloatingOverlayEnter
            else
                slideInVertically(ZetaMotion.spatialSnappy(IntOffset.VisibilityThreshold)) {
                    -(it - verticalBleedPx).coerceAtLeast(0)
                } + fadeIn(ZetaMotion.effectsFast()),
        exit =
            if (!atTop) FloatingOverlayExit
            else
                slideOutVertically(ZetaMotion.spatialSnappy(IntOffset.VisibilityThreshold)) {
                    -(it - verticalBleedPx).coerceAtLeast(0)
                } + fadeOut(ZetaMotion.effectsFast()),
        shadowBleed =
            if (showEdgePeek) PaddingValues(0.dp)
            else PaddingValues(horizontal = 4.dp, vertical = CapsuleVerticalBleed),
        label = "status-capsule",
    ) {
        val headerSource = remember { MutableInteractionSource() }
        if (showEdgePeek) {
            EdgePeekSlot(
                state = state,
                motion = motion,
                breathing = phase == OverlayPhase.RUNNING && !state.yielded,
                touch = latestTouch.value,
                accent = accent,
                source = headerSource,
                controls = controls,
            )
        } else {
            val toggle =
                capsuleToggle(
                    expanded = expanded,
                    step = step,
                    source = headerSource,
                    onToggle = controls::toggle,
                )
            CapsuleCard(
                state = state,
                focus = focus,
                step = step,
                touches = touches,
                latestTouch = latestTouch,
                accent = accent,
                motion = motion,
                morph = morph,
                collapsedWidth = collapsedWidth,
                collapsedHeight = collapsedHeight,
                headerSource = headerSource,
                toggle = toggle,
                controls = controls,
                leavingInput = leavingInput,
                onCancelInput = { leaveInput(clearDraft = true, explicit = true) },
                onBlurInput = { leaveInput(clearDraft = false, explicit = false) },
                onSendInput = { text ->
                    leaveInput(clearDraft = true, explicit = true) { focus.supplement(text) }
                },
                supplement = supplement,
            )
        }
    }
}

@Composable
private fun EdgePeekSlot(
    state: CapsuleState,
    motion: CapsuleMotion,
    breathing: Boolean,
    touch: TouchMark?,
    accent: State<Color>,
    source: MutableInteractionSource,
    controls: CapsuleControls,
) {
    val onLeftEdge = state.spot.isLeftEdge
    val touchWidth = CapsuleLayout.edgePeekWindowWidth().dp
    val verticalBleed = CapsuleLayout.EDGE_PEEK_VERTICAL_BLEED_DP.dp
    Box(
        modifier =
            Modifier.padding(top = verticalBleed, bottom = verticalBleed).onSizeChanged {
                controls.reportContentSize(it.width, it.height)
            },
    ) {
        Box(
            modifier =
                Modifier.size(
                        width = touchWidth,
                        height = CapsuleLayout.EDGE_PEEK_HEIGHT_DP.dp,
                    )
                    .onGloballyPositioned { coords ->
                        val r = coords.boundsInRoot()
                        controls.reportEdgePeekRect(
                            r.left.roundToInt(),
                            r.top.roundToInt(),
                            r.right.roundToInt(),
                            r.bottom.roundToInt(),
                        )
                    }
                    .semantics { contentDescription = Strings.overlayEdgePeekLabel() }
                    .clickable(
                        source,
                        indication = null,
                        role = Role.Button,
                        onClick = controls::toggle,
                    )
                    .capsuleMoves(state, controls)
                    .then(rememberCapsuleDrag(controls)),
            contentAlignment = if (onLeftEdge) Alignment.CenterStart else Alignment.CenterEnd,
        ) {
            EdgePeekBlade(
                onLeftEdge = onLeftEdge,
                breathing = breathing,
                touch = touch,
                accent = accent,
                modifier =
                    Modifier.indication(source, CapsulePressFeedback).graphicsLayer {
                        val c = motion.clearance
                        translationX = (if (onLeftEdge) -12f else 12f).dp.toPx() * c
                        alpha = (1f - c).coerceIn(0f, 1f) * DockedAlpha
                        compositingStrategy = CompositingStrategy.ModulateAlpha
                    },
            )
        }
    }
}

@Composable
private fun rememberMorphProgress(
    state: CapsuleState,
    onMorphSettled: () -> Unit,
): State<Float> {
    val restTarget = if (!state.expanded && state.isSideMini) 1f else 0f
    val dragActive by remember(state) { derivedStateOf { !state.expanded && state.dragging } }
    val anim = remember { Animatable(state.dragMorph?.takeIf { dragActive } ?: restTarget) }
    val settled by rememberUpdatedState(onMorphSettled)
    LaunchedEffect(dragActive, restTarget) {
        if (dragActive) {
            snapshotFlow { state.dragMorph }
                .collect { value ->
                    if (value != null) anim.snapTo(value)
                }
        } else if (anim.value != restTarget) {
            anim.animateTo(restTarget, ZetaMotion.SpatialSnappy)
            settled()
        }
    }
    return anim.asState()
}

@Composable
private fun CapsulePanelFold(
    state: CapsuleState,
    focus: OverlayFocus,
    motion: CapsuleMotion,
    touches: ActiveTouchFeed,
    accent: State<Color>,
    supplement: MutableState<String>,
    controls: CapsuleControls,
    leavingInput: Boolean,
    onCancelInput: () -> Unit,
    onBlurInput: () -> Unit,
    onSendInput: (String) -> Unit,
) {
    val expanded = state.expanded
    val panelAlpha =
        animateFloatAsState(
            targetValue = if (expanded) 1f else 0f,
            animationSpec = ZetaMotion.EffectsFast,
            label = "capsule_panel_alpha",
        )
    val keepPanel by remember(motion) { derivedStateOf { motion.expansion > 0.001f } }
    if (!expanded && !keepPanel) return
    Box(
        modifier =
            Modifier.pointerInput(expanded) { if (!expanded) swallowAll() }
                .capsuleFoldReveal({ motion.expansion }, { panelAlpha.value }),
    ) {
        CapsulePanel(
            state = state,
            focus = focus,
            motion = motion,
            touches = touches,
            accent = accent,
            supplement = supplement,
            controls = controls,
            leavingInput = leavingInput,
            onCancelInput = onCancelInput,
            onBlurInput = onBlurInput,
            onSendInput = onSendInput,
        )
    }
}

private class CapsuleMotion(
    clearance: State<Float>,
    expansion: State<Float>,
    width: State<Dp>,
    corner: State<Dp>,
) {
    val clearance by clearance
    val expansion by expansion
    val width by width
    val corner by corner
}

@Composable
private fun rememberCapsuleMotion(
    yielded: Boolean,
    expanded: Boolean,
    inputMode: Boolean,
    hasScreen: Boolean,
    collapsedWidth: Dp?,
): CapsuleMotion {
    val clearance =
        animateFloatAsState(
            targetValue = if (yielded) 1f else 0f,
            animationSpec = ZetaMotion.SpatialSnappy,
            label = "capsule_clearance",
        )
    val expansion =
        animateFloatAsState(
            targetValue = if (expanded) 1f else 0f,
            animationSpec = ZetaMotion.SpatialSnappy,
            label = "capsule_expansion",
        )
    val width =
        rememberCapsuleWidth(
            target =
                if (expanded) CapsuleLayout.capsuleWidth(true, hasScreen, 0f).dp
                else collapsedWidth,
        )
    // 补充输入态隐藏画布，外框圆角收回 20dp（不残留画布态 24dp）
    val showStageCorner = expanded && hasScreen && !inputMode
    val corner =
        animateDpAsState(
            targetValue = if (showStageCorner) StageOuterCorner else CapsuleCorner,
            animationSpec = ZetaMotion.spatialSnappy(Dp.VisibilityThreshold),
            label = "capsule_corner",
        )
    return remember { CapsuleMotion(clearance, expansion, width, corner) }
}

@Composable
private fun rememberCapsuleWidth(target: Dp?): State<Dp> {
    val width = remember { Animatable(0.dp, Dp.VectorConverter) }
    LaunchedEffect(target) {
        if (target == null) return@LaunchedEffect
        if (width.value == 0.dp) width.snapTo(target)
        else width.animateTo(target, ZetaMotion.spatialSnappy(Dp.VisibilityThreshold))
    }
    return width.asState()
}

private fun capsuleToggle(
    expanded: Boolean,
    step: String,
    source: MutableInteractionSource,
    onToggle: () -> Unit,
): Modifier =
    Modifier.clickable(source, indication = null, role = Role.Button, onClick = onToggle)
        .semantics {
            contentDescription =
                if (expanded) Strings.overlayCapsuleCollapse(step)
                else Strings.overlayCapsuleExpand(step)
        }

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

@Composable
private fun CapsuleCard(
    state: CapsuleState,
    focus: OverlayFocus,
    step: String,
    touches: ActiveTouchFeed,
    latestTouch: State<TouchMark?>,
    accent: State<Color>,
    motion: CapsuleMotion,
    morph: State<Float>,
    collapsedWidth: Dp,
    collapsedHeight: MutableState<Dp?>,
    headerSource: MutableInteractionSource,
    toggle: Modifier,
    controls: CapsuleControls,
    leavingInput: Boolean,
    supplement: MutableState<String>,
    onCancelInput: () -> Unit,
    onBlurInput: () -> Unit,
    onSendInput: (String) -> Unit,
) {
    val expanded = state.expanded
    val screen = focus.screen
    val hasScreen = screen != null
    val density = LocalDensity.current
    val isMorphingCollapsed by
        remember(expanded, motion) {
            derivedStateOf { !expanded && motion.expansion <= 0.001f }
        }
    val isDragging by remember(state) { derivedStateOf { state.dragging } }
    val dimmed by
        remember(state, morph) {
            derivedStateOf { state.isSideMini || (state.dragging && morph.value > 0.6f) }
        }
    val rest by
        animateFloatAsState(
            targetValue = if (dimmed) DockedAlpha else 1f,
            animationSpec = ZetaMotion.effectsFast(),
            label = "capsule_docked",
        )
    val peekActive by remember(state) { derivedStateOf { state.dragging && state.dragPeek } }
    val peekHint by
        animateFloatAsState(
            targetValue = if (peekActive) 1f else 0f,
            animationSpec = ZetaMotion.effectsFast(),
            label = "capsule_peek_hint",
        )
    // 折叠态公共层只订阅一次缩略帧，供 MicroLens 与 SideMiniPipCard 共享，避免交叉溶解期间双订阅；
    // 展开或关屏时立即停止 LiveFrames 采集，仅保留最后一次非空静态快照供 HeaderTrailing.Lens 完成 80ms 淡出。
    val cachedFrame = remember(focus) { mutableStateOf<VirtualScreen.Frame?>(null) }
    val cachedAsleep = remember(focus) { mutableStateOf(false) }
    val cachedThumbnail =
        remember(cachedFrame, cachedAsleep) { ThumbnailFeed(cachedFrame, cachedAsleep) }
    val thumbnail: ThumbnailFeed? =
        if (screen != null && !expanded) {
            LiveFrames(screen, FrameRate.Thumbnail)
            val frame =
                screen.frames.collectAsStateWithLifecycle(minActiveState = Lifecycle.State.STARTED)
            val asleep =
                screen.asleep.collectAsStateWithLifecycle(minActiveState = Lifecycle.State.STARTED)
            remember(frame, asleep) { ThumbnailFeed(frame, asleep) }
                .also { feed ->
                    DisposableEffect(feed) {
                        onDispose {
                            val last = frame.value
                            if (last != null) {
                                cachedFrame.value = freezeFrame(last)
                                cachedAsleep.value = asleep.value
                            }
                        }
                    }
                }
        } else {
            null
        }
    val lensThumbnail = thumbnail ?: cachedThumbnail
    val onMeasureHome =
        remember(density, controls) {
            { wPx: Int, hPx: Int ->
                with(density) {
                    controls.reportHomePillSize(wPx.toDp().value, hPx.toDp().value)
                }
            }
        }
    // 拖动时居中于紧凑拖曳窗，确保流变缩窄/放大紧跟手指；稳态按 spot.x 对齐避免窗体变更时跳位。
    val align = if (isDragging) Alignment.TopCenter else BiasAlignment(state.spot.x * 2 - 1, -1f)
    val cachedHomeW =
        when {
            collapsedWidth > 0.dp -> collapsedWidth
            state.homePillWidthDp > 0f -> state.homePillWidthDp.dp
            else -> CapsuleLayout.COLLAPSED_MAX_WIDTH_DP.dp
        }
    val measuredH = collapsedHeight.value
    val cachedHomeH =
        when {
            measuredH != null && measuredH > 0.dp -> measuredH
            state.homePillHeightDp > 0f -> state.homePillHeightDp.dp
            else -> CollapsedMinHeight
        }
    val miniW = CapsuleLayout.dockedWidth(hasScreen).dp
    val miniH = CapsuleLayout.dockedHeight(hasScreen).dp
    val miniCorner = CapsuleLayout.dockedCorner(hasScreen).dp
    val shape =
        remember(isMorphingCollapsed, miniCorner, motion) {
            object : Shape {
                override fun createOutline(
                    size: Size,
                    layoutDirection: LayoutDirection,
                    density: Density,
                ): Outline {
                    val radius =
                        if (isMorphingCollapsed) lerp(CapsuleCorner, miniCorner, morph.value)
                        else motion.corner
                    val px =
                        with(density) { radius.toPx() }
                            .coerceIn(0f, minOf(size.width, size.height) / 2f)
                    return Outline.Rounded(RoundRect(Rect(Offset.Zero, size), CornerRadius(px, px)))
                }
            }
        }
    val sized =
        Modifier.padding(
                horizontal = CapsuleLayout.SIDE_MARGIN_DP.dp,
                vertical = CapsuleLayout.CARD_TOUCH_PAD_V_DP.dp,
            )
            .layout { measurable, constraints ->
                val widthDp =
                    if (isMorphingCollapsed) {
                        val m = morph.value
                        if (m <= 0.001f) motion.width else lerp(cachedHomeW, miniW, m)
                    } else {
                        motion.width
                    }
                val width = widthDp.roundToPx().coerceAtLeast(0)
                val placeable =
                    measurable.measure(constraints.constrain(Constraints.fixedWidth(width)))
                layout(placeable.width, placeable.height) { placeable.placeRelative(0, 0) }
            }
    Box(
        modifier =
            Modifier.fillMaxWidth().wrapContentHeight(align = Alignment.Top, unbounded = true),
        contentAlignment = align,
    ) {
        Column(
            modifier =
                Modifier.onSizeChanged { controls.reportContentSize(it.width, it.height) }
                    .then(
                        // 折叠动画期间（!isMorphingCollapsed）保持 toggle 挂在 CapsuleHeader 上，
                        // 避免 CapsulePanelFold 高度缩至 <48dp 时经 minimumTouchTargetSize 向上扩张吞掉标题点击。
                        if (!isMorphingCollapsed) sized
                        else
                            toggle
                                .capsuleMoves(state, controls)
                                .then(rememberCapsuleDrag(controls))
                                .then(sized)
                                .indication(headerSource, CapsulePressFeedback),
                    )
                    .graphicsLayer {
                        val expansion = motion.expansion
                        val clearance = motion.clearance
                        val press = 1f - 0.03f * (1f - expansion) * expansion * 4f
                        val shrink = 1f - 0.08f * clearance
                        val peekScale = 1f - 0.06f * peekHint
                        scaleX = press * shrink * peekScale
                        scaleY = press * shrink * peekScale
                        translationX =
                            (if (state.dragEdgeSide < 0.5f) -8f else 8f).dp.toPx() * peekHint
                        translationY = -12.dp.toPx() * clearance
                        alpha = (1f - clearance).coerceIn(0f, 1f) * rest * lerp(1f, 0.78f, peekHint)
                        // 半透明时不另开一层画：那样投影会被齐着胶囊的边切掉
                        compositingStrategy = CompositingStrategy.ModulateAlpha
                        transformOrigin = TransformOrigin(0.5f, 0f)
                    }
                    .floatSurface(shape, elevation = ZetaElevation.Menu),
        ) {
            if (isMorphingCollapsed) {
                MorphingCollapsedSurface(
                    focus = focus,
                    step = step,
                    hasScreen = hasScreen,
                    thumbnail = thumbnail,
                    lensThumbnail = lensThumbnail,
                    touch = latestTouch,
                    accent = accent,
                    morph = morph,
                    nominalPillWidth = cachedHomeW,
                    nominalPillHeight = cachedHomeH,
                    miniWidth = miniW,
                    miniHeight = miniH,
                    collapsedHeight = collapsedHeight,
                    controls = controls,
                    onMeasureHome = onMeasureHome,
                )
            } else {
                CapsuleHeader(
                    focus = focus,
                    step = step,
                    expanded = expanded,
                    hasScreen = hasScreen,
                    thumbnail = lensThumbnail,
                    touch = latestTouch,
                    accent = accent,
                    collapsedHeight = collapsedHeight,
                    controls = controls,
                    onMeasureHome = onMeasureHome,
                    toggle = toggle.then(rememberCapsuleDrag(controls)),
                )
            }
            CapsulePanelFold(
                state = state,
                focus = focus,
                motion = motion,
                touches = touches,
                accent = accent,
                supplement = supplement,
                controls = controls,
                leavingInput = leavingInput,
                onCancelInput = onCancelInput,
                onBlurInput = onBlurInput,
                onSendInput = onSendInput,
            )
        }
    }
}

private fun pillAlphaOf(morph: Float): Float = (1f - morph / 0.55f).coerceIn(0f, 1f)

private fun miniAlphaOf(morph: Float): Float = ((morph - 0.30f) / 0.70f).coerceIn(0f, 1f)

/** 折叠态流变容器（顶中胶囊 ↔ 侧边磁吸挂件）： 胶囊文字始终按标称宽度测量并在外框裁切内交叉溶解，彻底消除拖动与收拢时文字被压扁闪出「正…」。 */
@Composable
private fun MorphingCollapsedSurface(
    focus: OverlayFocus,
    step: String,
    hasScreen: Boolean,
    thumbnail: ThumbnailFeed?,
    lensThumbnail: ThumbnailFeed,
    touch: State<TouchMark?>,
    accent: State<Color>,
    morph: State<Float>,
    nominalPillWidth: Dp,
    nominalPillHeight: Dp,
    miniWidth: Dp,
    miniHeight: Dp,
    collapsedHeight: MutableState<Dp?>,
    controls: CapsuleControls,
    onMeasureHome: (Int, Int) -> Unit,
) {
    val showPill by remember(morph) { derivedStateOf { pillAlphaOf(morph.value) > 0.01f } }
    val showMini by remember(morph) { derivedStateOf { miniAlphaOf(morph.value) > 0.01f } }
    Box(
        modifier =
            Modifier.clipToBounds().layout { measurable, constraints ->
                val m = morph.value
                val targetWidth = lerp(nominalPillWidth, miniWidth, m)
                val targetHeight = lerp(nominalPillHeight, miniHeight, m)
                val w = targetWidth.roundToPx().coerceIn(0, constraints.maxWidth)
                val h =
                    if (m <= 0.001f && collapsedHeight.value == null) {
                        constraints.minHeight
                    } else {
                        targetHeight.roundToPx().coerceAtLeast(0)
                    }
                val placeable =
                    measurable.measure(
                        Constraints(
                            minWidth = w,
                            maxWidth = w,
                            minHeight = h,
                            maxHeight = constraints.maxHeight.coerceAtLeast(h),
                        ),
                    )
                layout(placeable.width, placeable.height) { placeable.placeRelative(0, 0) }
            },
        contentAlignment = Alignment.Center,
    ) {
        if (showPill) {
            Box(
                modifier =
                    Modifier.layout { measurable, constraints ->
                            val m = morph.value
                            val fixedW =
                                if (m <= 0.001f) constraints.maxWidth
                                else nominalPillWidth.roundToPx().coerceAtLeast(1)
                            val placeable =
                                measurable.measure(
                                    Constraints(
                                        minWidth = fixedW,
                                        maxWidth = fixedW,
                                        minHeight = 0,
                                        maxHeight = Constraints.Infinity,
                                    ),
                                )
                            val layoutW = if (m <= 0.001f) placeable.width else constraints.maxWidth
                            val layoutH =
                                if (m <= 0.001f) placeable.height else constraints.minHeight
                            layout(layoutW, layoutH) {
                                placeable.place(
                                    (layoutW - placeable.width) / 2,
                                    (layoutH - placeable.height) / 2,
                                )
                            }
                        }
                        .graphicsLayer { alpha = pillAlphaOf(morph.value) },
            ) {
                CapsuleHeader(
                    focus = focus,
                    step = step,
                    expanded = false,
                    hasScreen = hasScreen,
                    thumbnail = lensThumbnail,
                    touch = touch,
                    accent = accent,
                    collapsedHeight = collapsedHeight,
                    controls = controls,
                    onMeasureHome = onMeasureHome,
                )
            }
        }
        if (showMini) {
            SideMiniContent(
                phase = focus.phase,
                thumbnail = thumbnail,
                touch = touch.value,
                accent = accent,
                onBoundsChanged = controls::reportSideMiniRect,
                modifier =
                    Modifier.graphicsLayer {
                        val miniAlpha = miniAlphaOf(morph.value)
                        val scale = lerp(0.84f, 1f, miniAlpha)
                        alpha = miniAlpha
                        scaleX = scale
                        scaleY = scale
                    },
            )
        }
    }
}

private class CachedDp(var value: Dp)

@Composable
private fun rememberCollapsedWidth(
    step: String,
    thought: String,
    hasScreen: Boolean,
    expanded: Boolean,
): Dp {
    val measurer = rememberTextMeasurer()
    val density = LocalDensity.current
    val baseStepStyle = MiuixTheme.textStyles.footnote1
    val baseThoughtStyle = MiuixTheme.textStyles.main
    val stepStyle =
        remember(baseStepStyle) { baseStepStyle.copy(fontWeight = ZetaFontWeight.Label) }
    val thoughtStyle =
        remember(baseThoughtStyle) { baseThoughtStyle.copy(fontSize = 11.sp, lineHeight = 14.sp) }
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
    val cached = remember(hasScreen, density) { CachedDp(CapsuleLayout.COLLAPSED_MAX_WIDTH_DP.dp) }
    if (expanded) return cached.value
    val measured =
        remember(step, thought, hasScreen, density, stepStyle, thoughtStyle, measurer, chrome) {
            with(density) {
                val maxWidthPx = CapsuleLayout.COLLAPSED_MAX_WIDTH_DP.dp.roundToPx()
                val maxTextPx = (maxWidthPx - chrome - 1).coerceAtLeast(0)
                val textConstraints = Constraints(maxWidth = maxTextPx)
                val stepResult =
                    measurer.measure(
                        text = step,
                        style = stepStyle,
                        overflow = TextOverflow.Ellipsis,
                        softWrap = false,
                        maxLines = 1,
                        constraints = textConstraints,
                    )
                if (stepResult.didOverflowWidth || stepResult.size.width >= maxTextPx) {
                    return@with CapsuleLayout.COLLAPSED_MAX_WIDTH_DP.dp
                }
                val thoughtPx =
                    if (thought.isNotBlank()) {
                        val thoughtResult =
                            measurer.measure(
                                text = thought,
                                style = thoughtStyle,
                                overflow = TextOverflow.Ellipsis,
                                softWrap = false,
                                maxLines = 1,
                                constraints = textConstraints,
                            )
                        if (
                            thoughtResult.didOverflowWidth || thoughtResult.size.width >= maxTextPx
                        ) {
                            return@with CapsuleLayout.COLLAPSED_MAX_WIDTH_DP.dp
                        }
                        thoughtResult.size.width
                    } else {
                        0
                    }
                val totalDp = (chrome + maxOf(stepResult.size.width, thoughtPx) + 1).toDp().value
                CapsuleLayout.capsuleWidth(false, hasScreen, totalDp).dp
            }
        }
    SideEffect { cached.value = measured }
    return measured
}

@Composable
private fun CapsuleHeader(
    focus: OverlayFocus,
    step: String,
    expanded: Boolean,
    hasScreen: Boolean,
    thumbnail: ThumbnailFeed?,
    touch: State<TouchMark?>,
    accent: State<Color>,
    collapsedHeight: MutableState<Dp?>,
    controls: CapsuleControls,
    onMeasureHome: (Int, Int) -> Unit,
    toggle: Modifier = Modifier,
) {
    val phase = focus.phase
    val lensShown = hasScreen && !expanded
    val targetEnd =
        when {
            lensShown -> HeaderEndLens
            expanded -> CapsuleLayout.CONTROLS_PADDING_DP.dp
            else -> HeaderEnd
        }
    val end by
        animateDpAsState(
            targetEnd,
            ZetaMotion.spatialSnappy(Dp.VisibilityThreshold),
            label = "capsule_header_end",
        )
    val start by
        animateDpAsState(
            if (expanded) CapsuleLayout.CONTROLS_PADDING_DP.dp else HeaderStart,
            ZetaMotion.spatialSnappy(Dp.VisibilityThreshold),
            label = "capsule_header_start",
        )
    val density = LocalDensity.current
    val trailing =
        when {
            expanded && focus.inZeta -> HeaderTrailing.TitlePill
            lensShown -> HeaderTrailing.Lens
            else -> HeaderTrailing.None
        }
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .then(toggle)
                .onSizeChanged { size ->
                    if (!expanded) {
                        val hDp = with(density) { size.height.toDp() }
                        if (hDp >= CollapsedMinHeight && collapsedHeight.value != hDp) {
                            collapsedHeight.value = hDp
                        }
                        if (size.width > 0 && size.height > 0) {
                            onMeasureHome(size.width, size.height)
                        }
                    }
                }
                .heightIn(min = CollapsedMinHeight)
                .padding(start = start, end = end, top = HeaderPadV, bottom = HeaderPadV),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        StatusMark(phaseMark(phase), StatusMarkSize.Compact)
        Spacer(Modifier.width(MarkGap))
        Column(Modifier.weight(1f).clipToBounds()) {
            StepText(step)
            ThoughtLine(focus.thought)
        }
        // 用 AnimatedContent 串行淡出再淡入，彻底消除 MicroLens 与 TitlePill 切换时的重叠叠影
        AnimatedContent(
            targetState = trailing,
            transitionSpec = {
                fadeIn(ZetaMotion.effectsTweenFast(delayMillis = 80)) togetherWith
                    fadeOut(ZetaMotion.effectsFast()) using
                    SizeTransform(clip = false) { _, _ ->
                        ZetaMotion.spatialSnappy(IntSize.VisibilityThreshold)
                    }
            },
            label = "capsule_header_trailing",
        ) { slot ->
            when (slot) {
                HeaderTrailing.Lens ->
                    if (thumbnail != null) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Spacer(Modifier.width(LensGap))
                            MicroLens(
                                thumbnail = thumbnail,
                                touch = touch.value,
                                accent = accent,
                                onHandoff = controls::fullscreen,
                            )
                        }
                    }
                HeaderTrailing.TitlePill ->
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Spacer(Modifier.width(8.dp))
                        TitlePill(focus.title, onClick = controls::openInZeta)
                    }
                HeaderTrailing.None -> Unit
            }
        }
    }
}

@Composable
private fun StepText(step: String) {
    AnimatedContent(
        targetState = step,
        transitionSpec = {
            (slideInVertically(ZetaMotion.spatialSnappy(IntOffset.VisibilityThreshold)) { it / 2 } +
                fadeIn(ZetaMotion.effectsStandard())) togetherWith
                (slideOutVertically(ZetaMotion.spatialSnappy(IntOffset.VisibilityThreshold)) {
                    -it / 2
                } + fadeOut(ZetaMotion.effectsFast())) using
                SizeTransform(clip = true) { _, _ -> snap() }
        },
        label = "capsule_step",
    ) { text ->
        Text(
            text = text,
            modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
            color = MiuixTheme.colorScheme.onBackground,
            style = MiuixTheme.textStyles.footnote1,
            fontWeight = ZetaFontWeight.Label,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun CapsulePanel(
    state: CapsuleState,
    focus: OverlayFocus,
    motion: CapsuleMotion,
    touches: ActiveTouchFeed,
    accent: State<Color>,
    supplement: MutableState<String>,
    controls: CapsuleControls,
    leavingInput: Boolean,
    onCancelInput: () -> Unit,
    onBlurInput: () -> Unit,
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
                touches = touches,
                accent = accent,
                onTakeOver = controls::takeOver,
                onFullscreen = controls::fullscreen,
            )
            Spacer(Modifier.height(10.dp))
        }
        if (state.inputMode) {
            SupplementInput(
                value = supplement.value,
                leavingInput = leavingInput,
                onValueChange = { supplement.value = it },
                onCancel = onCancelInput,
                onBlur = onBlurInput,
                onSend = {
                    val text = supplement.value.trim()
                    if (text.isNotEmpty()) onSendInput(text)
                },
            )
        } else {
            val resumeFocus = (focus as? NeedsUserQuickResume)?.takeIf { it.needsUserResume }
            if (resumeFocus != null) {
                ButtonBar(
                    ButtonBarAction(
                        Strings.overlayNeedsUserContinue(),
                        role = ButtonRole.Primary,
                        onClick = resumeFocus::resumeAfterNeedsUser,
                    ),
                    modifier = Modifier.padding(bottom = ZetaSpacing.Sm),
                )
            }
            ActionRow(
                focus = focus,
                docked = state.spot.docked,
                onSupplement = { controls.setInputMode(true) },
                onHandoff = controls::handoffToMain,
                onEdgePeek = controls::edgePeek,
                onRestoreHome = controls::restoreHome,
            )
        }
    }
}

@Composable
private fun ActionRow(
    focus: OverlayFocus,
    docked: Boolean,
    onSupplement: () -> Unit,
    onHandoff: () -> Unit,
    onEdgePeek: () -> Unit,
    onRestoreHome: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val hasScreen = focus.screen != null
    Row(
        Modifier.fillMaxWidth(),
        horizontalArrangement =
            Arrangement.spacedBy(if (hasScreen) 8.dp else 10.dp, Alignment.CenterHorizontally),
    ) {
        if (focus.inZeta) {
            CapsuleAction(
                MiuixSymbolIcons.Edit,
                Strings.overlaySupplement(),
                colors.onBackground,
                onSupplement,
            )
        }
        phaseControlAction(focus.phase)?.let { action ->
            val tint =
                if (focus.phase == OverlayPhase.RUNNING) colors.onBackground else colors.primary
            CapsuleAction(action.icon, action.label, tint) {
                when (focus.phase) {
                    OverlayPhase.RUNNING -> focus.pause()
                    OverlayPhase.PAUSED -> focus.resume()
                    OverlayPhase.CONTROLLING -> focus.resumeAuto()
                    OverlayPhase.FINISHED -> Unit
                }
            }
        }
        CapsuleAction(ZetaIcons.Stop, Strings.overlayStop(), colors.error) { focus.stop() }
        if (hasScreen) {
            CapsuleAction(
                MiuixSymbolIcons.Phone,
                Strings.overlayOpenScreen(),
                colors.primary,
                onHandoff,
            )
        }
        if (docked) {
            CapsuleAction(
                ZetaIcons.ArrowUp,
                Strings.overlayRestoreTopCapsule(),
                colors.onBackground,
                onRestoreHome,
            )
        }
        CapsuleAction(
            ZetaIcons.EdgePeek,
            Strings.overlayEdgePeek(),
            colors.onBackground,
            onEdgePeek,
        )
    }
}

@Composable
private fun ColumnScope.ThoughtLine(thought: String) {
    val shown = thought.isNotBlank()
    val last = rememberRetained(thought.takeIf { shown }).orEmpty()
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

@Composable
private fun CapsuleAction(icon: ImageVector, label: String, tint: Color, onClick: () -> Unit) {
    FlatIconButton(
        icon = icon,
        contentDescription = label,
        size = IconButtonSize.Medium,
        backgroundColor = MiuixTheme.colorScheme.tonalFill,
        tint = tint,
        onClick = onClick,
    )
}

@Composable
private fun SupplementInput(
    value: String,
    leavingInput: Boolean,
    onValueChange: (String) -> Unit,
    onCancel: () -> Unit,
    onBlur: () -> Unit,
    onSend: () -> Unit,
) {
    val focusRequester = remember { FocusRequester() }
    val keyboard = LocalSoftwareKeyboardController.current
    val cancel by rememberUpdatedState(onCancel)
    val blur by rememberUpdatedState(onBlur)
    val latestLeaving by rememberUpdatedState(leavingInput)

    val backProgress = rememberPredictiveBackProgress()

    LaunchedEffect(Unit) {
        scaledDelay(180)
        if (!latestLeaving) {
            focusRequester.requestFocus()
            keyboard?.show()
        }
    }
    LaunchedEffect(leavingInput) {
        if (leavingInput) backProgress.snapZero()
    }
    OverlayBackHandler(
        enabled = !leavingInput,
        onProgress = backProgress::update,
        onCancel = { backProgress.settleToZero(ZetaMotion.SpatialSnappy) },
        onBack = {
            backProgress.snapZero()
            blur()
        },
    )
    val windowInfo = LocalWindowInfo.current
    LaunchedEffect(windowInfo) {
        var focused = false
        snapshotFlow { windowInfo.isWindowFocused }
            .collect { now ->
                // 失焦退出输入态但保留草稿，防止外部弹窗/结果卡短暂失焦清空用户输入
                if (now) focused = true else if (focused) blur()
            }
    }

    Column(
        Modifier.fillMaxWidth().graphicsLayer {
            val scale = 1f - 0.04f * backProgress.progress
            scaleX = scale
            scaleY = scale
        },
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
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
            ButtonBarAction(Strings.commonCancel(), onClick = cancel),
            ButtonBarAction(
                Strings.overlaySend(),
                enabled = value.isNotBlank(),
                role = ButtonRole.Primary,
                onClick = onSend,
            ),
        )
    }
}

/** 停靠或贴边时淡一点，少挡后面的内容。 */
private const val DockedAlpha = 0.88f

private val CapsuleVerticalBleed = CapsuleLayout.CARD_TOP_OFFSET_DP.dp
private val CapsuleCorner = ZetaCorner.Surface
private val StageOuterCorner = ZetaCorner.Panel
private val TitlePillMaxWidth = 128.dp

private val CollapsedMinHeight = CapsuleLayout.COLLAPSED_MIN_HEIGHT_DP.dp
private val HeaderPadV = 6.dp
private val HeaderStart = 12.dp
private val HeaderEnd = 14.dp
private val HeaderEndLens = 10.dp
private val MarkGap = 8.dp
private val LensGap = 8.dp

private val CapsulePressFeedback = SinkFeedback(sinkAmount = 0.97f)
