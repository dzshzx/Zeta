package com.dzshzx.zeta.shots

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.StatusDotLabel
import com.dzshzx.zeta.ui.components.StatusMark
import com.dzshzx.zeta.ui.components.StatusMarkKind
import com.dzshzx.zeta.ui.components.StatusMarkSize
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ChatStrip
import com.dzshzx.zeta.ui.components.miuix.ChatStripAction
import com.dzshzx.zeta.ui.components.miuix.ChatStripDivider
import com.dzshzx.zeta.ui.components.miuix.ChatStripItem
import com.dzshzx.zeta.ui.components.miuix.Chevron
import com.dzshzx.zeta.ui.components.miuix.FoldBlock
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderLevel
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderRow
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.nestedBlock
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Card
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 可折叠块的标题行（FoldHeader.kt）和输入栏上方的条（ChatStrip.kt）的样板：卡片头、步骤行两个层级，收着、展开、不能展开、在跑几种样子；
 * 条的一行、可点的一行，展开后条里的列表行。
 */
class FoldPartsShots : ShotTest() {
    @Test
    fun foldHeaders() {
        shoot("fold-headers") {
            val colors = MiuixTheme.colorScheme
            Column(
                Modifier.fillMaxSize().background(colors.surface).padding(20.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Card(Modifier.fillMaxWidth()) {
                    FoldHeaderRow(MiuixSymbolIcons.SelectAll, "卡片头 · 收着", false, onClick = {})
                }
                Card(Modifier.fillMaxWidth()) {
                    FoldHeaderRow(
                        ZetaIcons.Lightbulb,
                        "卡片头 · 展开、在跑",
                        true,
                        onClick = {},
                        iconTint = colors.primary,
                        active = true,
                        trailing = { Note("12s") },
                    )
                    Column(Modifier.padding(start = 14.dp, end = 14.dp, bottom = 8.dp)) {
                        FoldHeaderRow(
                            MiuixSymbolIcons.Edit,
                            "步骤行 · 收着",
                            false,
                            onClick = {},
                            level = FoldHeaderLevel.Step,
                        )
                        FoldBlock(
                            open = true,
                            header = {
                                FoldHeaderRow(
                                    ZetaIcons.Lightbulb,
                                    "步骤行 · 展开",
                                    true,
                                    onClick = {},
                                    level = FoldHeaderLevel.Step,
                                )
                            },
                        ) {
                            Text(
                                "展开的内嵌块：左缘对行首图标，右缘对箭头",
                                style = MiuixTheme.textStyles.footnote1,
                                color = colors.onBackground,
                                modifier = Modifier.fillMaxWidth().nestedBlock().padding(10.dp),
                            )
                        }
                        FoldHeaderRow(
                            MiuixSymbolIcons.Search,
                            "步骤行 · 不能展开",
                            null,
                            onClick = null,
                            level = FoldHeaderLevel.Step,
                        )
                    }
                }
                Card(Modifier.fillMaxWidth()) {
                    FoldHeaderRow(MiuixSymbolIcons.MindMap, "卡片头 · 不能展开", null, onClick = null)
                }
            }
        }
    }

    @Test
    fun chatStrips() {
        shoot("chat-strip-parts") {
            val colors = MiuixTheme.colorScheme
            Column(
                Modifier.fillMaxSize().background(colors.surface).padding(12.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                ChatStrip {
                    StatusDotLabel(StatusTone.Running, "一行的条")
                    Spacer(Modifier.width(8.dp))
                    Text(
                        "成句的说明用读得清的灰",
                        style = MiuixTheme.textStyles.footnote1,
                        color = colors.onSurfaceVariantSummary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    ChatStripAction(MiuixSymbolIcons.Close1, "关闭") {}
                }
                ChatStrip(
                    onClick = {},
                    below = {
                        ChatStripDivider()
                        ChatStripItem(leading = { Mark(StatusMarkKind.Done) }) { style ->
                            Text("做完的一项", style = style, color = colors.onSurfaceVariantSummary)
                        }
                        ChatStripItem(leading = { Mark(StatusMarkKind.Running) }) { style ->
                            Text(
                                "正在做的一项，字多时折行，记号对着第一行：" + "折到第二行看看对得齐不齐",
                                style = style.copy(fontWeight = FontWeight.Medium),
                                color = colors.onBackground,
                            )
                        }
                        ChatStripDivider()
                        ChatStripItem(
                            leading = {
                                Text(
                                    "2",
                                    style = MiuixTheme.textStyles.footnote2,
                                    color = colors.onBackgroundVariant,
                                )
                            },
                            onClick = {},
                            trailing = { ChatStripAction(MiuixSymbolIcons.Close1, "删掉") {} },
                        ) { style ->
                            Text("带行尾图标键的一行", style = style, color = colors.onBackground)
                        }
                    },
                ) {
                    Mark(StatusMarkKind.Running)
                    Spacer(Modifier.width(8.dp))
                    Text(
                        "整行可点、展开了的条",
                        style = MiuixTheme.textStyles.body2,
                        color = colors.onBackground,
                        modifier = Modifier.weight(1f),
                    )
                    Chevron(true)
                    ChatStripAction(MiuixSymbolIcons.Close1, "关闭") {}
                }
            }
        }
    }
}

@Composable
private fun Note(text: String) {
    Text(
        text,
        style = MiuixTheme.textStyles.footnote1,
        color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
        modifier = Modifier.padding(start = 8.dp),
    )
}

@Composable
private fun Mark(kind: StatusMarkKind) {
    StatusMark(kind, StatusMarkSize.Regular)
}
