package com.dzshzx.zeta.shots

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.SlashCommand
import com.dzshzx.zeta.ui.components.miuix.DialogContentPadding
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageDialog
import com.dzshzx.zeta.ui.components.miuix.PickerRow
import com.dzshzx.zeta.ui.components.miuix.RowMoreMenu
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 「点一项选它」的行（PickerRow）的样板：picker-rows 是对话框里的几种用法（只有标题、标题加说明、两行标题、行首图标加等宽名字、行尾更多按钮、主题色标题）；
 * composer-slash 是输入框上方的斜杠命令提示。
 */
class PickerRowShots : ShotTest() {
    @Test
    fun pickerRows() {
        shoot("picker-rows") {
            Scaffold {
                PageDialog(
                    show = true,
                    onDismissRequest = {},
                    title = "挑一项的行",
                    customContent = {
                        Column(Modifier.padding(horizontal = DialogContentPadding)) {
                            PickerRow("只有标题", onClick = {})
                            PickerRow("周报", onClick = {}, subtitle = "汇总这周的提交和改动，按项目分组，每组三五行。")
                            PickerRow(
                                "没起名字时直接显示内容，最多两行，再长的部分用省略号收尾，不会把行撑得太高",
                                onClick = {},
                                titleMaxLines = 2,
                            )
                            PickerRow(
                                "../",
                                onClick = {},
                                icon = MiuixSymbolIcons.Folder,
                                monospace = true,
                            )
                            PickerRow(
                                "Download",
                                onClick = {},
                                icon = MiuixSymbolIcons.Folder,
                                monospace = true,
                            )
                            PickerRow("带行尾按钮", onClick = {}, subtitle = "按钮多出的一圈让回去，图标和文字的右缘对齐") {
                                RowMoreMenu(
                                    "更多",
                                    listOf(MenuEntry(listOf(MenuItem("编辑", onClick = {})))),
                                    modifier = Modifier.offset(x = 8.dp),
                                    size = IconButtonSize.Medium,
                                )
                            }
                            PickerRow(
                                "/compact",
                                onClick = {},
                                subtitle = "主题色标题：命令名要醒目",
                                titleColor = MiuixTheme.colorScheme.primary,
                            )
                        }
                    },
                    content = {},
                )
            }
        }
    }

    @Test
    fun composerSlash() {
        shootComposer(
            "composer-slash",
            state = TextFieldState("/c"),
            commands =
                listOf(
                    SlashCommand("compact", "压缩上下文，只留下摘要", "<说明>"),
                    SlashCommand("clear", "清空对话", ""),
                    SlashCommand("config", "Claude Code 配置", "key=value"),
                    SlashCommand("cost", "", ""),
                ),
        )
    }
}
