package com.dzshzx.zeta.ui.components

import androidx.compose.animation.core.VisibilityThreshold
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.foundation.clickable
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.gestures.AnchoredDraggableDefaults
import androidx.compose.foundation.gestures.FlingBehavior
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.anchoredDraggable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.systemGestures
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.wrapContentWidth
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.currentStateAsState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.VerticalDivider
import com.dzshzx.zeta.ui.components.miuix.baseSurfaceColor
import com.dzshzx.zeta.ui.layout.FoldPosture
import com.dzshzx.zeta.ui.layout.ZetaWindowLayout
import com.dzshzx.zeta.ui.layout.rememberWindowLayout
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 聊天页和左侧会话栏的推移抽屉。不论窗口多宽都是同一种形态：侧栏贴在聊天页左边，由同一个横向位移一起推动；整个容器都能横向拖（子级的滚动和文字选择先处理）， 越过一半去下一个停靠点。
 * - [visible]：侧栏该开还是收，由调用方保存；首次组合直接停在对应位置，之后变化时用归位动画移过去。
 * - [backHandlerEnabled]：聊天页上面没盖别的页面。它为假或界面不在 RESUMED 时不能拖、返回键也不归这一层；拖到一半变成不可用时归位到 [visible] 对应的位置。
 * - [onOpen]、[onDismiss]：松手后的甩动正常放完、停的位置和 [visible] 不一致时调用（手势打开或收起）；点聊天页遮罩、按返回也调用 [onDismiss]。
 * - [pane]：侧栏槽位，拿到侧栏宽、是否露出、是否处于收起动画中，和必须加在根节点上的 modifier（收起与关闭退场期屏蔽焦点和读屏）。
 * - [content]：聊天页槽位，始终铺满容器。
 *
 * 外面一层 Miuix `Scaffold` 是整个窗口的弹窗宿主：侧栏里弹出的对话框、菜单盖住整个屏幕。系统栏和键盘留白由两个槽位各自处理。
 */
@Composable
fun ConversationSidePaneScaffold(
    visible: Boolean,
    backHandlerEnabled: Boolean,
    onOpen: () -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    pane:
        @Composable
        (width: Dp, isRevealed: Boolean, isClosing: Boolean, modifier: Modifier) -> Unit,
    content: @Composable () -> Unit,
) {
    val windowLayout = rememberWindowLayout()
    Scaffold(
        modifier = modifier,
        containerColor = Color.Transparent,
        contentWindowInsets = WindowInsets(0),
    ) { _ ->
        if (windowLayout.supportsPermanentSidePane) {
            PermanentDualPane(
                visible = visible,
                windowLayout = windowLayout,
                pane = pane,
                content = content,
            )
        } else {
            BoxWithConstraints(Modifier.fillMaxSize()) {
                SidePaneDrawer(
                    visible = visible,
                    backHandlerEnabled = backHandlerEnabled,
                    onOpen = onOpen,
                    onDismiss = onDismiss,
                    paneWidth = paneWidthFor(maxWidth),
                    pane = pane,
                    content = content,
                )
            }
        }
    }
}

private val PermanentPaneDefaultWidth = 300.dp
private val PermanentPaneMinWidth = 240.dp
private val PermanentPaneMaxWidth = 420.dp

internal fun permanentSidePaneWidth(
    layout: ZetaWindowLayout,
    density: androidx.compose.ui.unit.Density,
): Dp {
    val posture = layout.posture
    if (posture is FoldPosture.BookPosture && posture.hingeBoundsPx.left > 0) {
        val hingeDp = with(density) { posture.hingeBoundsPx.left.toDp() }
        return hingeDp.coerceIn(PermanentPaneMinWidth, PermanentPaneMaxWidth)
    }
    return PermanentPaneDefaultWidth
}

@Composable
private fun PermanentDualPane(
    visible: Boolean,
    windowLayout: ZetaWindowLayout,
    pane:
        @Composable
        (width: Dp, isRevealed: Boolean, isClosing: Boolean, modifier: Modifier) -> Unit,
    content: @Composable () -> Unit,
) {
    val density = LocalDensity.current
    val targetWidth =
        remember(windowLayout, density) { permanentSidePaneWidth(windowLayout, density) }
    val animatedWidthState =
        animateDpAsState(
            targetValue = if (visible) targetWidth else 0.dp,
            animationSpec = ZetaMotion.spatialStandard(Dp.VisibilityThreshold),
            label = "permanent-side-pane-width",
        )
    val showPane by remember { derivedStateOf { animatedWidthState.value > 0.dp } }
    Row(Modifier.fillMaxSize()) {
        if (showPane) {
            val isClosing = !visible && showPane
            Box(
                Modifier.layout { measurable, constraints ->
                        val widthPx =
                            animatedWidthState.value
                                .roundToPx()
                                .coerceIn(constraints.minWidth, constraints.maxWidth)
                        val placeable =
                            measurable.measure(
                                constraints.copy(minWidth = widthPx, maxWidth = widthPx),
                            )
                        layout(widthPx, placeable.height) { placeable.placeRelative(0, 0) }
                    }
                    .fillMaxHeight()
                    .clipToBounds(),
            ) {
                ProvidePageOcclusion(
                    occluded = { !showPane },
                    isolateNavigation = { !visible },
                    modifier = Modifier.swallowPointerWhen(!visible),
                ) {
                    pane(
                        targetWidth,
                        visible,
                        isClosing,
                        Modifier.wrapContentWidth(Alignment.End, unbounded = true)
                            .width(targetWidth)
                            .fillMaxHeight()
                            .shieldedWhen(!visible),
                    )
                }
                VerticalDivider(
                    color = MiuixTheme.colorScheme.dividerLine,
                    modifier = Modifier.align(Alignment.CenterEnd),
                )
            }
        }
        Box(Modifier.weight(1f).fillMaxHeight()) { content() }
    }
}

private val CloseGuardThreshold: Dp = 4.dp

private fun PaneDrawerState.isOpeningOrOpen(visible: Boolean): Boolean =
    dragging || flingingTo == PaneStop.Open || (visible && flingingTo != PaneStop.Closed)

@Composable
private fun SidePaneDrawer(
    visible: Boolean,
    backHandlerEnabled: Boolean,
    onOpen: () -> Unit,
    onDismiss: () -> Unit,
    paneWidth: Dp,
    pane:
        @Composable
        (width: Dp, isRevealed: Boolean, isClosing: Boolean, modifier: Modifier) -> Unit,
    content: @Composable () -> Unit,
) {
    val drawer = rememberPaneDrawerState(initiallyOpen = visible)
    val density = LocalDensity.current
    val layoutDirection = LocalLayoutDirection.current
    val systemGestures = WindowInsets.systemGestures
    val paneWidthPx = with(density) { paneWidth.roundToPx() }
    val closeGuardPx = with(density) { CloseGuardThreshold.toPx() }
    val minEdgeYieldPx = with(density) { SystemBackEdgeYield.toPx() }
    val leftEdgeYieldPx =
        remember(systemGestures, density, layoutDirection, minEdgeYieldPx) {
            {
                maxOf(
                    systemGestures.getLeft(density, layoutDirection).toFloat(),
                    minEdgeYieldPx,
                )
            }
        }
    val lifecycle by LocalLifecycleOwner.current.lifecycle.currentStateAsState()
    val dragEnabled = backHandlerEnabled && lifecycle.isAtLeast(Lifecycle.State.RESUMED)
    val releaseFocus = rememberReleaseFocus()
    val dismiss = rememberDismiss(drawer, visible, onDismiss, releaseFocus)
    val report = rememberReportStop(visible, onOpen, onDismiss, releaseFocus)

    SyncWithVisible(drawer, visible, paneWidthPx, dragEnabled, releaseFocus)
    val revealed = drawer.revealed
    val beyondCloseGuard by
        remember(drawer, closeGuardPx) {
            derivedStateOf {
                val d = drawer.anchored.offset
                if (d.isNaN()) drawer.anchored.currentValue == PaneStop.Open else d > closeGuardPx
            }
        }
    val openingOrOpen = drawer.isOpeningOrOpen(visible)
    val closing = revealed && !openingOrOpen
    val closeGuarded = closing && beyondCloseGuard
    val chatBlocked = openingOrOpen || closeGuarded
    val backEnabled = visible && drawer.flingingTo != PaneStop.Closed && dragEnabled
    val currentVisible by rememberUpdatedState(visible)
    val isDrawerRevealed = remember(drawer) { { drawer.revealed } }
    val backScope = rememberCoroutineScope()
    val backCancel = remember { BackCancelJob() }
    SideEffect { if (!backEnabled) drawer.endBackScrub() }
    PredictiveBackHandler(
        enabled = backEnabled,
        onProgress = { progress, _ ->
            backCancel.cancel()
            drawer.scrubBack(progress)
        },
        onCancel = {
            backCancel.cancel()
            drawer.endBackScrub()
            val target =
                if (drawer.isOpeningOrOpen(currentVisible)) PaneStop.Open else PaneStop.Closed
            backCancel.job = backScope.launch { drawer.settleBackCancel(target) }
        },
        onBack = {
            backCancel.cancel()
            drawer.endBackScrub()
            dismiss()
        },
    )
    BackHandler(
        enabled =
            !visible && (drawer.dragging || drawer.flingingTo == PaneStop.Open) && dragEnabled,
    ) {
        if (drawer.flingingTo == PaneStop.Open) dismiss()
    }
    BackHandler(enabled = closeGuarded && dragEnabled) {}

    val paneActive = visible || revealed || openingOrOpen
    PaneDrawerLayout(
        drawer = drawer,
        paneWidthPx = paneWidthPx,
        paneActive = paneActive,
        stageColor = baseSurfaceColor(),
        dark = MiuixTheme.colorScheme.isDark,
        modifier =
            Modifier.fillMaxSize()
                .clipToBounds()
                .anchoredDraggable(
                    state = drawer.anchored,
                    reverseDirection = false,
                    orientation = Orientation.Horizontal,
                    enabled = dragEnabled,
                    interactionSource = drawer.interactions,
                    flingBehavior = rememberTrackedFling(drawer, report),
                )
                .yieldLeftEdgeToSystemBack(
                    drawerRevealed = isDrawerRevealed,
                    leftEdgeYieldPx = leftEdgeYieldPx,
                ),
        pane = {
            ProvidePageOcclusion(
                occluded = { !paneActive },
                isolateNavigation = { !paneActive || closing },
                modifier = Modifier.swallowPointerWhen(closing),
            ) {
                pane(paneWidth, revealed, closing, Modifier.shieldedWhen(!openingOrOpen))
            }
        },
        content = {
            val progressProvider = remember(drawer) { { drawer.progress() } }
            CompositionLocalProvider(LocalSidePaneProgress provides progressProvider) {
                ProvidePageOcclusion(
                    occluded = { false },
                    isolateNavigation = { chatBlocked },
                    modifier = Modifier,
                ) {
                    ChatStage(
                        openingOrOpen = openingOrOpen,
                        closeGuarded = closeGuarded,
                        dismiss = dismiss,
                        content = content,
                    )
                }
            }
        },
    )
}

private class BackCancelJob(var job: Job? = null) {
    fun cancel() {
        job?.cancel()
        job = null
    }
}

internal val SystemBackEdgeYield: Dp = 24.dp

/** 抽屉关闭时，左缘 `[0, leftEdgeYieldPx)` 区域让给系统侧滑返回手势，不拉出抽屉（P1-07）。 */
internal fun shouldYieldLeftEdgeToSystemBack(
    downX: Float,
    leftEdgeYieldPx: Float,
    drawerRevealed: Boolean,
): Boolean = !drawerRevealed && leftEdgeYieldPx > 0f && downX < leftEdgeYieldPx

/**
 * 位于 `anchoredDraggable` 内侧（Main 阶段先于抽屉运行、晚于子按钮/列表运行）： 仅当按下点落在左缘系统返回带且形成水平拖曳时消费指针，使外层抽屉不抢左缘系统返回；
 * 点击、长按与纵向滚动照常透传给内层控件。
 */
@Composable
private fun Modifier.yieldLeftEdgeToSystemBack(
    drawerRevealed: () -> Boolean,
    leftEdgeYieldPx: () -> Float,
): Modifier =
    lockHorizontalDrag(drawerRevealed, leftEdgeYieldPx) { down ->
        shouldYieldLeftEdgeToSystemBack(
            downX = down.position.x,
            leftEdgeYieldPx = leftEdgeYieldPx(),
            drawerRevealed = drawerRevealed(),
        )
    }

@Composable
private fun ChatStage(
    openingOrOpen: Boolean,
    closeGuarded: Boolean,
    dismiss: () -> Unit,
    content: @Composable () -> Unit,
) {
    val chatBlocked = openingOrOpen || closeGuarded
    Box(Modifier.fillMaxSize()) {
        Box(Modifier.fillMaxSize().shieldedWhen(chatBlocked)) { content() }
        if (openingOrOpen) {
            Box(
                Modifier.fillMaxSize()
                    .semantics { contentDescription = Strings.commonClose() }
                    .clickable(
                        interactionSource = null,
                        indication = null,
                        role = Role.Button,
                        onClickLabel = Strings.commonClose(),
                        onClick = dismiss,
                    ),
            )
        } else if (closeGuarded) {
            Box(Modifier.fillMaxSize().pointerInput(Unit) { detectTapGestures {} })
        }
    }
}

private fun Modifier.swallowPointerWhen(enabled: Boolean): Modifier =
    pointerInput(enabled) { if (enabled) swallowAll() }

private suspend fun PointerInputScope.swallowAll(): Unit = awaitPointerEventScope {
    while (true) {
        awaitPointerEvent(PointerEventPass.Initial).changes.forEach { it.consume() }
    }
}

private fun Modifier.shieldedWhen(shielded: Boolean): Modifier =
    if (shielded) {
        clearAndSetSemantics {}.focusProperties { onEnter = { cancelFocusChange() } }.focusGroup()
    } else {
        this
    }

@Composable
private fun rememberTrackedFling(
    drawer: PaneDrawerState,
    report: (PaneStop) -> Unit,
): FlingBehavior {
    val velocityThresholdPx = with(LocalDensity.current) { PaneMinFlingVelocity.toPx() }
    val base =
        AnchoredDraggableDefaults.flingBehavior(drawer.anchored, animationSpec = PaneSettleSpec)
    return remember(drawer, base, report, velocityThresholdPx) {
        drawer.trackFling(base, report, velocityThresholdPx = velocityThresholdPx)
    }
}

@Composable
private fun rememberReportStop(
    visible: Boolean,
    onOpen: () -> Unit,
    onDismiss: () -> Unit,
    releaseFocus: () -> Unit,
): (PaneStop) -> Unit {
    val currentVisible by rememberUpdatedState(visible)
    val currentOnOpen by rememberUpdatedState(onOpen)
    val currentOnDismiss by rememberUpdatedState(onDismiss)
    val currentReleaseFocus by rememberUpdatedState(releaseFocus)
    return remember {
        { stop ->
            if (stop == PaneStop.Open && !currentVisible) {
                currentOnOpen()
            } else if (stop == PaneStop.Closed && currentVisible) {
                currentReleaseFocus()
                currentOnDismiss()
            }
        }
    }
}

@Composable
private fun rememberReleaseFocus(): () -> Unit {
    val focusManager = LocalFocusManager.current
    val keyboard = LocalSoftwareKeyboardController.current
    return remember(focusManager, keyboard) {
        {
            focusManager.clearFocus(force = true)
            keyboard?.hide()
        }
    }
}

@Composable
private fun rememberDismiss(
    drawer: PaneDrawerState,
    visible: Boolean,
    onDismiss: () -> Unit,
    releaseFocus: () -> Unit,
): () -> Unit {
    val haptic = LocalHapticFeedback.current
    val scope = rememberCoroutineScope()
    val currentVisible by rememberUpdatedState(visible)
    val currentOnDismiss by rememberUpdatedState(onDismiss)
    return remember(drawer, haptic, scope, releaseFocus) {
        {
            haptic.performHapticFeedback(HapticFeedbackType.GestureEnd)
            releaseFocus()
            if (currentVisible) currentOnDismiss()
            else scope.launch { drawer.settleTo(PaneStop.Closed) }
        }
    }
}

@Composable
private fun SyncWithVisible(
    drawer: PaneDrawerState,
    visible: Boolean,
    paneWidthPx: Int,
    dragEnabled: Boolean,
    releaseFocus: () -> Unit,
) {
    val haptic = LocalHapticFeedback.current
    val currentReleaseFocus by rememberUpdatedState(releaseFocus)
    LaunchedEffect(visible, paneWidthPx, dragEnabled) {
        drawer.settleTo(if (visible) PaneStop.Open else PaneStop.Closed, takeOver = !dragEnabled)
    }
    LaunchedEffect(visible) { if (!visible && drawer.revealed) currentReleaseFocus() }
    LaunchedEffect(drawer) {
        snapshotFlow { drawer.revealed }.collect { if (it) currentReleaseFocus() }
    }
    LaunchedEffect(drawer, haptic) {
        drawer.trackDrags { haptic.performHapticFeedback(HapticFeedbackType.GestureEnd) }
    }
}
