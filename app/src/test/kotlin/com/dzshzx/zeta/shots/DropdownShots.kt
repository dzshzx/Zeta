package com.dzshzx.zeta.shots

import androidx.compose.runtime.Composable
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.SettingsIcon
import org.junit.Test

/**
 * 下拉选择行（[DropdownPreference]）样板：能点的、灰着的、认不出的值、值和菜单不一一对应的各一行；另两张是菜单展开的样子（分组、二级菜单、警示项、
 * 灰着但选中的项），以及认不出的值展开后哪项都不打勾。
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
                MenuItem("本对话全部放行（设置里已是全部放行）", enabled = false, selected = true),
                MenuItem("清除本对话设置", alert = true, onClick = {}),
            ),
        ),
    )
