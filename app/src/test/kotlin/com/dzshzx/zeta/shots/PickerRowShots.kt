package com.dzshzx.zeta.shots

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.junit4.AndroidComposeTestRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.SlashCommand
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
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
 * 「点一项选它」的行（PickerRow）的样板：picker-rows 是对话框里的几种用法（只有标题、标题加说明、两行标题、行首图标加等宽名字、行尾更多按钮、主题色标题），
 * 行里的内容和按钮栏左右对齐；picker-rows-pressed 按住其中一行，看高亮往两边伸出去；composer-slash 是输入框上方的斜杠命令提示，
 * composer-slash-pressed 按住其中一行，看可滚动列表里的高亮没被横向切掉。
 */
class PickerRowShots : ShotTest() {
    @Test
    fun pickerRows() {
        shoot("picker-rows") { SampleDialog() }
    }

    @Test
    fun pickerRowsPressed() {
        shoot("picker-rows-pressed", prepare = { press("周报") }) { SampleDialog() }
    }

    @Test
    fun composerSlash() {
        shootComposer("composer-slash", state = TextFieldState("/c"), commands = commands)
    }

    @Test
    fun composerSlashPressed() {
        shootComposer(
            "composer-slash-pressed",
            state = TextFieldState("/c"),
            commands = commands,
            prepare = { press("/clear") },
        )
    }

    private val commands =
        listOf(
            SlashCommand("compact", "压缩上下文，只留下摘要", "<说明>"),
            SlashCommand("clear", "清空对话", ""),
            SlashCommand("config", "Claude Code 配置", "key=value"),
            SlashCommand("cost", "", ""),
        )

    /** 上一种配色拍完时还按着：换配色重画后先取消那次按下。 */
    private var holding = false

    /** 在写着 [text] 的那一行上按下不松手。 */
    private fun AndroidComposeTestRule<*, *>.press(text: String) {
        onNodeWithText(text).performTouchInput {
            if (holding) cancel()
            down(center)
        }
        holding = true
    }
}

@Composable
private fun SampleDialog() {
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
                    PickerRow("../", onClick = {}, icon = MiuixSymbolIcons.Folder, monospace = true)
                    PickerRow(
                        "Download",
                        onClick = {},
                        icon = MiuixSymbolIcons.Folder,
                        monospace = true,
                    )
                    PickerRow("带行尾按钮", onClick = {}, subtitle = "按钮多出的一圈让回去，图标和按钮栏的右缘对齐") {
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
        ) {
            ButtonBar(
                ButtonBarAction("取消", onClick = {}),
                ButtonBarAction("确定", role = ButtonRole.Primary, onClick = {}),
            )
        }
    }
}
