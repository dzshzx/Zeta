package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.busyOnPrimaryControl
import com.dzshzx.zeta.ui.components.disabledDestructiveText
import com.dzshzx.zeta.ui.components.disabledOnPrimaryControl
import com.dzshzx.zeta.ui.components.statusTextColor
import top.yukonga.miuix.kmp.basic.Button
import top.yukonga.miuix.kmp.basic.ButtonDefaults
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.glass.GlassDialogButton
import top.yukonga.miuix.kmp.glass.GlassDialogButtonDefaults
import top.yukonga.miuix.kmp.glass.GlassDialogButtonRole
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 按钮在不在玻璃面板（对话框、玻璃底部面板）上：面板给它的内容提供 true，[ButtonBar] 据此画玻璃按钮，否则画 Miuix 的普通文字按钮。 调用处不选表面。 */
val LocalOnGlassPanel = staticCompositionLocalOf { false }

/** 把 [content] 当作玻璃面板上的内容：里面的 [ButtonBar] 画成玻璃按钮。对话框、玻璃底部面板包它们的内容。 */
@Composable
fun OnGlassPanel(content: @Composable () -> Unit) {
    CompositionLocalProvider(LocalOnGlassPanel provides true, content = content)
}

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
 * 在玻璃面板上（[LocalOnGlassPanel]）画 Miuix 的玻璃按钮，否则画 Miuix 的普通文字按钮：普通是浅灰底，主操作是主题色底， 危险操作和普通一样的底、红色的字（照
 * Miuix 玻璃对话框按钮的危险角色，不能点时是淡红），红色取自状态语义的「出错」。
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

@Composable
private fun GlassBarButton(action: ButtonBarAction, modifier: Modifier) {
    val enabled = action.enabled && !action.busy
    val colors = MiuixTheme.colorScheme
    val disabledOverride =
        if (!enabled) {
            when (action.role) {
                ButtonRole.Primary -> colors.disabledOnPrimaryControl
                ButtonRole.Destructive ->
                    colors.disabledDestructiveText(statusTextColor(StatusTone.Error))
                ButtonRole.Normal -> null
            }
        } else null
    GlassDialogButton(
        onClick = action.onClick,
        modifier = modifier,
        enabled = enabled,
        insideMargin = narrowed(GlassDialogButtonDefaults.InsideMargin),
        role =
            when (action.role) {
                ButtonRole.Destructive -> GlassDialogButtonRole.Destructive
                ButtonRole.Primary -> GlassDialogButtonRole.Primary
                ButtonRole.Normal -> GlassDialogButtonRole.Normal
            },
    ) {
        ButtonLabel(action, color = disabledOverride)
    }
}

@Composable
private fun PageBarButton(action: ButtonBarAction, modifier: Modifier) {
    val enabled = action.enabled && !action.busy
    val scheme = MiuixTheme.colorScheme
    val colors =
        when (action.role) {
            ButtonRole.Primary ->
                ButtonDefaults.textButtonColorsPrimary().let {
                    ButtonDefaults.textButtonColors(
                        color = it.color,
                        disabledColor = it.disabledColor,
                        textColor = it.textColor,
                        disabledTextColor = scheme.disabledOnPrimaryControl,
                    )
                }
            ButtonRole.Destructive -> {
                val red = statusTextColor(StatusTone.Error)
                ButtonDefaults.textButtonColors(
                    textColor = red,
                    disabledTextColor = scheme.disabledDestructiveText(red),
                )
            }
            ButtonRole.Normal -> ButtonDefaults.textButtonColors()
        }
    Button(
        onClick = action.onClick,
        modifier = modifier,
        enabled = enabled,
        minWidth = 0.dp,
        insideMargin = narrowed(ButtonDefaults.InsideMargin),
        colors =
            ButtonDefaults.buttonColors(
                color = colors.color,
                disabledColor = colors.disabledColor,
                contentColor = colors.textColor,
                disabledContentColor = colors.disabledTextColor,
            ),
    ) {
        ButtonLabel(action, if (enabled) colors.textColor else colors.disabledTextColor)
    }
}

/** 按钮上的字（[color] 为 null 时用按钮给的内容色）；忙时字隐去（仍占位，按钮宽度不变），正中转圈。 */
@Composable
private fun ButtonLabel(action: ButtonBarAction, color: Color?) {
    Box(contentAlignment = Alignment.Center) {
        val textModifier = if (action.busy) Modifier.alpha(0f) else Modifier
        val style = MiuixTheme.textStyles.button
        if (color == null)
            Text(
                action.text,
                textModifier,
                style = style,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        else
            Text(
                action.text,
                textModifier,
                color = color,
                style = style,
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
