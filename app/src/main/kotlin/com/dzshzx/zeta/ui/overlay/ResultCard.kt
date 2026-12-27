package com.dzshzx.zeta.ui.overlay

import android.content.Context
import android.view.accessibility.AccessibilityManager
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.animation.core.VisibilityThreshold
import androidx.compose.animation.core.animate
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.DraggableState
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.draggable
import androidx.compose.foundation.gestures.rememberDraggableState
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
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.State
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.paneTitle
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.Velocity
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.ResultCardPolicy
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.FloatingOverlayVisibility
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.ZetaElevation
import com.dzshzx.zeta.ui.components.ZetaHandleSize
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.InPanelSurface
import com.dzshzx.zeta.ui.components.miuix.LabelPill
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.RowArrow
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.floatSurface
import com.dzshzx.zeta.ui.components.miuix.floatSurfaceColor
import com.dzshzx.zeta.ui.components.statusColor
import com.dzshzx.zeta.ui.markdown.LazyStaticMarkdown
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.layout.BottomSheetDefaults
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 一轮结束后的结果卡片（外观按 Miuix 的底部面板）：屏幕底部浮起的圆角面板，顶部抓手提示可以下滑关掉， 中间是这一轮的回答（Markdown，卡片最高
 * [maxHeight]，正文超出可以滚动，底部渐隐提示还有），最下面“完成”和“回到对话”。
 *
 * 关掉的途径：往下拖（抓手、标题、按钮这几处直接拖；正文滚到顶再往下拉）、“完成”、
 * 一段时间没碰（[ResultCardPolicy.idleDismissMs]，按着、滚动、拖动时不算）。窗口保持不可获焦点，不抢外部应用与胶囊焦点。自己关掉时调 [onDismiss]；
 * [visible] 变成 false（或自己关掉）时往下滑出，放完调 [onExitSettled]。[bottomInset] 是导航条的高度，卡片留在它上面。
 */
@Composable
internal fun ResultCard(
    title: String,
    text: String,
    failed: Boolean,
    visible: Boolean,
    onDismiss: () -> Unit,
    onOpen: () -> Unit,
    modifier: Modifier = Modifier,
    hasVirtualScreen: Boolean = false,
    onOpenScreen: () -> Unit = {},
    maxHeight: Dp = Dp.Unspecified,
    bottomInset: Dp = 0.dp,
    onExitSettled: () -> Unit = {},
) {
    val density = LocalDensity.current
    val scope = rememberCoroutineScope()
    val dismissed = rememberUpdatedState(onDismiss)
    val currentVisible = rememberUpdatedState(visible)
    var leaving by remember { mutableStateOf(false) }
    val shown = visible && !leaving
    fun isShown(): Boolean = currentVisible.value && !leaving
    fun dismiss() {
        if (!isShown()) return
        leaving = true
        dismissed.value()
    }
    fun openAndDismiss(action: () -> Unit) {
        if (!isShown()) return
        leaving = true
        action()
        dismissed.value()
    }

    val currentDensity = rememberUpdatedState(density)
    val card = remember {
        CardDrag(scope, currentDensity, enabled = ::isShown, onDismiss = ::dismiss)
    }
    LaunchedEffect(visible) {
        if (visible) {
            leaving = false
            card.reset()
        } else {
            card.cancelSettle()
        }
    }

    val visibility = remember { MutableTransitionState(false) }
    LaunchedEffect(shown) {
        visibility.targetState = shown
        if (!shown) card.cancelSettle()
    }
    val exited = rememberUpdatedState(onExitSettled)
    LaunchedEffect(visibility) {
        snapshotFlow { visibility.isIdle && !visibility.currentState && !visibility.targetState }
            .collect { if (it) exited.value() }
    }

    val drag = rememberDraggableState { delta ->
        if (!isShown()) return@rememberDraggableState
        card.offset = (card.offset + delta).coerceAtLeast(0f)
    }

    val context = LocalContext.current
    val listState = rememberLazyListState()
    var touching by remember { mutableStateOf(false) }
    var releases by remember { mutableIntStateOf(0) }
    val dragged by remember { derivedStateOf { card.offset > 0f } }
    val interacting = touching || listState.isScrollInProgress || dragged
    val idleMs =
        remember(text, context) {
            recommendedResultCardTimeoutMs(context, ResultCardPolicy.idleDismissMs(text))
        }
    LaunchedEffect(shown, interacting, releases, idleMs) {
        if (!shown || interacting) return@LaunchedEffect
        delay(idleMs)
        dismiss()
    }

    val below = with(density) { (CardMargin + bottomInset).roundToPx() }
    val verticalBleedPx = with(density) { (ShadowRoom + CardMargin).roundToPx() }
    Box(
        modifier =
            modifier
                .fillMaxWidth()
                .padding(
                    start = CardMargin,
                    end = CardMargin,
                    top = ShadowRoom,
                    bottom = CardMargin + bottomInset,
                ),
        contentAlignment = Alignment.BottomCenter,
    ) {
        FloatingOverlayVisibility(
            visibleState = visibility,
            enter =
                slideInVertically(ZetaMotion.spatialSnappy(IntOffset.VisibilityThreshold)) {
                    (it - verticalBleedPx).coerceAtLeast(0) + below
                } + fadeIn(ZetaMotion.effectsStandard()),
            exit =
                slideOutVertically(ZetaMotion.spatialSnappy(IntOffset.VisibilityThreshold)) {
                    (it - verticalBleedPx).coerceAtLeast(0) + below
                } + fadeOut(ZetaMotion.effectsStandard()),
            shadowBleed =
                PaddingValues(
                    start = CardMargin,
                    end = CardMargin,
                    top = ShadowRoom,
                    bottom = CardMargin,
                ),
            label = "result-card",
        ) {
            ResultPanel(
                failed = failed,
                shown = shown,
                maxHeight = maxHeight,
                card = card,
                drag = drag,
                onPress = { touching = true },
                onRelease = {
                    touching = false
                    releases++
                },
            ) {
                DragHandle()
                Header(
                    title = title,
                    failed = failed,
                    showBackToChat = hasVirtualScreen,
                    onBackToChat = { openAndDismiss(onOpen) },
                )
                ResultText(text, listState)
                ResultButtons(
                    hasVirtualScreen = hasVirtualScreen,
                    onDone = ::dismiss,
                    onOpen = { openAndDismiss(onOpen) },
                    onOpenScreen = { openAndDismiss(onOpenScreen) },
                )
            }
        }
    }
}

@Stable
private class CardDrag(
    private val scope: CoroutineScope,
    private val density: State<Density>,
    private val enabled: () -> Boolean,
    private val onDismiss: () -> Unit,
) {
    var offset by mutableFloatStateOf(0f)
    private var settleJob by mutableStateOf<Job?>(null)

    fun cancelSettle() {
        settleJob?.cancel()
        settleJob = null
    }

    fun reset() {
        cancelSettle()
        offset = 0f
    }

    fun settle(velocity: Float) {
        if (!enabled()) return
        val far = offset > with(density.value) { DismissDistance.toPx() }
        val flung = velocity > with(density.value) { DismissVelocity.toPx() }
        if (far || flung) {
            onDismiss()
            return
        }
        cancelSettle()
        settleJob = scope.launch {
            animate(
                offset,
                0f,
                velocity,
                ZetaMotion.SpatialSnappy,
            ) { value, _ ->
                offset = value
            }
        }
    }

    val nested =
        object : NestedScrollConnection {
            override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
                if (!enabled() || available.y >= 0f || offset <= 0f) return Offset.Zero
                val used = maxOf(available.y, -offset)
                offset += used
                return Offset(0f, used)
            }

            override fun onPostScroll(
                consumed: Offset,
                available: Offset,
                source: NestedScrollSource,
            ): Offset {
                if (!enabled() || available.y <= 0f || source != NestedScrollSource.UserInput) {
                    return Offset.Zero
                }
                cancelSettle()
                offset += available.y
                return Offset(0f, available.y)
            }

            override suspend fun onPreFling(available: Velocity): Velocity {
                if (!enabled() || offset <= 0f) return Velocity.Zero
                settle(available.y)
                return available
            }
        }
}

@Composable
private fun ResultPanel(
    failed: Boolean,
    shown: Boolean,
    maxHeight: Dp,
    card: CardDrag,
    drag: DraggableState,
    onPress: () -> Unit,
    onRelease: () -> Unit,
    content: @Composable ColumnScope.() -> Unit,
) {
    val currentPress by rememberUpdatedState(onPress)
    val currentRelease by rememberUpdatedState(onRelease)
    Column(
        modifier =
            Modifier.widthIn(max = BottomSheetDefaults.maxWidth)
                .fillMaxWidth()
                .heightIn(max = maxHeight)
                .graphicsLayer { translationY = card.offset }
                .floatSurface(ResultPanelShape, elevation = ZetaElevation.Overlay)
                .semantics {
                    paneTitle =
                        if (failed) Strings.overlayResultFailed()
                        else Strings.overlayPhaseFinished()
                }
                .pointerInput(shown) {
                    if (!shown) {
                        swallowAll()
                    } else {
                        watchTouches({ currentPress() }, { currentRelease() })
                    }
                }
                .nestedScroll(card.nested)
                .draggable(
                    state = drag,
                    orientation = Orientation.Vertical,
                    enabled = shown,
                    onDragStarted = { card.cancelSettle() },
                    onDragStopped = { velocity -> card.settle(velocity) },
                ),
    ) {
        content()
    }
}

private suspend fun PointerInputScope.swallowAll(): Unit = awaitPointerEventScope {
    while (true) {
        awaitPointerEvent(PointerEventPass.Initial).changes.forEach { it.consume() }
    }
}

private suspend fun PointerInputScope.watchTouches(onPress: () -> Unit, onRelease: () -> Unit) {
    awaitEachGesture {
        awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
        onPress()
        try {
            do {
                val event = awaitPointerEvent(PointerEventPass.Initial)
            } while (event.changes.any { it.pressed })
        } finally {
            onRelease()
        }
    }
}

@Composable
private fun ColumnScope.ResultText(text: String, listState: LazyListState) {
    val floatColor = floatSurfaceColor()
    LazyStaticMarkdown(
        content = text,
        tone = MarkdownTone.Answer,
        modifier = Modifier.weight(1f, fill = false).fillMaxWidth(),
        contentPadding =
            PaddingValues(
                start = ContentPadding,
                end = ContentPadding,
                top = 8.dp,
                bottom = 12.dp,
            ),
        listState = listState,
        selectable = false,
        fade = true,
        fadeColor = floatColor,
    )
}

@Composable
private fun ResultButtons(
    hasVirtualScreen: Boolean,
    onDone: () -> Unit,
    onOpen: () -> Unit,
    onOpenScreen: () -> Unit,
) {
    val primaryAction =
        if (hasVirtualScreen) {
            ButtonBarAction(
                Strings.overlayOpenScreen(),
                role = ButtonRole.Primary,
                onClick = onOpenScreen,
            )
        } else {
            ButtonBarAction(
                Strings.overlayBackToConversation(),
                role = ButtonRole.Primary,
                onClick = onOpen,
            )
        }
    InPanelSurface {
        ButtonBar(
            ButtonBarAction(Strings.commonDone(), onClick = onDone),
            primaryAction,
            modifier =
                Modifier.padding(
                    start = ContentPadding,
                    end = ContentPadding,
                    top = ZetaSpacing.Xs,
                    bottom = ContentPadding,
                ),
        )
    }
}

@Composable
private fun DragHandle() {
    val color = BottomSheetDefaults.dragHandleColor()
    Box(
        Modifier.fillMaxWidth().height(ZetaHandleSize.SlotHeight),
        contentAlignment = Alignment.Center,
    ) {
        Box(
            Modifier.size(width = ZetaHandleSize.Width, height = ZetaHandleSize.Height)
                .clip(CircleShape)
                .background(color),
        )
    }
}

@Composable
private fun Header(
    title: String,
    failed: Boolean,
    showBackToChat: Boolean = false,
    onBackToChat: () -> Unit = {},
) {
    val colors = MiuixTheme.colorScheme
    val accent = statusColor(if (failed) StatusTone.Error else StatusTone.Success)
    Row(
        modifier = Modifier.fillMaxWidth().padding(horizontal = ContentPadding),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            modifier =
                Modifier.size(22.dp).clip(CircleShape).background(accent.copy(alpha = 0.14f)),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = if (failed) MiuixSymbolIcons.Error1 else MiuixSymbolIcons.Ok,
                contentDescription = null,
                modifier = Modifier.size(14.dp),
                tint = accent,
            )
        }
        Spacer(Modifier.width(8.dp))
        Text(
            text = if (failed) Strings.overlayResultFailed() else Strings.overlayPhaseFinished(),
            color = colors.onBackground,
            style = MiuixTheme.textStyles.headline2,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier =
                Modifier.weight(1f, fill = false).semantics {
                    heading()
                    liveRegion = LiveRegionMode.Polite
                },
        )
        if (title.isNotBlank()) {
            Spacer(Modifier.width(8.dp))
            SmallNote(
                title,
                maxLines = 1,
                modifier = Modifier.weight(1f, fill = showBackToChat),
            )
        } else if (showBackToChat) {
            Spacer(Modifier.weight(1f))
        }
        if (showBackToChat) {
            Spacer(Modifier.width(8.dp))
            LabelPill(
                text = Strings.overlayBackToConversation(),
                onClick = onBackToChat,
                onClickLabel = Strings.overlayOpenInZeta(),
                trailing = { RowArrow(leadingGap = false) },
            )
        }
    }
}

/** 按系统无障碍超时设置调整悬浮结果卡的自动消失时长（包含文本与交互控件）。 */
internal fun recommendedResultCardTimeoutMs(context: Context, baseMs: Long): Long {
    val safeBase = baseMs.coerceAtLeast(0L)
    val baseInt = safeBase.coerceAtMost(Int.MAX_VALUE.toLong()).toInt()
    val manager = context.getSystemService(AccessibilityManager::class.java) ?: return safeBase
    val flags = AccessibilityManager.FLAG_CONTENT_TEXT or AccessibilityManager.FLAG_CONTENT_CONTROLS
    val recommended = runCatching {
        manager.getRecommendedTimeoutMillis(baseInt, flags)
    }
        .getOrNull()
    return recommended?.toLong()?.coerceAtLeast(safeBase) ?: safeBase
}

private val CardMargin = 12.dp

private val ShadowRoom = 16.dp

private val CardCorner = ZetaCorner.Sheet
private val ResultPanelShape = RoundedCornerShape(CardCorner)

private val ContentPadding = 16.dp

private val DismissDistance = 96.dp
private val DismissVelocity = 1_200.dp
