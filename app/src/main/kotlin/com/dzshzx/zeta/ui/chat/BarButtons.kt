package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import com.dzshzx.zeta.ui.components.miuix.AnchoredMenu
import com.dzshzx.zeta.ui.components.miuix.AnchoredTooltip
import com.dzshzx.zeta.ui.components.miuix.ClearGlassButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.currentGlassBackdrop
import top.yukonga.miuix.kmp.theme.LocalContentColor
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 输入栏底栏的透明液态玻璃圆钮：[IconButtonSize.Medium] 档（36dp 的圆、20dp
 * 单色图标位），底栏上不写字；底栏上自己画的图形（上下文圆环、负载数字、发送键）按这个图标位对齐。[description] 同时是读屏说明和长按弹出的说明，档位名、百分比都写在这句话里；
 * 图标自己的读屏说明给 null，颜色经 LocalContentColor 给。
 */
@Composable
fun BarButton(
    description: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    icon: @Composable () -> Unit,
) {
    val haptic = LocalHapticFeedback.current
    val content =
        if (enabled) MiuixTheme.colorScheme.onBackground
        else MiuixTheme.colorScheme.disabledOnSurface
    // 长按时在按钮上方弹出带左右安全边距的说明，过一会儿自己收起，并忽略松手那一下，不再算一次点击；按钮自己的长按只管震动
    AnchoredTooltip(text = description, modifier = modifier, enabled = enabled) {
        ClearGlassButton(
            onClick = onClick,
            backdrop = currentGlassBackdrop(),
            modifier = Modifier.semantics { contentDescription = description },
            enabled = enabled,
            size = IconButtonSize.Medium.box,
            onLongClick = { haptic.performHapticFeedback(HapticFeedbackType.LongPress) },
        ) {
            Box(Modifier.size(IconButtonSize.Medium.icon), contentAlignment = Alignment.Center) {
                CompositionLocalProvider(LocalContentColor provides content) { icon() }
            }
        }
    }
}

/** 点开是菜单的底栏按钮：自己管展开状态，菜单以按钮为锚。 */
@Composable
fun BarMenuButton(
    description: String,
    entries: List<MenuEntry>,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    icon: @Composable () -> Unit,
) {
    var expanded by remember { mutableStateOf(false) }
    Box(modifier) {
        BarButton(
            description,
            onClick = { expanded = true },
            enabled = enabled,
            icon = icon,
        )
        AnchoredMenu(show = expanded, entries = entries, onDismiss = { expanded = false })
    }
}

/** 兼容本包测试对 [com.dzshzx.zeta.ui.components.miuix.SafeMarginPosition] 的引用。 */
typealias SafeMarginPosition = com.dzshzx.zeta.ui.components.miuix.SafeMarginPosition
