package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.Indication
import androidx.compose.foundation.LocalIndication
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.busyOnPrimaryControl
import com.dzshzx.zeta.ui.components.disabledDestructiveText
import com.dzshzx.zeta.ui.components.disabledOnPrimaryControl
import com.dzshzx.zeta.ui.components.statusTextColor
import top.yukonga.miuix.kmp.basic.Button
import top.yukonga.miuix.kmp.basic.ButtonColors
import top.yukonga.miuix.kmp.basic.ButtonDefaults
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.glass.GlassDialogButtonDefaults
import top.yukonga.miuix.kmp.glass.GlassDialogButtonRole
import top.yukonga.miuix.kmp.squircle.LocalSquircleEnabled
import top.yukonga.miuix.kmp.theme.LocalContentColor
import top.yukonga.miuix.kmp.theme.MiuixTheme
import top.yukonga.miuix.kmp.utils.MiuixIndication

/**
 * 玻璃面板内 [ButtonBar] 按钮的连续圆角半径：`PageDialog` 及 16dp 留白浮卡为 16dp（32dp − 16dp），`PageBottomSheet` 为
 * 20dp（32dp − 12dp），`GlassSectionCard` 按外圆角减去内边距继续向下推导。
 */
internal val LocalPanelButtonCorner = staticCompositionLocalOf { ZetaCorner.Card }

/** 按钮的角色：普通、主操作（主题色）、危险操作（红字）。 */
enum class ButtonRole {
    Normal,
    Primary,
    Destructive,
}

/** 按钮栏上的一个按钮。[busy] 时按钮上转圈并且不能点，宽度不变。 */
class ButtonBarAction(
    val text: String,
    val enabled: Boolean = true,
    val role: ButtonRole = ButtonRole.Normal,
    val busy: Boolean = false,
    val onClick: () -> Unit,
)

/**
 * 一排撑满整行的按钮（页面、卡片、对话框底部都用它）：次要在左、主操作在右，按传入顺序排；为 null 的不画。只有一个时就是整行宽的按钮，两个时平分。
 * 三个及以上并排时（窄栏里四个）按字数加上内边距的份额分宽度（字数至少按两个字算），间距收窄到 8dp：平分时长的那个（「取消归档」）放不下会被截断。
 *
 * 在玻璃面板上（[LocalOnGlassPanel]）画连续超椭圆玻璃按钮，否则画 Miuix 的普通文字按钮：普通是浅灰底，主操作是主题色底，
 * 危险操作和普通一样的底、红色的字，红色取自状态语义的「出错」。
 */
@Composable
fun ButtonBar(vararg actions: ButtonBarAction?, modifier: Modifier = Modifier) {
    val shown = actions.filterNotNull()
    val glass = LocalOnGlassPanel.current
    Row(
        modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.spacedBy(if (shown.size > 2) 8.dp else 12.dp),
    ) {
        shown.forEach { action ->
            val buttonModifier =
                Modifier.weight(
                    if (shown.size > 2)
                        (maxOf(action.text.length, MinWeightChars) + PaddingWeightChars).toFloat()
                    else 1f,
                )
            if (glass) GlassBarButton(action, buttonModifier)
            else PageBarButton(action, buttonModifier)
        }
    }
}

/**
 * 玻璃面板内的 G2 连续圆角按钮：复用 Miuix `GlassDialogButtonDefaults` 的配色、高度与按压反馈，用 [ContinuousRoundedShape]
 * 与外层液态玻璃 `GlassShape` 保持同一套连续曲率，同时避免在玻璃离屏层内二次嵌套着色器蒙版。
 */
@Composable
private fun GlassBarButton(action: ButtonBarAction, modifier: Modifier) {
    val glassRole =
        when (action.role) {
            ButtonRole.Destructive -> GlassDialogButtonRole.Destructive
            ButtonRole.Primary -> GlassDialogButtonRole.Primary
            ButtonRole.Normal -> GlassDialogButtonRole.Normal
        }
    val base = GlassDialogButtonDefaults.buttonColors(glassRole)
    val scheme = MiuixTheme.colorScheme
    val colors =
        when (action.role) {
            ButtonRole.Primary ->
                ButtonDefaults.buttonColors(
                    color = base.color,
                    disabledColor = base.disabledColor,
                    contentColor = base.contentColor,
                    disabledContentColor = scheme.disabledOnPrimaryControl,
                )
            ButtonRole.Destructive ->
                ButtonDefaults.buttonColors(
                    color = base.color,
                    disabledColor = base.disabledColor,
                    contentColor = statusTextColor(StatusTone.Error),
                    disabledContentColor = scheme.disabledDestructiveText,
                )
            ButtonRole.Normal -> base
        }
    val pressedColor = GlassDialogButtonDefaults.pressedColor()
    val indication =
        remember(pressedColor) {
            MiuixIndication(
                color = pressedColor.copy(alpha = 1f),
                pressAlpha = pressedColor.alpha,
            )
        }
    val cornerRadius = LocalPanelButtonCorner.current
    val shape = remember(cornerRadius) { ContinuousRoundedShape(cornerRadius) }
    ShapedButtonBox(
        action = action,
        modifier = modifier,
        colors = colors,
        indication = indication,
        shape = shape,
        minWidth = GlassDialogButtonDefaults.MinWidth,
        minHeight = GlassDialogButtonDefaults.MinHeight,
        insideMargin = narrowed(GlassDialogButtonDefaults.InsideMargin),
    )
}

@Composable
private fun ShapedButtonBox(
    action: ButtonBarAction,
    modifier: Modifier,
    colors: ButtonColors,
    indication: Indication,
    shape: Shape,
    minWidth: androidx.compose.ui.unit.Dp,
    minHeight: androidx.compose.ui.unit.Dp,
    insideMargin: PaddingValues,
) {
    val active = action.enabled && !action.busy
    val interactionSource = remember { MutableInteractionSource() }
    val bgColor = if (active) colors.color else colors.disabledColor
    val contentColor = if (active) colors.contentColor else colors.disabledContentColor
    CompositionLocalProvider(LocalContentColor provides contentColor) {
        Row(
            modifier =
                modifier
                    .clip(shape)
                    .background(bgColor)
                    .clickable(
                        interactionSource = interactionSource,
                        indication = indication,
                        enabled = active,
                        role = Role.Button,
                        onClick = action.onClick,
                    )
                    .defaultMinSize(minWidth = minWidth, minHeight = minHeight)
                    .padding(insideMargin),
            horizontalArrangement = Arrangement.Center,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            ButtonLabel(action)
        }
    }
}

@Composable
private fun PageBarButton(action: ButtonBarAction, modifier: Modifier) {
    val scheme = MiuixTheme.colorScheme
    val colors =
        when (action.role) {
            ButtonRole.Primary ->
                ButtonDefaults.buttonColorsPrimary(
                    disabledContentColor = scheme.disabledOnPrimaryControl,
                )
            ButtonRole.Destructive ->
                ButtonDefaults.buttonColors(
                    contentColor = statusTextColor(StatusTone.Error),
                    disabledContentColor = scheme.disabledDestructiveText,
                )
            ButtonRole.Normal -> ButtonDefaults.buttonColors()
        }
    if (!LocalSquircleEnabled.current) {
        val cornerRadius = ButtonDefaults.CornerRadius
        val shape = remember(cornerRadius) { SquircleShape(cornerRadius) }
        ShapedButtonBox(
            action = action,
            modifier = modifier,
            colors = colors,
            indication = LocalIndication.current,
            shape = shape,
            minWidth = 0.dp,
            minHeight = ButtonDefaults.MinHeight,
            insideMargin = narrowed(ButtonDefaults.InsideMargin),
        )
        return
    }
    Button(
        onClick = action.onClick,
        modifier = modifier,
        enabled = action.enabled && !action.busy,
        minWidth = 0.dp,
        insideMargin = narrowed(ButtonDefaults.InsideMargin),
        colors = colors,
    ) {
        ButtonLabel(action)
    }
}

/** 按钮上的字（取按钮经 LocalContentColor 给出的前景色）；忙时字隐去（仍占位，按钮宽度不变），正中转圈。 */
@Composable
private fun ButtonLabel(action: ButtonBarAction) {
    Box(contentAlignment = Alignment.Center) {
        Text(
            action.text,
            if (action.busy) Modifier.alpha(0f) else Modifier,
            style = MiuixTheme.textStyles.button,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        if (action.busy)
            LoadingSpinner(
                color =
                    if (action.role == ButtonRole.Primary)
                        MiuixTheme.colorScheme.busyOnPrimaryControl
                    else MiuixTheme.colorScheme.primary,
            )
    }
}

/** 三个及以上按钮按字数分宽度时，每个按钮至少按这么多字算，短的不至于窄成一条。 */
private const val MinWeightChars = 2

/** 按字数分宽度时每个按钮另加的份数：左右内边距合计 16dp，约等于按钮字号下一个汉字宽，每个按钮都有一份，不随字数变。 */
private const val PaddingWeightChars = 1

/**
 * 按钮的内边距：上下照 Miuix 默认，左右收窄到 8dp。按钮都按权重平分整行，宽度不由字撑开，左右内边距只决定字在什么宽度上开始省略，
 * 收窄后长一点的字（「再次打开登录页」、窄栏里的「取消归档」）也放得下。
 */
private fun narrowed(margin: PaddingValues): PaddingValues =
    PaddingValues(
        horizontal = 8.dp,
        vertical = margin.calculateTopPadding(),
    )
