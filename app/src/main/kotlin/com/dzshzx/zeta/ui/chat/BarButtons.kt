package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.interaction.MutableInteractionSource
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
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.miuix.AnchoredMenu
import com.dzshzx.zeta.ui.components.miuix.AnchoredTooltip
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.clearGlassCapsule
import com.dzshzx.zeta.ui.components.miuix.currentGlassBackdrop
import top.yukonga.miuix.kmp.glass.glassPress
import top.yukonga.miuix.kmp.theme.LocalContentColor
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 底栏圆形玻璃按钮的直径：输入栏所有操作按钮与发送/停止键共用同一尺寸。 */
internal val BarButtonSize = 36.dp

/** 底栏按钮里图标的位置（20dp，超出的裁掉）：底栏上自己画的图形（上下文圆环、负载数字、发送键、回到底部键）按它对齐。 */
val BarIconSize = 20.dp

/**
 * 输入栏底栏的透明液态玻璃圆钮：36dp 见方的圆、20dp 单色图标，底栏上不写字。[description] 同时是读屏说明和长按弹出的说明，档位名、百分比都写在这句话里；
 * 图标自己的读屏说明给 null，颜色经 LocalContentColor 给。
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun BarButton(
    description: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    icon: @Composable () -> Unit,
) {
    val haptic = LocalHapticFeedback.current
    val backdrop = currentGlassBackdrop()
    val interaction = remember { MutableInteractionSource() }
    val content =
        if (enabled) MiuixTheme.colorScheme.onBackground
        else MiuixTheme.colorScheme.disabledOnSurface
    val interactive =
        if (enabled) {
            Modifier.glassPress(interaction)
                .combinedClickable(
                    interactionSource = interaction,
                    indication = null,
                    enabled = true,
                    role = Role.Button,
                    onLongClick = { haptic.performHapticFeedback(HapticFeedbackType.LongPress) },
                    onClick = onClick,
                )
                .semantics { contentDescription = description }
        } else {
            Modifier.clearAndSetSemantics {
                    role = Role.Button
                    disabled()
                    contentDescription = description
                }
                .pointerInput(Unit) { detectTapGestures {} }
        }
    // 长按时在按钮上方弹出带左右安全边距的说明，过一会儿自己收起，并忽略松手那一下，不再算一次点击；按钮自己的长按只管震动
    AnchoredTooltip(text = description, modifier = modifier, enabled = enabled) {
        Box(
            Modifier.size(BarButtonSize).then(interactive).clearGlassCapsule(backdrop),
            contentAlignment = Alignment.Center,
        ) {
            Box(Modifier.size(BarIconSize), contentAlignment = Alignment.Center) {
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
