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
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ZetaControlSize
import com.dzshzx.zeta.ui.components.ZetaIconSize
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
 * 单图标按钮：[elevated] 时渲染轻量半透明陶瓷圆钮（[SolidCircleButton]），否则走原生 `IconButton`。 保留 [disabledButton] 薄壳弥补上游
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

@Composable
private fun HoldDownEffect(interaction: MutableInteractionSource, active: Boolean) {
    if (!active) return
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

/** 轻量半透明陶瓷圆钮（顶栏与聊天底栏圆钮共用）。 */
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
    HoldDownEffect(interaction, active && holdDownState)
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
        modifier.size(size).solidCapsule().then(click),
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

internal val ComposerActionCircle = ZetaControlSize.Md

/** 平图标按钮视觉尺寸档位；紧凑按钮按 [box] 尺寸布局与命中。 */
enum class IconButtonSize(val box: Dp, val icon: Dp) {
    Mini(22.dp, ZetaIconSize.Sm),
    Small(30.dp, ZetaIconSize.Md),
    Medium(ZetaControlSize.Md, ZetaIconSize.Xl),
    Large(ZetaControlSize.Lg, ZetaIconSize.Xxl);

    val inset: Dp
        get() = (box - icon) / 2
}

/**
 * 平的图标按钮（不画成玻璃圆钮）：视觉与触控按 [size] 档位保持紧凑，平时无底色。[selected] 是开关打开的样子：中性淡底（[tonalFill]）、默认正文色图标，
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
    onClick: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val visualFill = if (selected) colors.tonalFill else backgroundColor
    val iconTint =
        if (!enabled) colors.disabledOnSurface else if (selected) colors.onBackground else tint
    val interaction = remember { MutableInteractionSource() }
    HoldDownEffect(interaction, holdDownState && enabled)
    Box(
        modifier =
            modifier
                .size(size.box)
                .clip(CircleShape)
                .then(
                    if (visualFill != Color.Unspecified) {
                        Modifier.background(visualFill, CircleShape)
                    } else {
                        Modifier
                    },
                )
                .then(
                    if (enabled) {
                        Modifier.clickable(
                            interactionSource = interaction,
                            indication = LocalIndication.current,
                            role = Role.Button,
                            onClick = onClick,
                        )
                    } else {
                        Modifier.disabledButton(active = false)
                    },
                ),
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
) {
    val context = LocalContext.current
    val (copied, markCopied) = rememberCopiedFeedback(text)
    FlatIconButton(
        icon = if (copied) MiuixSymbolIcons.Ok else icon,
        contentDescription = if (copied) Strings.commonCopied() else contentDescription,
        size = size,
        modifier = modifier,
        tint = if (copied) MiuixTheme.colorScheme.primary else tint,
    ) {
        copyText(context, clipLabel, text)
        markCopied()
    }
}
