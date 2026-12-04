package com.dzshzx.zeta.ui.components

import androidx.compose.animation.core.AnimationSpec
import androidx.compose.animation.core.spring
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.gestures.AnchoredDraggableDefaults
import androidx.compose.foundation.gestures.AnchoredDraggableState
import androidx.compose.foundation.gestures.DraggableAnchors
import androidx.compose.foundation.gestures.FlingBehavior
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.anchoredDraggable
import androidx.compose.foundation.gestures.animateTo
import androidx.compose.foundation.interaction.DragInteraction
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsDraggedAsState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.State
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.AbsoluteAlignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.MotionDurationScale
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.MeasurePolicy
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.navigationevent.NavigationEventInfo
import androidx.navigationevent.compose.NavigationBackHandler
import androidx.navigationevent.compose.rememberNavigationEventState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.PageBlurHost
import com.dzshzx.zeta.ui.components.miuix.baseSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.pageBlurSource
import com.dzshzx.zeta.ui.components.miuix.paneBaseColor
import com.dzshzx.zeta.ui.components.miuix.rememberPageBackdrop
import kotlin.math.abs
import kotlin.math.roundToInt
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.basic.Scaffold

private object ConversationPaneMetrics {
    val PaneMaxWidth = 340.dp
    val PaneWidthFraction = 0.84f
    const val ChatScrimAlpha = 0.16f
    val ShadowWidth = 20.dp
    const val ShadowAlpha = 0.12f
    const val SettleDampingRatio = 1f
    const val SettleStiffness = 146f
    const val SettleVisibilityThresholdPx = 0.5f
    const val SettlePositionThresholdFraction = 0.5f
}

/**
 * 聊天页和左侧会话栏的推移容器：两边并排，由同一个位移推着走。
 *
 * 外面包一层 Miuix 的 [Scaffold]，当整个窗口的弹窗宿主：侧栏里的对话框、长按菜单（Miuix 的 Overlay 组件）要在 Scaffold
 * 里才显示，而且要盖住整个屏幕，不能只在侧栏那一条里。聊天页里的 Miuix 页面若再套 Scaffold，会把弹窗交给这一层。
 * 侧栏和聊天页一起录进一张背景图，交给侧栏里弹出的对话框、菜单做毛玻璃（弹窗宿主在录制范围之外）。
 */
@Composable
fun ConversationSidePaneScaffold(
    visible: Boolean,
    backHandlerEnabled: Boolean,
    onOpen: () -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    pane: @Composable (width: Dp, isRevealed: Boolean, modifier: Modifier) -> Unit,
    content: @Composable () -> Unit,
) {
    val sceneLifecycleState by
        LocalLifecycleOwner.current.lifecycle.currentStateFlow.collectAsState()
    val navigationEventState = rememberNavigationEventState(NavigationEventInfo.None)
    val pageBackdrop = rememberPageBackdrop()
    // 两个槽位各自处理系统栏留白，这一层不给内容加留白
    Scaffold(
        modifier = modifier.fillMaxSize(),
        containerColor = Color.Transparent,
        contentWindowInsets = WindowInsets(0),
    ) {
        BoxWithConstraints(modifier = Modifier.fillMaxSize()) {
            val density = LocalDensity.current
            val paneWidth =
                minOf(
                    maxWidth * ConversationPaneMetrics.PaneWidthFraction,
                    ConversationPaneMetrics.PaneMaxWidth,
                )
            val paneWidthPx = with(density) { paneWidth.toPx() }
            val resumed = sceneLifecycleState == Lifecycle.State.RESUMED
            val dragEnabled = backHandlerEnabled && resumed
            val pushed =
                rememberPushedPane(
                    paneWidthPx = paneWidthPx,
                    visible = visible,
                    dragEnabled = dragEnabled,
                    onOpen = onOpen,
                    onDismiss = onDismiss,
                )
            val isRevealed = pushed.isRevealed

            // 只在聊天页已稳定显示（RESUMED）、上面没盖着别的页面（backHandlerEnabled）时用返回键收起侧栏，
            // 免得抢在盖着的页面之前消费掉第一次返回。
            NavigationBackHandler(
                state = navigationEventState,
                isBackEnabled = isRevealed && dragEnabled,
                onBackCompleted = pushed.close,
            )

            Box(
                modifier =
                    Modifier.fillMaxSize()
                        .clipToBounds()
                        .background(paneBaseColor())
                        // 手势由共同容器拥有，侧栏和聊天舞台均可拖动；子级先处理滚动与选择。
                        .anchoredDraggable(
                            state = pushed.drag,
                            reverseDirection = false,
                            orientation = Orientation.Horizontal,
                            enabled = dragEnabled,
                            flingBehavior = pushed.fling,
                            interactionSource = pushed.interactions,
                        ),
                contentAlignment = AbsoluteAlignment.TopLeft,
            ) {
                val blurCaptureActive = rememberBlurCaptureActive(visible, pushed)
                val measurePolicy =
                    remember(pushed.drag, paneWidthPx) { sidePaneMeasure(pushed.drag, paneWidthPx) }
                Layout(
                    modifier =
                        Modifier.fillMaxSize()
                            .pageBlurSource(pageBackdrop.takeIf { blurCaptureActive }),
                    content = {
                        // 只给侧栏：聊天页有自己的 Scaffold 和背景图，外面提供了它的弹窗宿主就不给毛玻璃了；
                        // 侧栏收起时停掉屏外循环提示动画，避免触发父级 pageBlurSource 重录。
                        CompositionLocalProvider(
                            LocalIndicatorsActive provides
                                (LocalIndicatorsActive.current && isRevealed),
                        ) {
                            PageBlurHost(pageBackdrop) {
                                pane(
                                    paneWidth,
                                    isRevealed,
                                    Modifier.pushedSlot { !pushed.isRevealed },
                                )
                            }
                        }
                        ChatSlot(pushed, paneWidthPx, content)
                    },
                    measurePolicy = measurePolicy,
                )
            }
        }
    }
}

/**
 * 外层毛玻璃背景录制开关：仅在侧栏打开、露出或刚触碰拖动时开启，收起后宽限 450 ms（按系统动画倍率缩放）覆盖菜单与对话框退场， 平时收起时不把已有独立背景的聊天页再全屏录第二遍；通过
 * snapshotFlow 读取拖拽态避免起手/松手触发容器重组。
 */
@Composable
private fun rememberBlurCaptureActive(visible: Boolean, pushed: PushedPane): Boolean {
    val currentVisible by rememberUpdatedState(visible)
    var active by remember { mutableStateOf(visible || pushed.isRevealed) }
    LaunchedEffect(pushed) {
        snapshotFlow { currentVisible || pushed.isRevealed || pushed.isDragging }
            .distinctUntilChanged()
            .collectLatest { needed ->
                if (needed) {
                    active = true
                } else {
                    val scale = coroutineContext[MotionDurationScale]?.scaleFactor ?: 1f
                    val graceMs = (450L * scale).toLong()
                    if (graceMs > 0L) delay(graceMs)
                    active = false
                }
            }
    }
    return active
}

/** 推移容器里随手势和 [visible] 变的那些：拖动状态、甩动、拖动的交互、露没露出侧栏、怎么收起。 */
@Stable
private class PushedPane(
    val drag: AnchoredDraggableState<ConversationPaneAnchor>,
    val fling: FlingBehavior,
    val interactions: MutableInteractionSource,
    revealed: State<Boolean>,
    dragging: State<Boolean>,
    val close: () -> Unit,
) {
    val isRevealed by revealed
    val isDragging by dragging
}

/**
 * 侧栏的拖动状态和它跟 [visible] 的同步：外面改了 [visible] 就推过去；手势停在另一头时报给 [onOpen]、[onDismiss]。
 * 侧栏一露出来就收起键盘、清掉焦点，拖动结束时震一下。
 */
@Composable
private fun rememberPushedPane(
    paneWidthPx: Float,
    visible: Boolean,
    dragEnabled: Boolean,
    onOpen: () -> Unit,
    onDismiss: () -> Unit,
): PushedPane {
    val anchors = remember(paneWidthPx) { paneAnchors(paneWidthPx) }
    val paneDragState = remember {
        AnchoredDraggableState(initialValue = paneAnchor(visible), anchors = anchors)
    }
    val settleAnimation = remember {
        spring<Float>(
            dampingRatio = ConversationPaneMetrics.SettleDampingRatio,
            stiffness = ConversationPaneMetrics.SettleStiffness,
            visibilityThreshold = ConversationPaneMetrics.SettleVisibilityThresholdPx,
        )
    }
    val flingBehavior =
        AnchoredDraggableDefaults.flingBehavior(
            state = paneDragState,
            positionalThreshold = { distance ->
                distance * ConversationPaneMetrics.SettlePositionThresholdFraction
            },
            animationSpec = settleAnimation,
        )
    val currentVisible by rememberUpdatedState(visible)
    val currentOnOpen by rememberUpdatedState(onOpen)
    val currentOnDismiss by rememberUpdatedState(onDismiss)
    val hapticFeedback = LocalHapticFeedback.current
    val currentHapticFeedback by rememberUpdatedState(hapticFeedback)
    val dragInteractions = remember { MutableInteractionSource() }
    val dragging = dragInteractions.collectIsDraggedAsState()
    val isDragging by dragging
    LaunchedEffect(dragInteractions) {
        dragInteractions.interactions.collect { interaction ->
            if (interaction is DragInteraction.Stop) {
                currentHapticFeedback.performHapticFeedback(HapticFeedbackType.GestureEnd)
            }
        }
    }
    val revealed = remember(paneDragState) { derivedStateOf { isRevealedAt(paneDragState.offset) } }
    val isRevealed by revealed
    val scope = rememberCoroutineScope()
    val focusManager = LocalFocusManager.current
    val keyboard = LocalSoftwareKeyboardController.current
    val hideInput: () -> Unit = {
        focusManager.clearFocus()
        keyboard?.hide()
    }
    val closePane: () -> Unit = {
        currentHapticFeedback.performHapticFeedback(HapticFeedbackType.GestureEnd)
        hideInput()
        if (currentVisible) {
            currentOnDismiss()
        } else {
            scope.launch { paneDragState.animateTo(ConversationPaneAnchor.Closed, settleAnimation) }
        }
    }
    LaunchedEffect(isRevealed) { if (isRevealed) hideInput() }

    SideEffect { paneDragState.updateAnchors(anchors) }

    LaunchedEffect(visible, paneWidthPx, dragEnabled) {
        if (!visible && isRevealed) hideInput()
        settleTo(paneDragState, paneAnchor(visible), settleAnimation)
    }

    LaunchedEffect(paneDragState) {
        conversationPaneSettledValues(paneDragState) { isDragging }
            .collectLatest { settledValue ->
                reportSettled(
                    settledOpen = settledValue == ConversationPaneAnchor.Open,
                    visible = currentVisible,
                    onOpen = currentOnOpen,
                    onDismiss = {
                        hideInput()
                        currentOnDismiss()
                    },
                )
            }
    }
    return remember(paneDragState, flingBehavior, dragInteractions, revealed, dragging) {
        PushedPane(paneDragState, flingBehavior, dragInteractions, revealed, dragging, closePane)
    }
}

private fun paneAnchors(paneWidthPx: Float): DraggableAnchors<ConversationPaneAnchor> =
    DraggableAnchors {
        ConversationPaneAnchor.Closed at 0f
        ConversationPaneAnchor.Open at paneWidthPx
    }

private fun paneAnchor(visible: Boolean): ConversationPaneAnchor =
    if (visible) ConversationPaneAnchor.Open else ConversationPaneAnchor.Closed

/** 侧栏露出来了没有：位移有效且超过半个像素。 */
private fun isRevealedAt(offset: Float): Boolean = !offset.isNaN() && offset > 0.5f

/** 没在 [target] 上（或正往别处去，或拖动被打断停在半途）时推过去。 */
private suspend fun settleTo(
    state: AnchoredDraggableState<ConversationPaneAnchor>,
    target: ConversationPaneAnchor,
    animation: AnimationSpec<Float>,
) {
    val targetOffset = state.anchors.positionOf(target)
    val displaced =
        !state.offset.isNaN() &&
            !targetOffset.isNaN() &&
            abs(state.offset - targetOffset) >= ConversationPaneMetrics.SettleVisibilityThresholdPx
    if (state.targetValue != target || state.settledValue != target || displaced) {
        state.animateTo(target, animation)
    }
}

/** 手势停下的那一头和外面的 [visible] 不一致时，报给外面：停在打开处是 [onOpen]，停在收起处是 [onDismiss]。 */
private fun reportSettled(
    settledOpen: Boolean,
    visible: Boolean,
    onOpen: () -> Unit,
    onDismiss: () -> Unit,
) {
    if (settledOpen == visible) return
    if (settledOpen) onOpen() else onDismiss()
}

/** 推到一边的那个槽位（[hidden] 为真时）：焦点进不去，读屏也跳过它。 */
private fun Modifier.pushedSlot(hidden: () -> Boolean): Modifier = focusProperties {
    onEnter = { if (hidden()) cancelFocusChange() }
}
    .focusGroup()
    .then(if (hidden()) Modifier.clearAndSetSemantics {} else Modifier)

/** 聊天页那个槽位：随侧栏露出蒙一层暗色、左缘画侧栏投过来的淡阴影（照 HyperOS 抽屉，从屏幕顶到底），侧栏露着时点聊天页收起侧栏。 */
@Composable
private fun ChatSlot(pushed: PushedPane, paneWidthPx: Float, content: @Composable () -> Unit) {
    val shadowWidth = with(LocalDensity.current) { ConversationPaneMetrics.ShadowWidth.toPx() }
    val shadow = remember(shadowWidth) { paneShadow(shadowWidth) }
    Box(
        modifier =
            Modifier.fillMaxSize()
                .drawWithContent {
                    drawContent()
                    val progress = conversationPaneMotion(pushed.drag.offset, paneWidthPx).progress
                    drawRect(Color.Black, alpha = ConversationPaneMetrics.ChatScrimAlpha * progress)
                    if (progress > 0f) {
                        drawRect(
                            shadow,
                            size = Size(shadowWidth, size.height),
                            alpha = progress,
                        )
                    }
                }
                .background(baseSurfaceColor()),
    ) {
        Box(modifier = Modifier.pushedSlot { pushed.isRevealed }) { content() }
        if (pushed.isRevealed) {
            Box(
                modifier =
                    Modifier.fillMaxSize()
                        .clickable(
                            interactionSource = null,
                            indication = null,
                            onClickLabel = Strings.commonClose(),
                            onClick = pushed.close,
                        ),
            )
        }
    }
}

/** 侧栏右缘的阴影：贴边最深，往右 [width] 像素内先快后慢地散掉。 */
private fun paneShadow(width: Float): Brush {
    val alpha = ConversationPaneMetrics.ShadowAlpha
    return Brush.horizontalGradient(
        0f to Color.Black.copy(alpha = alpha),
        0.3f to Color.Black.copy(alpha = alpha * 0.45f),
        0.6f to Color.Black.copy(alpha = alpha * 0.15f),
        1f to Color.Transparent,
        startX = 0f,
        endX = width,
    )
}

/** 两个槽位并排：侧栏固定宽度，聊天页占满；物理左侧是会话区，不随 RTL 改变两个槽位的关系。 */
private fun sidePaneMeasure(
    state: AnchoredDraggableState<ConversationPaneAnchor>,
    paneWidthPx: Float,
): MeasurePolicy = MeasurePolicy { measurables, constraints ->
    val panel =
        measurables[0].measure(Constraints.fixed(paneWidthPx.roundToInt(), constraints.maxHeight))
    val page =
        measurables[1].measure(Constraints.fixed(constraints.maxWidth, constraints.maxHeight))
    layout(constraints.maxWidth, constraints.maxHeight) {
        val motion = conversationPaneMotion(state.offset, paneWidthPx)
        val offset = motion.foregroundOffset.roundToInt()
        panel.placeWithLayer(offset - panel.width, 0)
        page.placeWithLayer(offset, 0)
    }
}
