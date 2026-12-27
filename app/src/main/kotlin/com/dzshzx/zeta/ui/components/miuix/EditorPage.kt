package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.LocalPageLeaving

/**
 * 通用表单编辑页帧：统一顶栏保存按钮、未保存改动时的返回键/顶栏返回拦截，以及 [DiscardChangesDialog] 确认框。
 *
 * [interceptBack] 用于页面内打开了子选择页（例如通知触发的应用选择器）时临时让出系统返回键。
 */
@Composable
fun EditorPage(
    title: String,
    dirty: Boolean,
    canSave: Boolean,
    onSave: () -> Unit,
    onBack: () -> Unit,
    saveDescription: String = Strings.commonSave(),
    saving: Boolean = false,
    interceptBack: Boolean = true,
    dialogs: @Composable () -> Unit = {},
    content: LazyListScope.() -> Unit,
) {
    var confirmLeave by remember { mutableStateOf(false) }
    val leave = { if (dirty) confirmLeave = true else onBack() }
    val leaving = LocalPageLeaving.current
    BackHandler(enabled = interceptBack && dirty && !confirmLeave && !leaving) {
        confirmLeave = true
    }
    MiuixPage(
        title = title,
        onBack = leave,
        actions = {
            IconActionButton(
                icon = MiuixSymbolIcons.Ok,
                contentDescription = saveDescription,
                enabled = canSave,
                busy = saving,
                onClick = onSave,
            )
        },
        dialogs = {
            dialogs()
            DiscardChangesDialog(
                show = confirmLeave,
                onDiscard = {
                    confirmLeave = false
                    onBack()
                },
                onDismiss = { confirmLeave = false },
            )
        },
        content = content,
    )
}
