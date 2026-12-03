package com.dzshzx.zeta.shots

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.TextField
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 输入框样板：组件层 [TextField] 的各档位和状态各一格——常规与紧凑、带标题、前置图标、密码、清除键和调用方的行尾内容并排、行尾报错、禁用、
 * 多行；带标题的那格聚焦着。每格上面一行小字写这格画的是什么。
 */
class TextFieldShots : ShotTest() {
    @Test
    fun textFields() {
        shoot("text-fields") {
            Column(
                Modifier.fillMaxSize()
                    .background(MiuixTheme.colorScheme.background)
                    .padding(horizontal = 12.dp, vertical = 16.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Sample("常规，空着显示占位提示") {
                    TextField(value = "", onValueChange = {}, label = "https://", singleLine = true)
                }
                Sample("带标题（标题在框上方），聚焦") {
                    val focus = remember { FocusRequester() }
                    LaunchedEffect(focus) { focus.requestFocus() }
                    TextField(
                        value = "code-reviewer",
                        onValueChange = {},
                        modifier = Modifier.focusRequester(focus),
                        title = "名称",
                        singleLine = true,
                    )
                }
                Sample("密码：遮住，末尾是显示切换键") {
                    TextField(
                        value = "secret-token",
                        onValueChange = {},
                        label = "密钥",
                        password = true,
                        singleLine = true,
                    )
                }
                Sample("清除键和调用方的行尾内容并排") {
                    TextField(
                        value = "/workspace/notes",
                        onValueChange = {},
                        showClearButton = true,
                        singleLine = true,
                        trailingIcon = { Tail("文件夹", MiuixTheme.colorScheme.primary) },
                    )
                }
                Sample("行尾报错") {
                    TextField(
                        value = "/workspace/missing",
                        onValueChange = {},
                        showClearButton = true,
                        singleLine = true,
                        trailingIcon = { Tail("不存在", MiuixTheme.colorScheme.error) },
                    )
                }
                Sample("禁用") {
                    TextField(
                        value = "只读的值",
                        onValueChange = {},
                        enabled = false,
                        showClearButton = true,
                        password = true,
                        singleLine = true,
                    )
                }
                Sample("多行") {
                    TextField(
                        value = "第一行\n第二行\n第三行",
                        onValueChange = {},
                        label = "提示词",
                        minLines = 2,
                        maxLines = 4,
                    )
                }
                Sample("紧凑，前置图标加清除键（浏览器地址栏、悬浮层）") {
                    TextField(
                        value = "example.com",
                        onValueChange = {},
                        compact = true,
                        leadingIcon = MiuixSymbolIcons.Lock,
                        showClearButton = true,
                        singleLine = true,
                    )
                }
                Sample("紧凑，空着") {
                    TextField(
                        value = "",
                        onValueChange = {},
                        label = "搜索或输入网址",
                        compact = true,
                        leadingIcon = ZetaIcons.Globe,
                        singleLine = true,
                    )
                }
            }
        }
    }
}

/** 一格样板：上面一行说明，下面是横向撑满的输入框。 */
@Composable
private fun Sample(caption: String, field: @Composable () -> Unit) {
    Column(Modifier.fillMaxWidth()) {
        Text(
            caption,
            style = MiuixTheme.textStyles.footnote2,
            color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
            modifier = Modifier.padding(bottom = 4.dp),
        )
        field()
    }
}

@Composable
private fun Tail(text: String, color: Color) {
    Text(
        text,
        style = MiuixTheme.textStyles.footnote1,
        color = color,
        maxLines = 1,
        modifier = Modifier.padding(start = 8.dp),
    )
}
