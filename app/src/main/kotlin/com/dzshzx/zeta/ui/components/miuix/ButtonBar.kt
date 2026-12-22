package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.Indication
import androidx.compose.foundation.LocalIndication
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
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
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.disabledDestructiveText
import com.dzshzx.zeta.ui.components.disabledOnTonalFill
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.tonalFill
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

internal val LocalPanelButtonCorner = staticCompositionLocalOf { ZetaCorner.Card }

private val PageButtonSquircleShape = SquircleShape(ButtonDefaults.CornerRadius)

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
    if (shown.isEmpty()) return
    val glass = LocalOnGlassPanel.current
    val fontScale = LocalDensity.current.fontScale
    val rows = buttonBarRows(shown, fontScale)
    if (rows.size == 1) {
        ButtonBarRow(rows.first(), glass, modifier)
        return
    }
    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        rows.forEach { row -> ButtonBarRow(row, glass, Modifier) }
    }
}

internal fun <T> buttonBarRows(items: List<T>, fontScale: Float): List<List<T>> {
    if (items.size <= 1) return listOf(items)
    if (fontScale >= 1.8f) return items.map { listOf(it) }
    if (fontScale >= 1.35f && items.size >= 3) return items.chunked(2)
    return listOf(items)
}

@Composable
private fun ButtonBarRow(
    row: List<ButtonBarAction>,
    glass: Boolean,
    modifier: Modifier,
) {
    Row(
        modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.spacedBy(if (row.size > 2) 8.dp else 12.dp),
    ) {
        row.forEach { action ->
            val buttonModifier =
                Modifier.weight(
                    if (row.size > 2)
                        (maxOf(action.text.length, MinWeightChars) + PaddingWeightChars).toFloat()
                    else 1f,
                )
            if (glass) GlassBarButton(action, buttonModifier)
            else PageBarButton(action, buttonModifier)
        }
    }
}

@Composable
private fun barButtonColors(role: ButtonRole, glass: Boolean): ButtonColors {
    val scheme = MiuixTheme.colorScheme
    val base =
        if (glass) {
            val glassRole =
                when (role) {
                    ButtonRole.Destructive -> GlassDialogButtonRole.Destructive
                    ButtonRole.Primary -> GlassDialogButtonRole.Primary
                    ButtonRole.Normal -> GlassDialogButtonRole.Normal
                }
            GlassDialogButtonDefaults.buttonColors(glassRole)
        } else {
            when (role) {
                ButtonRole.Primary -> ButtonDefaults.buttonColorsPrimary()
                ButtonRole.Destructive,
                ButtonRole.Normal -> ButtonDefaults.buttonColors()
            }
        }
    return when (role) {
        ButtonRole.Primary ->
            ButtonDefaults.buttonColors(
                color = base.color,
                disabledColor = scheme.tonalFill,
                contentColor = base.contentColor,
                disabledContentColor = scheme.disabledOnTonalFill,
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
}

@Composable
private fun GlassBarButton(action: ButtonBarAction, modifier: Modifier) {
    val colors = barButtonColors(action.role, glass = true)
    val pressedColor = GlassDialogButtonDefaults.pressedColor()
    val indication =
        remember(pressedColor) {
            MiuixIndication(
                color = pressedColor.copy(alpha = 1f),
                pressAlpha = pressedColor.alpha,
            )
        }
    val cornerRadius = LocalPanelButtonCorner.current
    val shape = remember(cornerRadius) { SquircleShape(cornerRadius) }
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
    val colors = barButtonColors(action.role, glass = false)
    if (!LocalSquircleEnabled.current) {
        ShapedButtonBox(
            action = action,
            modifier = modifier,
            colors = colors,
            indication = LocalIndication.current,
            shape = PageButtonSquircleShape,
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
        if (action.busy) LoadingSpinner(color = MiuixTheme.colorScheme.onSurfaceVariantSummary)
    }
}

private const val MinWeightChars = 2

private const val PaddingWeightChars = 1

private fun narrowed(margin: PaddingValues): PaddingValues =
    PaddingValues(
        horizontal = 8.dp,
        vertical = margin.calculateTopPadding(),
    )
