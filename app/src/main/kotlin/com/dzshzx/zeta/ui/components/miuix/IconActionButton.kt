package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.LocalIndication
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.indication
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.PressInteraction
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.tonalFill
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.delay
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.IconButton
import top.yukonga.miuix.kmp.basic.IconButtonDefaults
import top.yukonga.miuix.kmp.theme.MiuixTheme

val LocalInFloatingBar = staticCompositionLocalOf { false }

/**
 * 单图标按钮：[elevated] 时渲染 B2 纯实色圆钮（[SolidCircleButton]），否则走原生 `IconButton`。 保留 [disabledButton] 薄壳弥补上游
 * `IconButton` 禁用态穿透与丢语义缺陷（Bug #1）。
 */
@Composable
fun IconActionButton(
    icon: ImageVector,
    contentDescription: String,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    busy: Boolean = false,
    holdDownState: Boolean = false,
    backgroundColor: Color = Color.Unspecified,
    minWidth: Dp = IconButtonDefaults.MinWidth,
    minHeight: Dp = IconButtonDefaults.MinHeight,
    cornerRadius: Dp = IconButtonDefaults.CornerRadius,
    iconModifier: Modifier = Modifier,
    tint: Color = MiuixTheme.colorScheme.onBackground,
    elevated: Boolean = LocalInFloatingBar.current,
    onClick: () -> Unit,
) {
    val active = enabled && !busy
    val iconTint = if (active) tint else MiuixTheme.colorScheme.disabledOnSurface
    val content: @Composable () -> Unit = {
        if (busy) {
            LoadingSpinner(color = MiuixTheme.colorScheme.primary)
        } else {
            Icon(
                imageVector = icon,
                contentDescription = contentDescription,
                modifier =
                    if (elevated) Modifier.size(IconButtonSize.Large.icon).then(iconModifier)
                    else iconModifier,
                tint = iconTint,
            )
        }
    }
    if (elevated) {
        SolidCircleButton(
            onClick,
            modifier,
            active,
            busy,
            contentDescription,
            holdDownState,
            content = content,
        )
        return
    }
    IconButton(
        onClick = onClick,
        modifier = modifier.disabledButton(active, busy, contentDescription),
        enabled = active,
        holdDownState = holdDownState,
        backgroundColor = backgroundColor,
        cornerRadius = cornerRadius,
        minHeight = minHeight,
        minWidth = minWidth,
        content = content,
    )
}

/** B2 纯实色圆钮（顶栏与聊天底栏圆钮共用）。 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun SolidCircleButton(
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    busy: Boolean = false,
    busyLabel: String = "",
    holdDownState: Boolean = false,
    size: Dp = FloatingPillHeight,
    onLongClick: (() -> Unit)? = null,
    content: @Composable () -> Unit,
) {
    val active = enabled && !busy
    val interaction = remember { MutableInteractionSource() }
    if (active && holdDownState) {
        LaunchedEffect(interaction) {
            val press = PressInteraction.Press(Offset.Zero)
            interaction.emit(press)
            try {
                awaitCancellation()
            } finally {
                interaction.tryEmit(PressInteraction.Release(press))
            }
        }
    }
    val click =
        when {
            !active -> Modifier.disabledButton(active = false, busy = busy, label = busyLabel)
            onLongClick != null ->
                Modifier.combinedClickable(
                    interaction,
                    LocalIndication.current,
                    role = Role.Button,
                    onLongClick = onLongClick,
                    onClick = onClick,
                )
            else ->
                Modifier.clickable(
                    interaction,
                    LocalIndication.current,
                    role = Role.Button,
                    onClick = onClick,
                )
        }
    Box(
        modifier.size(size).clip(CircleShape).solidCapsule().then(click),
        contentAlignment = Alignment.Center,
    ) {
        content()
    }
}

internal fun Modifier.disabledButton(
    active: Boolean,
    busy: Boolean = false,
    label: String = "",
): Modifier =
    if (active) this
    else
        pointerInput(Unit) { detectTapGestures {} }
            .semantics(mergeDescendants = true) {
                role = Role.Button
                disabled()
                if (busy) contentDescription = label
            }

internal val ComposerActionCircle = 32.dp

/** 平图标按钮视觉尺寸档位；仅走 `clickable` + `minimumInteractiveComponentSize` 才会把热区补足至 48dp。 */
enum class IconButtonSize(val box: Dp, val icon: Dp) {
    Mini(22.dp, 14.dp),
    Small(30.dp, 16.dp),
    Medium(36.dp, 20.dp),
    Large(40.dp, 24.dp);

    val inset: Dp
        get() = (box - icon) / 2
}

/** 无障碍与触控最小目标尺寸（48dp）。 */
internal val MinTouchTarget = 48.dp

/**
 * 透明外扩热区容器：外层仅向父容器报告视觉占位尺寸（[visualWidth] × [visualHeight]）， 交互与语义节点（[interactiveModifier]）至少按
 * `48×48dp` 测量放置； 当按钮贴近裁剪卡片顶部（如 `pageBlock()`/`nestedBlock()` 头部）时，指定 [maxTopBleed]
 * 限制向上溢出量并反向偏移视觉内容， 使视觉图标 100% 停在原像素，同时 `48×48dp` 触控与无障碍边界完整落在裁剪框内部零截断。
 */
@Composable
internal fun TransparentTouchTargetBox(
    visualWidth: Dp,
    visualHeight: Dp,
    interactiveModifier: Modifier,
    modifier: Modifier = Modifier,
    maxTopBleed: Dp = Dp.Unspecified,
    minTouchSize: Dp = MinTouchTarget,
    content: @Composable BoxScope.() -> Unit,
) {
    val touchSize = maxOf(minTouchSize, visualWidth, visualHeight)
    val visualShiftY =
        if (maxTopBleed == Dp.Unspecified) {
            0.dp
        } else {
            val centeredBleed = ((touchSize - visualHeight) / 2).coerceAtLeast(0.dp)
            val actualBleed = minOf(centeredBleed, maxTopBleed.coerceAtLeast(0.dp))
            actualBleed - centeredBleed
        }
    Box(
        modifier =
            modifier
                .layout { measurable, constraints ->
                    val minTouchPx = touchSize.roundToPx()
                    val childConstraints =
                        constraints.copy(
                            minWidth = maxOf(constraints.minWidth, minTouchPx),
                            minHeight = maxOf(constraints.minHeight, minTouchPx),
                            maxWidth =
                                if (constraints.hasBoundedWidth) {
                                    maxOf(constraints.maxWidth, minTouchPx)
                                } else {
                                    constraints.maxWidth
                                },
                            maxHeight =
                                if (constraints.hasBoundedHeight) {
                                    maxOf(constraints.maxHeight, minTouchPx)
                                } else {
                                    constraints.maxHeight
                                },
                        )
                    val placeable = measurable.measure(childConstraints)
                    val reportW =
                        visualWidth.roundToPx().coerceIn(constraints.minWidth, constraints.maxWidth)
                    val reportH =
                        visualHeight
                            .roundToPx()
                            .coerceIn(constraints.minHeight, constraints.maxHeight)
                    val centeredY = (reportH - placeable.height) / 2
                    val placeY =
                        if (maxTopBleed != Dp.Unspecified) {
                            centeredY.coerceAtLeast(-maxTopBleed.roundToPx())
                        } else {
                            centeredY
                        }
                    layout(reportW, reportH) {
                        placeable.placeRelative((reportW - placeable.width) / 2, placeY)
                    }
                }
                .then(interactiveModifier),
        contentAlignment = Alignment.Center,
    ) {
        if (visualShiftY != 0.dp) {
            Box(
                Modifier.offset(y = visualShiftY),
                contentAlignment = Alignment.Center,
                content = content,
            )
        } else {
            content()
        }
    }
}

/**
 * 仅在垂直方向透明外扩至至少 `48dp`：适用于横向已达 `>= 48dp` 的单行胶囊或操作条按钮， 先用 `minIntrinsicHeight`
 * 读取视觉内容真实高度（自适应大字号增高），向父行仅报告视觉高度不撑胖单行条， 同时让后续交互与语义节点保持 `>= 48dp` 高度并居中对齐。
 */
internal fun Modifier.transparentTouchHeight(
    visualMinHeight: Dp,
    minTouchHeight: Dp = MinTouchTarget,
): Modifier = layout { measurable, constraints ->
    val minTouchPx = minTouchHeight.roundToPx()
    val childConstraints =
        constraints.copy(
            minHeight = maxOf(constraints.minHeight, minTouchPx),
            maxHeight =
                if (constraints.hasBoundedHeight) maxOf(constraints.maxHeight, minTouchPx)
                else constraints.maxHeight,
        )
    val placeable = measurable.measure(childConstraints)
    val visualH =
        maxOf(
            visualMinHeight.roundToPx(),
            measurable.minIntrinsicHeight(placeable.width),
        )
    val reportH =
        visualH
            .coerceAtMost(placeable.height)
            .coerceIn(constraints.minHeight, constraints.maxHeight)
    layout(placeable.width, reportH) {
        placeable.placeRelative(0, (reportH - placeable.height) / 2)
    }
}

/**
 * 配合横向滚动条容器（如 [FilterPillRow]）的上下 `padding(vertical = extraVerticalEachSide)` 使用：
 * 内层滚动容器因增加上下留白而自然撑高至 `>= 48dp`（避免 `horizontalScroll` 裁切内部 `48dp` 触控热区），
 * 外层按等量差值回收布局高度并居中放置，零视觉位移且不调用 `minIntrinsicHeight`（避免触碰 `ScrollState` 状态写入）。
 */
internal fun Modifier.transparentHorizontalScrollTouchBleed(
    extraVerticalEachSide: Dp = 8.dp,
): Modifier = layout { measurable, constraints ->
    val extraTotalPx = extraVerticalEachSide.roundToPx() * 2
    val childConstraints =
        constraints.copy(
            minHeight = constraints.minHeight + extraTotalPx,
            maxHeight =
                if (constraints.hasBoundedHeight) constraints.maxHeight + extraTotalPx
                else constraints.maxHeight,
        )
    val placeable = measurable.measure(childConstraints)
    val reportH =
        (placeable.height - extraTotalPx)
            .coerceAtLeast(0)
            .coerceIn(constraints.minHeight, constraints.maxHeight)
    layout(placeable.width, reportH) {
        placeable.placeRelative(0, (reportH - placeable.height) / 2)
    }
}

/**
 * 平的图标按钮（不画成玻璃圆钮）：视觉按压圆严格保持 [size] 档位，平时无底色；外层经 [TransparentTouchTargetBox] 将实际触控与无障碍边界透明外扩至至少
 * `48×48dp` 而不改变视觉占位。[selected] 是开关打开的样子：中性淡底（[tonalFill]）、默认正文色图标，
 * 全应用的「开启态」都是这一种。[backgroundColor] 只给需要常驻底色才看得清的位置（盖在图片上、悬浮胶囊上）。
 */
@Composable
fun FlatIconButton(
    icon: ImageVector,
    contentDescription: String,
    size: IconButtonSize,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    selected: Boolean = false,
    holdDownState: Boolean = false,
    backgroundColor: Color = Color.Unspecified,
    iconModifier: Modifier = Modifier,
    tint: Color = MiuixTheme.colorScheme.onBackground,
    maxTopBleed: Dp = Dp.Unspecified,
    onClick: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val visualFill = if (selected) colors.tonalFill else backgroundColor
    val iconTint =
        if (!enabled) colors.disabledOnSurface else if (selected) colors.onBackground else tint
    val interaction = remember { MutableInteractionSource() }
    if (holdDownState && enabled) {
        LaunchedEffect(interaction) {
            val press = PressInteraction.Press(Offset.Zero)
            interaction.emit(press)
            try {
                awaitCancellation()
            } finally {
                interaction.tryEmit(PressInteraction.Release(press))
            }
        }
    }
    TransparentTouchTargetBox(
        visualWidth = size.box,
        visualHeight = size.box,
        modifier = modifier,
        maxTopBleed = maxTopBleed,
        interactiveModifier =
            if (enabled) {
                Modifier.clickable(
                    interactionSource = interaction,
                    indication = null,
                    role = Role.Button,
                    onClick = onClick,
                )
            } else {
                Modifier.disabledButton(active = false)
            },
    ) {
        Box(
            modifier =
                Modifier.size(size.box)
                    .clip(CircleShape)
                    .then(
                        if (visualFill != Color.Unspecified) {
                            Modifier.background(visualFill, CircleShape)
                        } else {
                            Modifier
                        },
                    )
                    .indication(interaction, LocalIndication.current),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = icon,
                contentDescription = contentDescription,
                modifier = Modifier.size(size.icon).then(iconModifier),
                tint = iconTint,
            )
        }
    }
}

@Composable
internal fun rememberCopiedFeedback(key: Any?): Pair<Boolean, () -> Unit> {
    var copied by remember(key) { mutableStateOf(false) }
    LaunchedEffect(copied) {
        if (copied) {
            delay(1_500L)
            copied = false
        }
    }
    return copied to { copied = true }
}

@Composable
fun CopyIconButton(
    text: String,
    size: IconButtonSize,
    tint: Color,
    modifier: Modifier = Modifier,
    contentDescription: String = Strings.commonCopy(),
    icon: ImageVector = MiuixSymbolIcons.Copy,
    clipLabel: String = "text",
    maxTopBleed: Dp = Dp.Unspecified,
) {
    val context = LocalContext.current
    val (copied, markCopied) = rememberCopiedFeedback(text)
    FlatIconButton(
        icon = if (copied) MiuixSymbolIcons.Ok else icon,
        contentDescription = if (copied) Strings.commonCopied() else contentDescription,
        size = size,
        modifier = modifier,
        tint = if (copied) MiuixTheme.colorScheme.primary else tint,
        maxTopBleed = maxTopBleed,
    ) {
        copyText(context, clipLabel, text)
        markCopied()
    }
}
