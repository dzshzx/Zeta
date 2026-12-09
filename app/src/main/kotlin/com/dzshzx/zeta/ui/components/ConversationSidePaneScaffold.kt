package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.clickable
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.gestures.AnchoredDraggableDefaults
import androidx.compose.foundation.gestures.FlingBehavior
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.anchoredDraggable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.unit.Dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.currentStateAsState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.BlurInteractionTracker
import com.dzshzx.zeta.ui.components.miuix.PageBlurHost
import com.dzshzx.zeta.ui.components.miuix.PageLayerBackdrop
import com.dzshzx.zeta.ui.components.miuix.baseSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.pageBlurSource
import com.dzshzx.zeta.ui.components.miuix.paneBaseColor
import com.dzshzx.zeta.ui.components.miuix.rememberPageBackdrop
import com.dzshzx.zeta.ui.components.miuix.rememberStaticBlurFrozen
import com.dzshzx.zeta.ui.components.miuix.trackBlurInteraction
import kotlin.math.roundToInt
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 聊天页和左侧会话栏的推移抽屉。不论窗口多宽都是同一种形态：侧栏贴在聊天页左边，由同一个横向位移一起推动；整个容器都能横向拖（子级的滚动和文字选择先处理）， 越过一半去下一个停靠点。
 * - [visible]：侧栏该开还是收，由调用方保存；首次组合直接停在对应位置，之后变化时用归位动画移过去。
 * - [backHandlerEnabled]：聊天页上面没盖别的页面。它为假或界面不在 RESUMED 时不能拖、返回键也不归这一层；拖到一半变成不可用时归位到 [visible] 对应的位置。
 * - [onOpen]、[onDismiss]：松手后的甩动正常放完、停的位置和 [visible] 不一致时调用（手势打开或收起）；点聊天页遮罩、按返回也调用 [onDismiss]。
 * - [pane]：侧栏槽位，拿到侧栏宽、是否露出，和必须加在根节点上的 modifier（收起时屏蔽焦点和读屏）。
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
    pane: @Composable (width: Dp, isRevealed: Boolean, modifier: Modifier) -> Unit,
    content: @Composable () -> Unit,
) {
    Scaffold(
        modifier = modifier,
        containerColor = Color.Transparent,
        contentWindowInsets = WindowInsets(0),
    ) { _ ->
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

@Composable
private fun SidePaneDrawer(
    visible: Boolean,
    backHandlerEnabled: Boolean,
    onOpen: () -> Unit,
    onDismiss: () -> Unit,
    paneWidth: Dp,
    pane: @Composable (width: Dp, isRevealed: Boolean, modifier: Modifier) -> Unit,
    content: @Composable () -> Unit,
) {
    val drawer = remember { PaneDrawerState(initiallyOpen = visible) }
    val paneWidthPx = with(LocalDensity.current) { paneWidth.roundToPx() }
    val lifecycle by LocalLifecycleOwner.current.lifecycle.currentStateAsState()
    val dragEnabled = backHandlerEnabled && lifecycle.isAtLeast(Lifecycle.State.RESUMED)
    val releaseFocus = rememberReleaseFocus()
    val dismiss = rememberDismiss(drawer, visible, onDismiss, releaseFocus)
    val report = rememberReportStop(visible, onOpen, onDismiss, releaseFocus)

    SyncWithVisible(drawer, visible, paneWidthPx, dragEnabled, releaseFocus)
    val revealed = drawer.revealed
    // 先于侧栏注册：侧栏里后注册的返回处理（比如清搜索）优先；只在露出且可拖时启用，不和盖在上面的页面抢返回
    BackHandler(enabled = revealed && dragEnabled, onBack = dismiss)

    val backdrop = rememberPageBackdrop()
    val recording = rememberBlurRecording(drawer, visible)
    val indicatorsActive = LocalIndicatorsActive.current
    RecordedArea(drawer, backdrop, recording, Modifier.fillMaxSize().clipToBounds()) {
        PaneDrawerLayout(
            drawer = drawer,
            paneWidthPx = paneWidthPx,
            paneColor = paneBaseColor(),
            stageColor = baseSurfaceColor(),
            dark = MiuixTheme.colorScheme.isDark,
            modifier =
                Modifier.fillMaxSize()
                    .anchoredDraggable(
                        state = drawer.anchored,
                        reverseDirection = false,
                        orientation = Orientation.Horizontal,
                        enabled = dragEnabled,
                        interactionSource = drawer.interactions,
                        flingBehavior = rememberTrackedFling(drawer, report),
                    ),
            pane = {
                PageBlurHost(backdrop) {
                    CompositionLocalProvider(
                        LocalIndicatorsActive provides (indicatorsActive && revealed),
                    ) {
                        pane(paneWidth, revealed, Modifier.shieldedWhen(!revealed))
                    }
                }
            },
            content = { ChatStage(revealed, dismiss, content) },
        )
    }
}

/** 聊天页槽位：侧栏露出时屏蔽焦点和读屏，并盖一层点一下就收起侧栏的点击区。 */
@Composable
private fun ChatStage(revealed: Boolean, dismiss: () -> Unit, content: @Composable () -> Unit) {
    Box(Modifier.fillMaxSize()) {
        Box(Modifier.fillMaxSize().shieldedWhen(revealed)) { content() }
        if (revealed) {
            Box(
                Modifier.fillMaxSize()
                    .clickable(
                        interactionSource = null,
                        indication = null,
                        onClickLabel = Strings.commonClose(),
                        onClick = dismiss,
                    ),
            )
        }
    }
}

/** [shielded] 时这一块焦点进不去、读屏整体跳过。 */
private fun Modifier.shieldedWhen(shielded: Boolean): Modifier =
    if (shielded) {
        clearAndSetSemantics {}.focusProperties { onEnter = { cancelFocusChange() } }.focusGroup()
    } else {
        this
    }

/** 松手后的甩动：越过一半或速度够快去下一个停靠点；正常放完时把停下的停靠点交给 [report]。 */
@Composable
private fun rememberTrackedFling(
    drawer: PaneDrawerState,
    report: (PaneStop) -> Unit,
): FlingBehavior {
    val base =
        AnchoredDraggableDefaults.flingBehavior(drawer.anchored, animationSpec = PaneSettleSpec)
    return remember(drawer, base, report) { drawer.trackFling(base, report) }
}

/**
 * 手势停下的停靠点和 [visible] 比：停在打开处而 visible 为假，调用 [onOpen]；停在收起处而 visible 为真，先收起键盘再调用 [onDismiss]。
 * 一致时什么都不做。返回的函数在组合之间不变，总是按最新的 visible 和回调判断。
 */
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

/** 清除焦点并收起软键盘。 */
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

/**
 * 收起操作（按返回、点聊天页遮罩）：触感反馈并收起键盘；[visible] 为真时交给调用方 [onDismiss]，侧栏随 visible
 * 变化收起；已经是假（侧栏只是被拖出来一部分）时直接归位。
 */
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

/**
 * 抽屉跟着 [visible] 走（手势停下后反过来通知调用方的那一半在 [rememberReportStop]）：
 * - visible、侧栏宽、拖动可用性任一变化，都检查一遍，没停在 visible 对应的停靠点上就归位过去。归位本来就按 visible 走，不用上报。
 * - 侧栏一露出、或 visible 变假而侧栏还露着时，清除焦点、收起键盘。
 * - 每次拖动结束给一次触感反馈。
 */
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
    // 拖动被禁用时手指可能还按着：归位要压过还没结束的拖动和松手后的甩动，不然会被它们打断而停在半路或错的一边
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

/** 录制在不需要后还保留这么久，让菜单和对话框的退场动画还有背景可模糊。 */
private const val RecordingLingerMs = 450L

/**
 * 侧栏和聊天页要不要录进页面背景图：visible 为真、侧栏露出或正在拖动时录；三者都不成立后再等 450ms（乘系统动画倍率，倍率为 0 立即停）。 平时侧栏收着时不录，
 * 免得把已经有自己背景图的聊天页再全屏录一遍。
 */
@Composable
private fun rememberBlurRecording(drawer: PaneDrawerState, visible: Boolean): State<Boolean> {
    val wanted = rememberUpdatedState(visible)
    val recording = remember { mutableStateOf(visible || drawer.revealed) }
    LaunchedEffect(drawer) {
        snapshotFlow { wanted.value || drawer.revealed || drawer.dragging }
            .collectLatest { want ->
                if (!want) scaledDelay(RecordingLingerMs)
                recording.value = want
            }
    }
    return recording
}

/** 录制范围。开关录制或静止冻结变化只让这一层重组，里面的两个槽位不跟着重组。 */
@Composable
private fun RecordedArea(
    drawer: PaneDrawerState,
    backdrop: PageLayerBackdrop?,
    recording: State<Boolean>,
    modifier: Modifier,
    content: @Composable () -> Unit,
) {
    val activeBackdrop = backdrop.takeIf { recording.value }
    val interaction = remember { BlurInteractionTracker() }
    val frozen =
        rememberStaticBlurFrozen(
            backdrop = activeBackdrop,
            interaction = interaction,
            blocked = { drawer.dragging || drawer.anchored.isAnimationRunning },
            extraKey = { paneOffsetKey(drawer) },
        )
    Box(
        modifier.trackBlurInteraction(interaction).pageBlurSource(activeBackdrop, frozen = frozen),
    ) {
        content()
    }
}

private fun paneOffsetKey(drawer: PaneDrawerState): Int {
    val offset = drawer.anchored.offset
    return if (offset.isFinite()) offset.roundToInt() else 0
}
