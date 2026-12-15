package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier

/**
 * 带取消和确认按钮的表单面板。由调用方控制 [show] 和提交时的 [confirmText]。 内容不合法时只关掉 [confirmEnabled]，提交中用 [busy]
 * 同时禁止确认、取消、下滑和返回。 滚轮等自行消费滑动的内容传 [scrollable] = false。
 */
@Composable
fun ConfirmSheet(
    show: Boolean,
    title: String?,
    confirmText: String,
    onConfirm: () -> Unit,
    onDismissRequest: () -> Unit,
    modifier: Modifier = Modifier,
    confirmEnabled: Boolean = true,
    busy: Boolean = false,
    scrollable: Boolean = true,
    content: @Composable ColumnScope.() -> Unit,
) {
    PageBottomSheet(
        show = show,
        onDismissRequest = { if (!busy) onDismissRequest() },
        modifier = modifier,
        title = title,
        allowDismiss = !busy,
        enableNestedScroll = scrollable,
        scrollable = scrollable,
        bottomBar = {
            ConfirmButtonBar(
                confirmText = confirmText,
                onConfirm = onConfirm,
                onDismissRequest = onDismissRequest,
                confirmEnabled = confirmEnabled && !busy,
                cancelEnabled = !busy,
            )
        },
        content = content,
    )
}
