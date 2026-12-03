package com.dzshzx.zeta.shots

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.miuix.MonoBlock
import com.dzshzx.zeta.ui.components.miuix.baseSurfaceColor
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Card
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 文字零件的样板：等宽块（MonoBlock.kt）。 */
class TextPartsShots : ShotTest() {
    @Test
    fun monoBlocks() {
        shoot("parts-mono-block") {
            Page {
                Label("短的：一行命令")
                Card(Modifier.fillMaxWidth()) {
                    MonoBlock("git status --short", Modifier.padding(16.dp))
                }
                Label("宽的：右边渐隐，左右滚")
                Card(Modifier.fillMaxWidth()) {
                    MonoBlock(
                        """{"command": "find . -name '*.kt' -not -path './build/*' | xargs grep -n MonoBlock", "timeout": 120000}""",
                        Modifier.padding(16.dp),
                    )
                }
                Label("高的：最高 260dp，底下渐隐，上下滚")
                MonoBlock(
                    (1..30).joinToString("\n") { "line $it: val answer = compute($it) * 42" },
                )
            }
        }
    }
}

@Composable
private fun Page(content: @Composable () -> Unit) {
    Column(
        Modifier.fillMaxSize().background(baseSurfaceColor()).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        content()
    }
}

@Composable
private fun Label(text: String) {
    Text(
        text,
        style = MiuixTheme.textStyles.footnote1,
        color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
    )
}
