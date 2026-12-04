package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.takeOrElse
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.layout.onPlaced
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.DropdownArrowEndAction
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.glass.glassPopupAnchorValue
import top.yukonga.miuix.kmp.glass.rememberGlassPopupAnchor
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 下拉选一个的设置行：右边显示 [items] 里选中的那一项。[selectedIndex] 不在 [items] 里时（存着的值认不出来）照 [unknownValue] 显示，
 * 没给就显示「未知」，菜单里哪项都不打勾，不冒充成第一项。值和菜单项不是一一对应的用另一个重载。
 */
@Composable
fun DropdownPreference(
    title: String,
    items: List<String>,
    selectedIndex: Int,
    onSelectedIndexChange: (Int) -> Unit,
    modifier: Modifier = Modifier,
    summary: String? = null,
    enabled: Boolean = true,
    unknownValue: String? = null,
    startAction: (@Composable () -> Unit)? = null,
) {
    val onChange by rememberUpdatedState(onSelectedIndexChange)
    val entries =
        remember(items, selectedIndex) {
            listOf(
                MenuEntry(
                    items.mapIndexed { index, text ->
                        MenuItem(
                            text,
                            selected = index == selectedIndex,
                            onClick = { onChange(index) },
                        )
                    },
                ),
            )
        }
    DropdownPreference(
        title = title,
        entries = entries,
        value = items.getOrNull(selectedIndex) ?: unknownValue ?: Strings.commonUnknown(),
        modifier = modifier,
        summary = summary,
        enabled = enabled,
        startAction = startAction,
    )
}

/**
 * 设置页的下拉选择行：标题在左，右边是当前值 [value] 和下拉箭头（没有值时只有箭头），点开从值上长出玻璃菜单。行、值的字号和颜色、菜单的弹出位置和动画、项的画法、 点按的震动都照
 * Miuix 的玻璃下拉行（GlassDropdownPreference）；比它多的是菜单内容由 [entries] 给，可以分组、带二级菜单和警示项，值也可以和菜单项不同
 * （共享文件夹这一行显示「可读写」，点开是「复制挂载点路径 / 移除」）。
 *
 * 菜单没有项时整行灰着。要在 Miuix 的 Scaffold 里（MiuixPage、MiuixPageScaffold 都是），毛玻璃拿页面背景（[LocalPageBackdrop]）。
 * 值要按状态上色（「登录已失效」）时给 [valueColor]，和 [PreferenceValue] 的 color 一样只染值，箭头不变；不给时按行是否可用上色。
 */
@Composable
fun DropdownPreference(
    title: String,
    entries: List<MenuEntry>,
    value: String? = null,
    modifier: Modifier = Modifier,
    summary: String? = null,
    enabled: Boolean = true,
    valueColor: Color = Color.Unspecified,
    startAction: (@Composable () -> Unit)? = null,
) {
    var expanded by remember { mutableStateOf(false) }
    // 菜单开着和收起动画放完之前，这一行保持按下的样子
    var holdDown by remember { mutableStateOf(false) }
    val actualEnabled = enabled && entries.any { it.items.isNotEmpty() }
    // 开着时这一行变得不能用（保存中置灰、可选项没了）：菜单随之收起，也要把开着的记号清掉，否则恢复可用时菜单会自己弹出来
    LaunchedEffect(actualEnabled) { if (!actualEnabled) expanded = false }
    val glass = rememberGlassPopupAnchor()
    val valueAnchor = remember { MenuAnchor() }
    val haptic = LocalHapticFeedback.current
    val color =
        if (actualEnabled) MiuixTheme.colorScheme.onSurfaceVariantActions
        else MiuixTheme.colorScheme.disabledOnSecondaryVariant
    BasicComponent(
        modifier = modifier,
        title = title,
        summary = summary,
        startAction = startAction,
        endActions = {
            // 值和箭头一起是菜单的锚：菜单从这里长出来，开着时值淡去，收起时缩回来
            Row(
                Modifier.glassPopupAnchorValue(glass).onPlaced {
                    valueAnchor.coordinates = it
                },
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (!value.isNullOrEmpty()) {
                    Text(
                        text = value,
                        modifier = Modifier.padding(end = 8.dp).weight(1f, fill = false),
                        fontSize = MiuixTheme.textStyles.body2.fontSize,
                        color = valueColor.takeOrElse { color },
                        textAlign = TextAlign.End,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                DropdownArrowEndAction(actionColor = color)
            }
        },
        onClick = {
            expanded = !expanded
            if (expanded) {
                holdDown = true
                haptic.performHapticFeedback(HapticFeedbackType.ContextClick)
            }
        },
        role = Role.DropdownList,
        holdDownState = holdDown,
        enabled = actualEnabled,
    )
    GlassDropdownMenu(
        show = expanded && actualEnabled,
        entries = entries,
        glass = glass,
        valueBounds = valueAnchor::bounds,
        onDismiss = { expanded = false },
        onDismissFinished = { holdDown = false },
        onPicked = { haptic.performHapticFeedback(HapticFeedbackType.Confirm) },
    )
}
