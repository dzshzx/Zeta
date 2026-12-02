package com.dzshzx.zeta.shots

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.ui.chat.EffortGauges
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.drawnZetaIcons
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.icon.MiuixIcons
import top.yukonga.miuix.kmp.icon.extended.Copy
import top.yukonga.miuix.kmp.icon.extended.File
import top.yukonga.miuix.kmp.icon.extended.Folder
import top.yukonga.miuix.kmp.icon.extended.Search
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
                "Miuix 复制" to MiuixIcons.Copy,
                "Miuix 文件" to MiuixIcons.File,
                "Miuix 文件夹" to MiuixIcons.Folder,
                "Miuix 搜索" to MiuixIcons.Search,
            )
        val efforts = EffortGauges.mapIndexed { level, icon -> "强度 $level" to icon }
        val all = reference + drawnZetaIcons() + efforts
        shoot("zeta-icons") {
            Column(
                Modifier.fillMaxWidth().background(MiuixTheme.colorScheme.surface).padding(12.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                all.chunked(6).forEach { row ->
                    Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                        row.forEach { (name, icon) ->
                            Column(
                                Modifier.width(60.dp),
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
                                    style = MiuixTheme.textStyles.footnote1.copy(fontSize = 9.sp),
                                    color = MiuixTheme.colorScheme.onBackgroundVariant,
                                    textAlign = TextAlign.Center,
                                    maxLines = 1,
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}
