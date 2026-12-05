package com.dzshzx.zeta.ui.overlay

import android.content.Context
import android.view.accessibility.AccessibilityManager
import android.window.OnBackInvokedCallback
import android.window.OnBackInvokedDispatcher
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animate
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.ScrollState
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
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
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
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.paneTitle
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.Velocity
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.ResultCardPolicy
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.floatSurface
import com.dzshzx.zeta.ui.components.overflowFade
import com.dzshzx.zeta.ui.components.statusColor
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.StaticMarkdown
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.layout.BottomSheetDefaults
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 一轮结束后的结果卡片（照 Eta，外观按 Miuix 的底部面板）：屏幕底部浮起的圆角面板，顶部抓手提示可以下滑关掉， 中间是这一轮的回答（Markdown，卡片最高
 * [maxHeight]，正文超出可以滚动，底部渐隐提示还有），最下面“完成”和“回到对话”。
 *
 * 关掉的途径：往下拖（抓手、标题、按钮这几处直接拖；正文滚到顶再往下拉）、系统返回、“完成”、
 * 一段时间没碰（[ResultCardPolicy.idleDismissMs]，按着、滚动、拖动时不算）。自己关掉时调 [onDismiss]； [visible] 变成
 * false（或自己关掉）时往下滑出，放完调 [onExitSettled]。[bottomInset] 是导航条的高度，卡片留在它上面。 [onHeight]
 * 报告卡片连同四周留白本来有多高（像素，不受外面高度限制）：悬浮窗口按它定高度， 因为 ZetaTheme 把内容放在 fillMaxSize 的 Box 里，WRAP_CONTENT
 * 的窗口会被撑满整屏。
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
    maxHeight: Dp = Dp.Unspecified,
    bottomInset: Dp = 0.dp,
    onExitSettled: () -> Unit = {},
    onHeight: (Int) -> Unit = {},
) {
    val density = LocalDensity.current
    val scope = rememberCoroutineScope()
    val dismissed = rememberUpdatedState(onDismiss)
    // 用户自己关掉的（下滑、返回、按钮、超时）：马上放退场，不等外面回话
    var leaving by remember { mutableStateOf(false) }
    val shown = visible && !leaving
    fun dismiss() {
        if (leaving) return
        leaving = true
        dismissed.value()
    }

    val visibility = remember { MutableTransitionState(false) }
    LaunchedEffect(shown) { visibility.targetState = shown }
    val exited = rememberUpdatedState(onExitSettled)
    LaunchedEffect(visibility) {
        snapshotFlow { visibility.isIdle && !visibility.currentState && !visibility.targetState }
            .collect { if (it) exited.value() }
    }

    // 往下拖了多少（像素，不往上走）。只在绘制层用，拖动时不重新布局
    val currentDensity = rememberUpdatedState(density)
    val card = remember { CardDrag(scope, currentDensity, onDismiss = ::dismiss) }
    val drag = rememberDraggableState { delta ->
        card.offset = (card.offset + delta).coerceAtLeast(0f)
    }

    // 一段时间没碰就收起：按着、滚动、拖着时不计时，每次松手重新计时；时长跟随系统无障碍超时设置
    val context = LocalContext.current
    val scroll = rememberScrollState()
    var touching by remember { mutableStateOf(false) }
    var releases by remember { mutableIntStateOf(0) }
    val dragged by remember { derivedStateOf { card.offset > 0f } }
    val interacting = touching || scroll.isScrollInProgress || dragged
    val idleMs =
        remember(text, context) {
            recommendedResultCardTimeoutMs(context, ResultCardPolicy.idleDismissMs(text))
        }
    LaunchedEffect(shown, interacting, releases, idleMs) {
        if (!shown || interacting) return@LaunchedEffect
        delay(idleMs)
        dismiss()
    }

    // 系统返回关掉卡片（targetSdk 37 走 OnBackInvokedCallback；窗口可获焦点才收得到）
    DismissOnBack(shown) { dismiss() }

    // 滑出时连卡片下面的空隙一起滑出屏幕
    val below = with(density) { (CardMargin + bottomInset).roundToPx() }
    Box(
        modifier =
            modifier
                .fillMaxWidth()
                .wrapContentHeight(align = Alignment.Bottom, unbounded = true)
                .onSizeChanged { onHeight(it.height) }
                .padding(
                    start = CardMargin,
                    end = CardMargin,
                    top = ShadowRoom,
                    bottom = CardMargin + bottomInset,
                ),
        contentAlignment = Alignment.BottomCenter,
    ) {
        AnimatedVisibility(
            visibleState = visibility,
            enter =
                slideInVertically(
                    spring(dampingRatio = 0.86f, stiffness = Spring.StiffnessMediumLow),
                ) {
                    it + below
                } + fadeIn(tween(160)),
            exit = slideOutVertically(tween(220)) { it + below } + fadeOut(tween(200)),
        ) {
            ResultPanel(
                failed = failed,
                maxHeight = maxHeight,
                card = card,
                drag = drag,
                // 只看不拦：手指按着时不计时
                onPress = { touching = true },
                onRelease = {
                    touching = false
                    releases++
                },
            ) {
                DragHandle()
                Header(title, failed)
                ResultText(text, scroll)
                ResultButtons(onDone = ::dismiss) {
                    onOpen()
                    dismiss()
                }
            }
        }
    }
}

/**
 * 卡片往下拖的位移（像素，不往上走），和松手后的去留：拖得够远或甩得够快就 [onDismiss]，否则弹回去。 [nested]
 * 让正文滚到顶还往下拉时拖卡片；卡片已经被拖下来时往上推，先把卡片推回去再滚正文。
 */
@Stable
private class CardDrag(
    private val scope: CoroutineScope,
    private val density: State<Density>,
    private val onDismiss: () -> Unit,
) {
    var offset by mutableFloatStateOf(0f)
    private var settleJob by mutableStateOf<Job?>(null)

    fun cancelSettle() {
        settleJob?.cancel()
    }

    fun settle(velocity: Float) {
        val far = offset > with(density.value) { DismissDistance.toPx() }
        val flung = velocity > with(density.value) { DismissVelocity.toPx() }
        if (far || flung) {
            onDismiss()
            return
        }
        settleJob?.cancel()
        settleJob = scope.launch {
            animate(
                offset,
                0f,
                velocity,
                spring(Spring.DampingRatioNoBouncy, Spring.StiffnessMedium),
            ) { value, _ ->
                offset = value
            }
        }
    }

    val nested =
        object : NestedScrollConnection {
            override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
                if (available.y >= 0f || offset <= 0f) return Offset.Zero
                val used = maxOf(available.y, -offset)
                offset += used
                return Offset(0f, used)
            }

            override fun onPostScroll(
                consumed: Offset,
                available: Offset,
                source: NestedScrollSource,
            ): Offset {
                if (available.y <= 0f || source != NestedScrollSource.UserInput) return Offset.Zero
                settleJob?.cancel()
                offset += available.y
                return Offset(0f, available.y)
            }

            override suspend fun onPreFling(available: Velocity): Velocity {
                if (offset <= 0f) return Velocity.Zero
                settle(available.y)
                return available
            }
        }
}

/** 系统返回时调 [onBack]（targetSdk 37 走 OnBackInvokedCallback；窗口可获焦点才收得到）。 */
@Composable
private fun DismissOnBack(enabled: Boolean, onBack: () -> Unit) {
    val view = LocalView.current
    DisposableEffect(view, enabled) {
        if (!enabled) return@DisposableEffect onDispose {}
        val dispatcher = view.findOnBackInvokedDispatcher()
        val callback = OnBackInvokedCallback { onBack() }
        dispatcher?.registerOnBackInvokedCallback(
            OnBackInvokedDispatcher.PRIORITY_OVERLAY,
            callback,
        )
        onDispose { dispatcher?.unregisterOnBackInvokedCallback(callback) }
    }
}

/** 卡片面板：浮层底色、阴影和描边，跟着 [card] 往下挪；能拖动，手指按下、全部抬起时报给 [onPress]、[onRelease]。 */
@Composable
private fun ResultPanel(
    failed: Boolean,
    maxHeight: Dp,
    card: CardDrag,
    drag: DraggableState,
    onPress: () -> Unit,
    onRelease: () -> Unit,
    content: @Composable ColumnScope.() -> Unit,
) {
    val shape = SquircleShape(CardCorner)
    Column(
        modifier =
            Modifier.widthIn(max = BottomSheetDefaults.maxWidth)
                .fillMaxWidth()
                .heightIn(max = maxHeight)
                .graphicsLayer { translationY = card.offset }
                .floatSurface(shape, elevation = 16.dp)
                .semantics {
                    paneTitle =
                        if (failed) Strings.overlayResultFailed()
                        else Strings.overlayPhaseFinished()
                }
                .pointerInput(Unit) { watchTouches(onPress, onRelease) }
                .nestedScroll(card.nested)
                .draggable(
                    state = drag,
                    orientation = Orientation.Vertical,
                    onDragStarted = { card.cancelSettle() },
                    onDragStopped = { velocity -> card.settle(velocity) },
                ),
    ) {
        content()
    }
}

/** 只看不拦：每次手指按下调 [onPress]，全部抬起（或手势被打断）调 [onRelease]。 */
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

/** 回答正文，超出卡片高度时可以滚动，底部渐隐提示还有。 */
@Composable
private fun ColumnScope.ResultText(text: String, scroll: ScrollState) {
    StaticMarkdown(
        content = text,
        tone = MarkdownTone.Answer,
        modifier =
            Modifier.weight(1f, fill = false)
                .fillMaxWidth()
                .overflowFade(scroll, Orientation.Vertical)
                .verticalScroll(scroll)
                .padding(
                    start = ContentPadding,
                    end = ContentPadding,
                    top = 8.dp,
                    bottom = 12.dp,
                ),
    )
}

/** 最下面的“完成”和“回到对话”。 */
@Composable
private fun ResultButtons(onDone: () -> Unit, onOpen: () -> Unit) {
    ButtonBar(
        ButtonBarAction(Strings.commonDone(), onClick = onDone),
        ButtonBarAction(
            Strings.overlayBackToConversation(),
            role = ButtonRole.Primary,
            onClick = onOpen,
        ),
        modifier =
            Modifier.padding(
                start = ContentPadding,
                end = ContentPadding,
                top = 4.dp,
                bottom = 20.dp,
            ),
    )
}

/** 面板的抓手（照 Miuix 的底部面板）：24dp 高的一条，正中一根 45×4dp、2dp 圆角的短条。 */
@Composable
private fun DragHandle() {
    val color = BottomSheetDefaults.dragHandleColor()
    Box(
        Modifier.fillMaxWidth().height(24.dp).drawBehind {
            val width = 45.dp.toPx()
            val height = 4.dp.toPx()
            val radius = 2.dp.toPx()
            drawRoundRect(
                color = color,
                topLeft = Offset((size.width - width) / 2f, (size.height - height) / 2f),
                size = Size(width, height),
                cornerRadius = CornerRadius(radius, radius),
            )
        },
    )
}

/** 标题行：结果（已完成 / 出错了）和是哪个对话。 */
@Composable
private fun Header(title: String, failed: Boolean) {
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
                imageVector = if (failed) ZetaIcons.Warning else MiuixSymbolIcons.Ok,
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
        )
        if (title.isNotBlank()) {
            Spacer(Modifier.width(8.dp))
            Text(
                text = title,
                color = colors.onSurfaceVariantSummary,
                style = MiuixTheme.textStyles.footnote1,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false),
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

/** 卡片离屏幕左右、底边（导航条之上）的距离。 */
private val CardMargin = 12.dp

/** 卡片上方给阴影留的透明空间。 */
private val ShadowRoom = 16.dp

/** 卡片的圆角（Miuix 底部面板的圆角）。 */
private val CardCorner = BottomSheetDefaults.cornerRadius

/** 内容离卡片左右的距离。 */
private val ContentPadding = 20.dp

/** 往下拖超过这么远，或松手时往下甩得够快，就关掉；否则弹回去。 */
private val DismissDistance = 96.dp
private val DismissVelocity = 1_200.dp
