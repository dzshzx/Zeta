package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.tonalFill
import kotlinx.coroutines.delay
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.IconButton
import top.yukonga.miuix.kmp.basic.IconButtonDefaults
import top.yukonga.miuix.kmp.blur.Backdrop
import top.yukonga.miuix.kmp.glass.GlassIconButton
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 是否在玻璃顶栏的按钮槽里：玻璃顶栏给它的按钮槽提供 true，是 [IconActionButton] 的 glass 参数的默认值。 */
val LocalInGlassTopBar = staticCompositionLocalOf { false }

/** 玻璃顶栏里图标的大小（照 Eta 的 TopBarButtons.kt）。 */
private val GlassTopBarIconSize = 28.dp

/**
 * 只放一个图标的按钮（顶栏的新建、刷新，侧栏的圆钮，回到底部）；图标按钮都从它建，不在页面里各自写一份。[glass] 时画成 Miuix 的玻璃圆钮（在玻璃顶栏里默认如此， 见
 * [LocalInGlassTopBar]），否则是 Miuix 的 IconButton，参数照它原样转发；[tint] 是能点时图标的颜色。
 *
 * 不能点时图标换成禁用色，并补上按钮角色和不可用状态：Miuix 的 IconButton 不能点时不加 clickable，读屏只看到一张图片（`MiuixGapsTest`
 * 断言这个缺口还在，上游修好后删掉这段 semantics）。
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
    glass: Boolean = LocalInGlassTopBar.current,
    backdrop: Backdrop? = if (LocalInGlassTopBar.current) null else LocalPageBackdrop.current,
    onClick: () -> Unit,
) {
    val active = enabled && !busy
    val iconTint = if (active) tint else MiuixTheme.colorScheme.disabledOnSurface
    val content: @Composable () -> Unit = {
        IconActionContent(
            icon = icon,
            contentDescription = contentDescription,
            busy = busy,
            iconModifier = if (glass) Modifier.size(GlassTopBarIconSize) else iconModifier,
            iconTint = iconTint,
        )
    }
    if (glass) {
        GlassIconActionButton(
            modifier = modifier,
            contentDescription = contentDescription,
            active = active,
            backdrop = backdrop,
            onClick = onClick,
            content = content,
        )
        return
    }
    IconButton(
        onClick = onClick,
        modifier = modifier.disabledButtonSemantics(active, busy, contentDescription),
        enabled = active,
        holdDownState = holdDownState,
        backgroundColor = backgroundColor,
        cornerRadius = cornerRadius,
        minHeight = minHeight,
        minWidth = minWidth,
        content = content,
    )
}

private fun Modifier.disabledButtonSemantics(
    active: Boolean,
    busy: Boolean,
    label: String,
): Modifier =
    if (active) this
    else
        semantics(mergeDescendants = true) {
            role = Role.Button
            disabled()
            if (busy) contentDescription = label
        }

@Composable
private fun IconActionContent(
    icon: ImageVector,
    contentDescription: String,
    busy: Boolean,
    iconModifier: Modifier,
    iconTint: Color,
) {
    if (busy) {
        LoadingSpinner(color = MiuixTheme.colorScheme.primary)
    } else {
        Icon(
            imageVector = icon,
            contentDescription = contentDescription,
            modifier = iconModifier,
            tint = iconTint,
        )
    }
}

/**
 * Miuix 的 GlassIconButton 没有 enabled 参数，内部无条件挂 clickable。不可点（禁用或忙态）时在外层于 Initial 阶段截断触摸并清理子级
 * OnClick 语义，避免出现可按压动画和矛盾的读屏状态。
 */
@Composable
private fun GlassIconActionButton(
    modifier: Modifier,
    contentDescription: String,
    active: Boolean,
    backdrop: Backdrop?,
    onClick: () -> Unit,
    content: @Composable () -> Unit,
) {
    val wrapper =
        if (active) modifier
        else
            modifier
                .clearAndSetSemantics {
                    role = Role.Button
                    disabled()
                    this.contentDescription = contentDescription
                }
                .pointerInput(Unit) {
                    awaitPointerEventScope {
                        while (true) {
                            awaitPointerEvent(PointerEventPass.Initial).changes.forEach {
                                it.consume()
                            }
                        }
                    }
                }
    Box(wrapper) {
        val handleClick = { if (active) onClick() }
        if (backdrop != null) {
            GlassIconButton(onClick = handleClick, backdrop = backdrop, content = content)
        } else {
            GlassIconButton(onClick = handleClick, content = content)
        }
    }
}

/** 平的图标按钮的尺寸档位：外框（按下时的圆）和图标的大小。调用处按位置选一档，不各自传数。点按区都由 Compose 补足到 48dp，档位只管看上去多大。 */
enum class IconButtonSize(val box: Dp, val icon: Dp) {
    /** 附件、缩略图角上的移除键。 */
    Mini(22.dp, 14.dp),

    /** 消息下方、代码块标题栏、卡片里、提示条上、侧栏分组标题行里的小按钮。 */
    Small(30.dp, 16.dp),

    /** 查找栏、列表行尾、输入框尾部、悬浮胶囊上的按钮。 */
    Medium(36.dp, 20.dp),

    /** 侧栏顶部和底部的圆钮、行尾的「更多」、看图底栏。 */
    Large(40.dp, 24.dp);

    /** 外框比图标每边多出的一圈。按钮贴着一列内容的边放时把这一圈让出去，图标的边才和那一列对齐。 */
    val inset: Dp
        get() = (box - icon) / 2
}

/**
 * 平的图标按钮（不画成玻璃圆钮）：[size] 档位的圆，平时无底色。[selected] 是开关打开的样子：中性淡底（[tonalFill]）、默认正文色图标，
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
    IconActionButton(
        icon = icon,
        contentDescription = contentDescription,
        modifier = modifier,
        enabled = enabled,
        holdDownState = holdDownState,
        backgroundColor = if (selected) colors.tonalFill else backgroundColor,
        minWidth = size.box,
        minHeight = size.box,
        cornerRadius = size.box / 2,
        iconModifier = Modifier.size(size.icon).then(iconModifier),
        tint = if (selected) colors.onBackground else tint,
        glass = false,
        onClick = onClick,
    )
}

/** 复制后对勾停留多久再变回复制图标。 */
private const val CopiedFeedbackMillis = 1_500L

/** 复制成功的短暂对勾反馈：调用返回的函数后置 true，过 [CopiedFeedbackMillis] 自动恢复 false。 */
@Composable
internal fun rememberCopiedFeedback(key: Any?): Pair<Boolean, () -> Unit> {
    var copied by remember(key) { mutableStateOf(false) }
    LaunchedEffect(copied) {
        if (copied) {
            delay(CopiedFeedbackMillis)
            copied = false
        }
    }
    return copied to { copied = true }
}

/** 复制键（回答下方、代码块标题栏、路径栏）：点了把 [text] 放进剪贴板，图标换成主题色的对勾，过一会儿复原。 */
@Composable
fun CopyIconButton(
    text: String,
    size: IconButtonSize,
    tint: Color,
    modifier: Modifier = Modifier,
    contentDescription: String = Strings.commonCopy(),
) {
    @Suppress("DEPRECATION") val clipboard = LocalClipboardManager.current
    val (copied, markCopied) = rememberCopiedFeedback(text)
    FlatIconButton(
        icon = if (copied) MiuixSymbolIcons.Ok else MiuixSymbolIcons.Copy,
        contentDescription = if (copied) Strings.commonCopied() else contentDescription,
        size = size,
        modifier = modifier,
        tint = if (copied) MiuixTheme.colorScheme.primary else tint,
    ) {
        clipboard.setText(AnnotatedString(text))
        markCopied()
    }
}
