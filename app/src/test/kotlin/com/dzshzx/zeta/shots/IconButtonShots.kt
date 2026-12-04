package com.dzshzx.zeta.shots

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import org.junit.Test
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 平的图标按钮样板：每个尺寸档位一行，并排画出平时、主题色、开启态、不能点、常驻底色几种样子。 */
class IconButtonShots : ShotTest() {
    @Test
    fun iconButtons() {
        shoot("icon-buttons") {
            val colors = MiuixTheme.colorScheme
            SpecimenPage(spacing = 18.dp) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    SpecimenLabel("档位", Modifier.width(NameWidth))
                    Columns.forEach { SpecimenLabel(it, Modifier.width(CellWidth)) }
                }
                IconButtonSize.entries.forEach { size ->
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        SpecimenLabel(
                            "${size.name} ${size.box.value.toInt()}/${size.icon.value.toInt()}",
                            Modifier.width(NameWidth),
                        )
                        Cell {
                            FlatIconButton(
                                MiuixSymbolIcons.Copy,
                                "平时",
                                size,
                                tint = colors.onBackgroundVariant,
                            ) {}
                        }
                        Cell {
                            FlatIconButton(
                                MiuixSymbolIcons.Forward,
                                "主题色",
                                size,
                                tint = colors.primary,
                            ) {}
                        }
                        Cell {
                            FlatIconButton(
                                MiuixSymbolIcons.Ok,
                                "开启",
                                size,
                                selected = true,
                                tint = colors.onBackgroundVariant,
                            ) {}
                        }
                        Cell {
                            FlatIconButton(
                                MiuixSymbolIcons.Refresh,
                                "不能点",
                                size,
                                enabled = false,
                            ) {}
                        }
                        Cell {
                            FlatIconButton(
                                MiuixSymbolIcons.Close1,
                                "常驻底色",
                                size,
                                backgroundColor = colors.secondaryVariant,
                            ) {}
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun Cell(content: @Composable () -> Unit) {
    Box(Modifier.width(CellWidth), contentAlignment = Alignment.CenterStart) { content() }
}

private val Columns = listOf("平时", "主题色", "开启", "不能点", "带底色")
private val NameWidth = 86.dp
private val CellWidth = 52.dp
