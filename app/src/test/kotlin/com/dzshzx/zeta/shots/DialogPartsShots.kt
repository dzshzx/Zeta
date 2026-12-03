package com.dzshzx.zeta.shots

import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DialogOptionKind
import com.dzshzx.zeta.ui.components.miuix.DialogOptionRow
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold

/** 对话框内容零件的样板：单选、复选、开关行的选中与未选中，放在确认对话框的选项行插槽里（行铺满面板整宽，文字和标题对齐）。 */
class DialogPartsShots : ShotTest() {
    @Test
    fun dialogParts() {
        shoot("dialog-parts") { Scaffold { SampleDialog() } }
    }
}

@Composable
private fun SampleDialog() {
    var choice by remember { mutableStateOf(0) }
    var checked by remember { mutableStateOf(true) }
    var switched by remember { mutableStateOf(false) }
    ConfirmDialog(
        show = true,
        title = "对话框零件",
        summary = "选项行在确认对话框里",
        confirmText = "确定",
        onConfirm = {},
        onDismissRequest = {},
        options = {
            DialogOptionRow(
                title = "单选：选中",
                summary = "选中时右边打勾",
                checked = choice == 0,
                onCheckedChange = { choice = 0 },
            )
            DialogOptionRow(
                title = "单选：未选中（不画圆环）",
                checked = choice == 1,
                onCheckedChange = { choice = 1 },
            )
            DialogOptionRow(
                title = "复选：勾上",
                checked = checked,
                onCheckedChange = { checked = it },
                kind = DialogOptionKind.Checkbox,
            )
            DialogOptionRow(
                title = "复选：没勾",
                checked = !checked,
                onCheckedChange = { checked = !it },
                kind = DialogOptionKind.Checkbox,
            )
            DialogOptionRow(
                title = "开关",
                summary = "关着",
                checked = switched,
                onCheckedChange = { switched = it },
                kind = DialogOptionKind.Switch,
            )
            DialogOptionRow(
                title = "开关：不可用",
                checked = true,
                onCheckedChange = {},
                kind = DialogOptionKind.Switch,
                enabled = false,
            )
        },
    )
}
