package com.dzshzx.zeta.shots

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.OnGlassPanel
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 按钮栏样板：上半是页面、卡片上的（Miuix 普通文字按钮），下半是玻璃面板上的（玻璃按钮）；各画角色、忙碌、禁用、单个整宽；页面上另画侧栏多选那样窄栏里的四个并排。 */
class ButtonBarShots : ShotTest() {
    @Test
    fun buttonBar() {
        shoot("button-bar") {
            Column(
                Modifier.fillMaxSize().background(MiuixTheme.colorScheme.surface).padding(16.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Label("页面")
                Samples(narrow = true)
                Label("玻璃面板")
                Column(
                    Modifier.fillMaxWidth()
                        .background(
                            MiuixTheme.colorScheme.surfaceContainer,
                            RoundedCornerShape(24.dp),
                        )
                        .padding(16.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    OnGlassPanel { Samples(narrow = false) }
                }
            }
        }
    }
}

@Composable
private fun Samples(narrow: Boolean) {
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        ButtonBar(
            ButtonBarAction("取消") {},
            ButtonBarAction("确定", role = ButtonRole.Primary) {},
        )
        ButtonBar(
            ButtonBarAction("删除", role = ButtonRole.Destructive) {},
            ButtonBarAction("编辑", role = ButtonRole.Primary) {},
        )
        ButtonBar(
            ButtonBarAction("取消", enabled = false) {},
            ButtonBarAction("提交", role = ButtonRole.Primary, busy = true) {},
        )
        ButtonBar(
            ButtonBarAction("删除", enabled = false, role = ButtonRole.Destructive) {},
            ButtonBarAction("确定", enabled = false, role = ButtonRole.Primary) {},
        )
        ButtonBar(ButtonBarAction("使用这个目录", role = ButtonRole.Primary) {})
        if (narrow)
            ButtonBar(
                ButtonBarAction("取消归档") {},
                ButtonBarAction("导出") {},
                ButtonBarAction("结束", enabled = false) {},
                ButtonBarAction("删除", role = ButtonRole.Destructive) {},
                modifier = Modifier.width(NarrowPaneRow),
            )
    }
}

@Composable
private fun Label(text: String) {
    Text(
        text,
        style = MiuixTheme.textStyles.footnote2,
        color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
    )
}

/** 侧栏多选底部那一排在最窄的手机上的宽度：360dp 宽的屏幕上侧栏占 84%，再减去左右留白。 */
private val NarrowPaneRow = 270.dp
