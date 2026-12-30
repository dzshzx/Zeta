package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.runtime.Composable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.ZetaControlSize
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.disabledDestructiveText
import com.dzshzx.zeta.ui.components.disabledOnTonalFill
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.tonalFill
import top.yukonga.miuix.kmp.basic.Button
import top.yukonga.miuix.kmp.basic.ButtonColors
import top.yukonga.miuix.kmp.basic.ButtonDefaults
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

internal val LocalPanelButtonCorner = staticCompositionLocalOf { ZetaCorner.Card.dp }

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
 * 一排撑满整行的按钮（页面、卡片、对话框底部都用它）：次要在左、主操作在右，按传入顺序排；为 null 的不画。只有一个时就是整行宽，两个时平分； 三个及以上按字数加内边距份额分配宽度，间距收窄到
 * 8dp；大字号下自动分行仍维持次要在前、主操作在后。统一委托原生 Miuix `Button` 渲染超椭圆表面。
 */
@Composable
fun ButtonBar(vararg actions: ButtonBarAction?, modifier: Modifier = Modifier) {
    val shown = actions.filterNotNull()
    if (shown.isEmpty()) return
    val inPanel = LocalInPanelSurface.current
    val rows = buttonBarRows(shown, LocalDensity.current.fontScale)
    if (rows.size == 1) {
        ButtonBarRow(rows.first(), inPanel, modifier)
        return
    }
    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
    ) {
        rows.forEach { row -> ButtonBarRow(row, inPanel, Modifier) }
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
    inPanel: Boolean,
    modifier: Modifier,
) {
    val cornerRadius = if (inPanel) LocalPanelButtonCorner.current else ButtonDefaults.CornerRadius
    val minHeight = if (inPanel) PanelButtonMinHeight else ButtonDefaults.MinHeight
    val margin = if (inPanel) PanelButtonInsideMargin else PageButtonInsideMargin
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
            Button(
                onClick = action.onClick,
                modifier = buttonModifier,
                enabled = action.enabled && !action.busy,
                cornerRadius = cornerRadius,
                minWidth = 0.dp,
                minHeight = minHeight,
                insideMargin = margin,
                colors = barButtonColors(action.role, inPanel = inPanel),
            ) {
                ButtonLabel(action)
            }
        }
    }
}

@Composable
private fun barButtonColors(role: ButtonRole, inPanel: Boolean): ButtonColors {
    val scheme = MiuixTheme.colorScheme
    if (inPanel) {
        val tonal = scheme.tonalFill
        return when (role) {
            ButtonRole.Primary ->
                ButtonDefaults.buttonColors(
                    color = scheme.primary,
                    disabledColor = tonal,
                    contentColor = scheme.onPrimary,
                    disabledContentColor = scheme.disabledOnTonalFill,
                )
            ButtonRole.Destructive ->
                ButtonDefaults.buttonColors(
                    color = tonal,
                    disabledColor = tonal,
                    contentColor = statusTextColor(StatusTone.Error),
                    disabledContentColor = scheme.disabledDestructiveText,
                )
            ButtonRole.Normal ->
                ButtonDefaults.buttonColors(
                    color = tonal,
                    disabledColor = tonal,
                    contentColor =
                        scheme.onBackground.copy(alpha = if (scheme.isDark) 0.8f else 0.9f),
                    disabledContentColor = scheme.onBackground.copy(alpha = 0.38f),
                )
        }
    }
    val base =
        when (role) {
            ButtonRole.Primary -> ButtonDefaults.buttonColorsPrimary()
            ButtonRole.Destructive,
            ButtonRole.Normal -> ButtonDefaults.buttonColors()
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
private val PanelButtonMinHeight = ZetaControlSize.SheetButton
private val PanelButtonInsideMargin = PaddingValues(horizontal = ZetaSpacing.Sm, vertical = 0.dp)
private val PageButtonInsideMargin =
    PaddingValues(
        horizontal = ZetaSpacing.Sm,
        vertical = ButtonDefaults.InsideMargin.calculateTopPadding(),
    )
