package com.dzshzx.zeta.shots

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.baseSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.cardSurface
import com.dzshzx.zeta.ui.components.miuix.floatSurface
import com.dzshzx.zeta.ui.components.miuix.nestedBlock
import com.dzshzx.zeta.ui.components.miuix.paneBaseColor
import com.dzshzx.zeta.ui.components.miuix.paneCardColor
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Card
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 表面样板：底板上放分组卡，分组卡里放内嵌块（最多这两层），浮层面板，以及深色下提一档的侧栏和它里面的卡片。 定义在 Surfaces.kt。 */
class SurfaceShots : ShotTest() {
    @Test
    fun surfaces() {
        shoot("surfaces") {
            Column(
                Modifier.fillMaxSize().background(baseSurfaceColor()).padding(12.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Label("底板（页面、弹层的底）")
                Card(Modifier.fillMaxWidth()) {
                    Column(
                        Modifier.padding(16.dp),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Body("分组卡（Miuix Card）")
                        Body(
                            "卡片里的内嵌块：等宽块、文件改动、代码块",
                            Modifier.fillMaxWidth().nestedBlock().padding(12.dp),
                        )
                    }
                }
                Body(
                    "浮层：输入栏一带的面板",
                    Modifier.fillMaxWidth()
                        .floatSurface(SquircleShape(ZetaCorner.XL))
                        .padding(16.dp),
                )
                Body(
                    "浮层：悬浮窗面板（带阴影）",
                    Modifier.fillMaxWidth()
                        .padding(vertical = 8.dp)
                        .floatSurface(SquircleShape(ZetaCorner.XXL), elevation = 12.dp)
                        .padding(16.dp),
                )
                Row(Modifier.fillMaxWidth()) {
                    Column(
                        Modifier.weight(1f).background(paneBaseColor()).padding(12.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Label("侧栏底板")
                        Body(
                            "侧栏里的卡",
                            Modifier.fillMaxWidth().cardSurface(paneCardColor()).padding(12.dp),
                        )
                    }
                    Column(Modifier.weight(1f).padding(12.dp)) { Label("聊天页（底板）") }
                }
            }
        }
    }
}

@Composable
private fun Label(text: String) {
    Text(
        text,
        Modifier.padding(horizontal = 4.dp),
        style = MiuixTheme.textStyles.footnote1,
        color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
    )
}

@Composable
private fun Body(text: String, modifier: Modifier = Modifier) {
    Text(
        text,
        modifier,
        style = MiuixTheme.textStyles.body2,
        color = MiuixTheme.colorScheme.onSurface,
    )
}
