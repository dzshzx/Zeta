package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.toggleableState
import androidx.compose.ui.state.ToggleableState
import com.dzshzx.zeta.ui.components.ZetaControlSize
import com.dzshzx.zeta.ui.components.ZetaSpacing
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.BasicComponentDefaults
import top.yukonga.miuix.kmp.basic.Switch

/**
 * 编辑页里的一个输入项：分类小标题 [title]、直接放在页面上的输入框、下面的说明 [footer]。
 * 输入框自带底色，不再套卡片（卡片里再放输入框就成了框套框）；左右和设置分组的卡片对齐，横向撑满。[field] 里放 [TextField]，放几个时 竖着排，间隔
 * [FieldSpacing]。
 */
@Composable
fun FieldGroup(
    title: String?,
    modifier: Modifier = Modifier,
    footer: String? = null,
    field: @Composable () -> Unit,
) {
    GroupFrame(title, footer, modifier) { FieldStack(field) }
}

private val FieldSpacing = ZetaSpacing.Md

@Composable
private fun FieldStack(content: @Composable () -> Unit) {
    Layout(content) { measurables, constraints ->
        val gap = FieldSpacing.roundToPx()
        val placeables = measurables.map { it.measure(constraints.copy(minHeight = 0)) }
        val width = placeables.maxOfOrNull { it.width } ?: constraints.minWidth
        val height = placeables.sumOf { it.height } + gap * (placeables.size - 1).coerceAtLeast(0)
        layout(
            width.coerceIn(constraints.minWidth, constraints.maxWidth),
            height.coerceIn(constraints.minHeight, constraints.maxHeight),
        ) {
            var y = 0
            placeables.forEach {
                it.place(0, y)
                y += it.height + gap
            }
        }
    }
}

/**
 * 无障碍合标开关设置行：整行声明 `Role.Switch` + `ToggleableState` 并承接点击，内层可视化 [Switch] 保留拖拽手势但清除独立语义， 避免 Miuix 原生
 * `SwitchPreference` 在无障碍树中额外暴露无标签的子开关节点。
 */
@Composable
fun SwitchPreference(
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    title: String,
    modifier: Modifier = Modifier,
    summary: String? = null,
    startAction: (@Composable () -> Unit)? = null,
    endActions: @Composable RowScope.() -> Unit = {},
    insideMargin: PaddingValues = BasicComponentDefaults.InsideMargin,
    enabled: Boolean = true,
) {
    BasicComponent(
        modifier =
            modifier.semantics(mergeDescendants = true) {
                role = Role.Switch
                toggleableState = ToggleableState(checked)
                if (!enabled) disabled()
            },
        title = title,
        summary = summary,
        startAction = startAction,
        endActions = {
            endActions()
            Switch(
                checked = checked,
                onCheckedChange = onCheckedChange,
                modifier = Modifier.clearAndSetSemantics {},
                enabled = enabled,
            )
        },
        insideMargin = insideMargin,
        onClick = if (enabled) ({ onCheckedChange(!checked) }) else null,
        enabled = enabled,
    )
}

@Composable
fun SwitchWithDividerPreference(
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    title: String,
    modifier: Modifier = Modifier,
    onClick: (() -> Unit)? = null,
    summary: String? = null,
) {
    BasicComponent(
        modifier = modifier,
        title = title,
        summary = summary,
        endActions = {
            VerticalDivider(
                Modifier.height(ZetaControlSize.Compact)
                    .padding(horizontal = ZetaSpacing.Md)
                    .align(Alignment.CenterVertically),
            )
            Switch(
                checked = checked,
                onCheckedChange = onCheckedChange,
                modifier = Modifier.semantics { contentDescription = title },
            )
        },
        onClick = onClick,
    )
}

/** 开关行，[isLoading] 时开关换成转圈、不能拨（等异步的设置生效）。 */
@Composable
fun SwitchLoadingPreference(
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    title: String,
    modifier: Modifier = Modifier,
    isLoading: Boolean = false,
    summary: String? = null,
    endActions: @Composable RowScope.() -> Unit = {},
    enabled: Boolean = true,
) {
    val effectiveEnabled = enabled && !isLoading
    BasicComponent(
        modifier =
            modifier.semantics(mergeDescendants = true) {
                role = Role.Switch
                toggleableState = ToggleableState(checked)
                if (!effectiveEnabled) disabled()
            },
        title = title,
        summary = summary,
        endActions = {
            endActions()
            if (isLoading) {
                LoadingSpinner(Modifier.align(Alignment.CenterVertically))
            } else {
                Switch(
                    checked = checked,
                    onCheckedChange = onCheckedChange,
                    modifier = Modifier.clearAndSetSemantics {},
                    enabled = enabled,
                )
            }
        },
        onClick = if (effectiveEnabled) ({ onCheckedChange(!checked) }) else null,
        enabled = effectiveEnabled,
    )
}

/**
 * 对话框表单里从固定几项里选一项的输入项：上面是和 [DialogTextField] 同款的小标题 [title]，下面是撑满一行的下拉入口（[DropdownPill]），点开的菜单
 * 盖在入口上，当前值 [value] 打勾。[enabled] 为 false 时点了不展开。
 */
@Composable
fun DropdownField(
    title: String,
    value: String,
    options: List<String>,
    onSelect: (String) -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
) {
    var expanded by remember { mutableStateOf(false) }
    val select by rememberUpdatedState(onSelect)
    val entries =
        remember(value, options) {
            listOf(
                MenuEntry(
                    items =
                        options.map { item ->
                            MenuItem(
                                text = item,
                                selected = item == value,
                                onClick = { select(item) },
                            )
                        },
                ),
            )
        }
    Column(modifier.fillMaxWidth()) {
        FieldLabel(title, Modifier.padding(bottom = ZetaSpacing.Xs))
        Box(Modifier.fillMaxWidth()) {
            DropdownPill(
                text = value,
                chevronDescription = title,
                onClick = { if (enabled) expanded = true },
                enabled = enabled,
                cornerRadius = ZetaCorner.Nested,
                modifier = Modifier.fillMaxWidth(),
            )
            AnchoredMenu(
                show = expanded && enabled,
                entries = entries,
                onDismiss = { expanded = false },
                coverAnchor = true,
            )
        }
    }
}
