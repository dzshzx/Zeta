package com.dzshzx.zeta.shots

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.DialogContentPadding
import com.dzshzx.zeta.ui.components.miuix.DialogOptionKind
import com.dzshzx.zeta.ui.components.miuix.DialogOptionRow
import com.dzshzx.zeta.ui.components.miuix.DialogSectionTitle
import com.dzshzx.zeta.ui.components.miuix.PageDialog
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold

/** 对话框内容零件的样板：一组的小标题（带说明、带报错），单选、复选、开关行的选中与未选中（行铺满面板整宽，文字和标题对齐），小号说明和报错。 */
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
    val inset = Modifier.padding(horizontal = DialogContentPadding)
    PageDialog(
        show = true,
        onDismissRequest = {},
        title = "对话框零件",
        customContent = {
            Column {
                DialogSectionTitle("一组单选的小标题", inset, summary = "小标题下面的说明")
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
                DialogSectionTitle("复选和开关", inset, summary = "填得不对时的报错", error = true)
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
                SmallNote("小号说明：卡片、对话框、面板里的一句补充", inset)
                SmallNote("小号报错：读不出来", inset, error = true)
                SmallNote("/sdcard/Download（等宽的路径）", inset, mono = true)
            }
        },
    ) {
        ButtonBar(
            ButtonBarAction("取消", onClick = {}),
            ButtonBarAction("确定", role = ButtonRole.Primary, onClick = {}),
        )
    }
}
