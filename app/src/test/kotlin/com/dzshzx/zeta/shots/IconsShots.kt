package com.dzshzx.zeta.shots

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.ui.chat.effortGauge
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.drawnZetaIcons
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 自画图标（[ZetaIcons]）一览：每个都画出来，最后一行是思考强度刻度表的各种样子（0 是不知道档位）， 开头几个是 Miuix
 * 自带的图标，用来比粗细、大小。新加的图标不用登记，按反射列出来；图形边界由 ZetaIconsTest 核对。
 */
class IconsShots : ShotTest() {
    @Test
    fun icons() {
        val reference =
            listOf(
                "Miuix 复制" to MiuixSymbolIcons.Copy,
                "Miuix 文件" to MiuixSymbolIcons.File,
                "Miuix 文件夹" to MiuixSymbolIcons.Folder,
                "Miuix 搜索" to MiuixSymbolIcons.Search,
            )
        val efforts =
            (0..4).map { "强度 $it/4" to effortGauge(it, 4) } +
                listOf(
                    "强度 0/6" to effortGauge(0, 6),
                    "强度 3/3" to effortGauge(3, 3),
                    "强度 5/5" to effortGauge(5, 5),
                    "强度 6/6" to effortGauge(6, 6),
                )
        val all = reference + drawnZetaIcons() + efforts
        shoot("zeta-icons") {
            SpecimenPage(spacing = 10.dp) {
                all.chunked(PerRow).forEach { row ->
                    Row {
                        row.forEach { (name, icon) ->
                            Column(
                                Modifier.width(CellWidth),
                                horizontalAlignment = Alignment.CenterHorizontally,
                            ) {
                                Icon(
                                    imageVector = icon,
                                    contentDescription = name,
                                    modifier = Modifier.size(24.dp),
                                    tint = MiuixTheme.colorScheme.onBackground,
                                )
                                Text(
                                    text = name,
                                    modifier = Modifier.padding(top = 3.dp),
                                    style = MiuixTheme.textStyles.footnote1.copy(fontSize = 8.sp),
                                    color = MiuixTheme.colorScheme.onBackgroundVariant,
                                    textAlign = TextAlign.Center,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

/** 一行放几个：五个一行，每格 [CellWidth]，最长的名字（CheckboxBlank、HarnessClaude、ShieldCheck）按 8sp 也放得下，不被截成半个词。 */
private const val PerRow = 5

private val CellWidth = 74.dp
