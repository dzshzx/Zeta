package com.dzshzx.zeta.shots

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.LabelPill
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.SelectPill
import com.dzshzx.zeta.ui.components.miuix.TextTag
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.SmallTitle
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 小胶囊样板：可选中（[SelectPill]）、点了做一件事（[ActionPill]）、只展示（[LabelPill]）三种，各画选中与未选中、带图标、载入态、置灰、 文字太长省略、带尾部；
 * 最后是比胶囊小一档的纯文字小标签（[TextTag]）。页面底板上和卡片里各放一排，看两种底色上的样子。
 */
class PillShots : ShotTest() {
    @Test
    fun pills() {
        shoot("pills") { PillsPage() }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun Specimens(content: @Composable () -> Unit) {
    FlowRow(
        modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        content()
    }
}

@Composable
private fun PillsPage() {
    MiuixPage(title = "小胶囊") {
        item {
            Column {
                SmallTitle("可选中")
                Specimens {
                    SelectPill("全部", selected = true, onClick = {})
                    SelectPill("alpha", selected = false, onClick = {})
                    SelectPill("跟随最新", selected = true, onClick = {}, icon = ZetaIcons.Clock)
                    SelectPill("一", selected = true, onClick = {})
                    SelectPill("二", selected = false, onClick = {})
                    SelectPill("置灰", selected = false, onClick = {}, enabled = false)
                    SelectPill("置灰选中", selected = true, onClick = {}, enabled = false)
                }
                SmallTitle("点了做一件事")
                Specimens {
                    ActionPill("家目录", onClick = {})
                    ActionPill("Zeta", onClick = {}, icon = ZetaIcons.Clock)
                    ActionPill("载入图片 example.com", onClick = {}, icon = MiuixSymbolIcons.Image)
                    ActionPill("载入更早的记录", onClick = {}, loading = true)
                    ActionPill("根目录", onClick = {}, enabled = false)
                }
                SmallTitle("只展示")
                Specimens {
                    LabelPill("notes.md", icon = MiuixSymbolIcons.File)
                    LabelPill("workspace", icon = MiuixSymbolIcons.Folder)
                    LabelPill("图片无法显示", icon = ZetaIcons.ImageOff)
                    LabelPill(
                        "一个名字很长很长很长很长很长的附件-final-v2.tar.gz",
                        modifier = Modifier.widthIn(max = 220.dp),
                        icon = MiuixSymbolIcons.File,
                        overflow = TextOverflow.MiddleEllipsis,
                    )
                    LabelPill("report.pdf", onClick = {}, trailing = { TrailingCopy() })
                }
                SmallTitle("纯文字小标签")
                Specimens {
                    TextTag("交办")
                    TextTag("#design")
                    TextTag("Read", mono = true)
                    TextTag("Bash(git status:*)", mono = true)
                }
            }
        }
        item {
            PreferenceGroup(title = "卡片里") {
                item {
                    Specimens {
                        SelectPill("一", selected = true, onClick = {})
                        SelectPill("二", selected = false, onClick = {})
                        ActionPill("家目录", onClick = {}, icon = ZetaIcons.Clock)
                        ActionPill("载入中", onClick = {}, loading = true)
                        LabelPill("notes.md", icon = MiuixSymbolIcons.File)
                        TextTag("交办")
                    }
                }
            }
        }
    }
}

@Composable
private fun TrailingCopy() {
    Icon(
        imageVector = MiuixSymbolIcons.Copy,
        contentDescription = null,
        modifier = Modifier.size(13.dp),
        tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
    )
}
