package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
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
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription as semanticsStateDescription
import com.dzshzx.zeta.ui.components.StableList
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.AnchoredMenu
import com.dzshzx.zeta.ui.components.miuix.AnchoredTooltip
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.disabledButton
import com.dzshzx.zeta.ui.components.miuix.solidCapsule
import top.yukonga.miuix.kmp.theme.LocalContentColor
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 输入栏底栏圆钮：[IconButtonSize.Medium] 档（36dp 圆、20dp 单色图标位），视觉与命中盒一致，不额外外扩 48dp 透明留白破坏紧凑布局与锚点对齐。
 * [description] 同时是读屏说明和长按弹出的说明，档位名、百分比都写在这句话里；图标自己的读屏说明给 null，颜色经 LocalContentColor 给。
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun BarButton(
    description: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    visualModifier: Modifier = Modifier,
    stateDescription: String? = null,
    icon: @Composable () -> Unit,
) {
    val haptic = LocalHapticFeedback.current
    val colors = MiuixTheme.colorScheme
    val content = if (enabled) colors.onBackground else colors.disabledOnSurface
    val pressedOverlay = colors.onBackground.copy(alpha = if (colors.isDark) 0.12f else 0.08f)
    val interaction = remember { MutableInteractionSource() }
    val pressed by interaction.collectIsPressedAsState()
    val semanticsModifier = Modifier.semantics {
        contentDescription = description
        if (stateDescription != null) {
            semanticsStateDescription = stateDescription
        }
    }
    AnchoredTooltip(text = description, modifier = modifier, enabled = enabled) {
        Box(
            modifier =
                Modifier.size(IconButtonSize.Medium.box)
                    .solidCapsule()
                    .drawBehind {
                        if (pressed && pressedOverlay.alpha > 0f) {
                            drawCircle(color = pressedOverlay)
                        }
                    }
                    .then(visualModifier)
                    .then(semanticsModifier)
                    .then(
                        if (enabled) {
                            Modifier.combinedClickable(
                                interactionSource = interaction,
                                indication = null,
                                role = Role.Button,
                                onLongClick = {
                                    haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                                },
                                onClick = onClick,
                            )
                        } else {
                            Modifier.disabledButton(active = false)
                        },
                    ),
            contentAlignment = Alignment.Center,
        ) {
            Box(
                Modifier.size(IconButtonSize.Medium.icon),
                contentAlignment = Alignment.Center,
            ) {
                CompositionLocalProvider(LocalContentColor provides content) { icon() }
            }
        }
    }
}

@Composable
fun BarMenuButton(
    description: String,
    entries: StableList<MenuEntry>,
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
