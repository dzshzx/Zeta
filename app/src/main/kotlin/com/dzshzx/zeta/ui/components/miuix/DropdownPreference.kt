package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Box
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
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ZetaSpacing
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.DropdownArrowEndAction
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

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
                    items.mapIndexed { i, text ->
                        MenuItem(text, selected = i == selectedIndex, onClick = { onChange(i) })
                    },
                ),
            )
        }
    DropdownPreference(
        title,
        entries,
        items.getOrNull(selectedIndex) ?: unknownValue ?: Strings.commonUnknown(),
        modifier,
        summary,
        enabled,
        startAction = startAction,
    )
}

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
    var holdDown by remember { mutableStateOf(false) }
    val actualEnabled = enabled && entries.any { it.items.isNotEmpty() }
    LaunchedEffect(actualEnabled) { if (!actualEnabled) expanded = false }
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
            Box {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    if (!value.isNullOrEmpty()) {
                        Text(
                            value,
                            Modifier.padding(end = ZetaSpacing.Sm).weight(1f, fill = false),
                            color = valueColor.takeOrElse { color },
                            fontSize = MiuixTheme.textStyles.body2.fontSize,
                            textAlign = TextAlign.End,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    DropdownArrowEndAction(actionColor = color)
                }
                anchoredMenu(
                    show = expanded && actualEnabled,
                    entries = entries,
                    onDismiss = { expanded = false },
                    alignEnd = true,
                    onDismissFinished = { holdDown = false },
                    onPicked = { haptic.performHapticFeedback(HapticFeedbackType.Confirm) },
                )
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
}
