package com.dzshzx.zeta.shots

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.miuix.AnchoredMenu
import com.dzshzx.zeta.ui.components.miuix.DropdownPill
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.SettingsIcon
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import org.junit.Test
import top.yukonga.miuix.kmp.basic.CardDefaults
import top.yukonga.miuix.kmp.basic.SmallTitle

/**
 * 下拉选择行（[DropdownPreference]）样板：能点的、灰着的、认不出的值、值和菜单不一一对应的各一行；另两张是菜单展开的样子（分组、二级菜单、警示项、
 * 灰着但选中的项），以及认不出的值展开后哪项都不打勾。带下拉的入口（[DropdownPill]）另有两张。
 */
class DropdownShots : ShotTest() {
    @Test
    fun rows() {
        shoot("dropdown-rows") { RowsPage() }
    }

    @Test
    fun open() {
        shoot("dropdown-open", prepare = { tap("分组菜单") }) { RowsPage() }
    }

    @Test
    fun openUnknown() {
        shoot("dropdown-open-unknown", prepare = { tap("认不出的值") }) { RowsPage() }
    }

    /** 带下拉的入口（[DropdownPill]）：胶囊和超椭圆矩形两种形状，带不带图标、文字太长截断。 */
    @Test
    fun pills() {
        shoot("dropdown-pills") { PillsPage() }
    }

    @Test
    fun pillOpen() {
        shoot("dropdown-pill-open", prepare = { tap("样板设备") }) { PillsPage() }
    }
}

@Composable
private fun PillsPage() {
    MiuixPage(title = "带下拉的入口") {
        item {
            Column(
                Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                SmallTitle("胶囊")
                DropdownPill("Opus 5.5", "换模型", {}, leadIcon = ZetaIcons.Sparkle)
                DropdownPill("Claude Code · Opus 5.5", "换模型", {}, showIndication = false)
                DropdownPill(
                    "名字很长很长很长很长很长很长很长的一台远程设备",
                    "换设备",
                    {},
                    leadIcon = ZetaIcons.Globe,
                )
                DropdownPill("Claude Code · claude-sonnet-4-5-20250929-very-long-model", "换模型", {})
                SmallTitle("超椭圆矩形（侧栏顶部）")
                Box {
                    var open by remember { mutableStateOf(false) }
                    DropdownPill(
                        "样板设备",
                        "换设备",
                        { open = true },
                        leadIcon = ZetaIcons.Globe,
                        cornerRadius = CardDefaults.CornerRadius,
                    )
                    AnchoredMenu(
                        show = open,
                        entries =
                            listOf(
                                MenuEntry(
                                    listOf(
                                        MenuItem("样板设备", ZetaIcons.Globe, {}, selected = true),
                                        MenuItem("这台手机", summary = "本机", onClick = {}),
                                    ),
                                ),
                            ),
                        onDismiss = { open = false },
                        coverAnchor = true,
                    )
                }
            }
        }
    }
}

private val Themes = listOf("跟随系统", "浅色", "深色")

@Composable
private fun RowsPage() {
    MiuixPage(title = "下拉选择行") {
        item {
            PreferenceGroup(title = "能点") {
                item { DropdownPreference("深色模式", Themes, 0, {}) }
                item {
                    DropdownPreference(
                        "认不出的值",
                        listOf("跟随 Claude Code", "Opus", "Sonnet"),
                        -1,
                        {},
                        summary = "存着的值不在选项里，照原样显示",
                        unknownValue = "claude-legacy-2",
                    )
                }
                item { DropdownPreference("闲置超时", Themes, -1, {}, summary = "没给原值时显示「未知」") }
                item {
                    DropdownPreference(
                        "分组菜单",
                        PermissionEntries,
                        value = "自动判断",
                        summary = "分组、二级菜单、警示项",
                    )
                }
                item {
                    DropdownPreference(
                        "共享文件夹",
                        listOf(MenuEntry(listOf(MenuItem("复制挂载点路径", onClick = {})))),
                        value = "可读写",
                        summary = "/storage/emulated/0/Documents/很长的文件夹名字会折到下一行",
                    )
                }
            }
        }
        item {
            PreferenceGroup(title = "灰着") {
                item { DropdownPreference("深色模式", Themes, 0, {}, enabled = false) }
                item {
                    DropdownPreference(
                        "压缩时机",
                        Themes,
                        2,
                        {},
                        enabled = false,
                        summary = "关掉自动压缩时不能选",
                        startAction = { SettingsIcon(MiuixSymbolIcons.Tune, enabled = false) },
                    )
                }
                item { DropdownPreference("没有选项", emptyList<MenuEntry>(), value = "无") }
            }
        }
    }
}

private val PermissionEntries =
    listOf(
        MenuEntry(
            listOf(
                MenuItem("自动判断", selected = true, onClick = {}),
                MenuItem("计划模式", onClick = {}),
                MenuItem(
                    "更多模式",
                    summary = "自动接受编辑",
                    children = listOf(MenuEntry(listOf(MenuItem("自动接受编辑", onClick = {})))),
                ),
            ),
        ),
        MenuEntry(
            listOf(
                MenuItem(
                    "本对话全部放行",
                    summary = "设置里已是全部放行",
                    enabled = false,
                    selected = true,
                ),
                MenuItem("清除本对话设置", alert = true, onClick = {}),
            ),
        ),
    )
