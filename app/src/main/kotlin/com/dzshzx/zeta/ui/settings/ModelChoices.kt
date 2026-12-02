package com.dzshzx.zeta.ui.settings

import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem

/**
 * 模型选择菜单：[lead]（如「默认」或「跟随」项）置顶，随后是 [orchestrators]（非空时收进「Orchestrator」二级菜单）、 [latest] 直接列出的各项，以及
 * [older]（非空时末尾收进「更多模型」二级菜单）。已选项落在二级菜单里时，对应父项下面写着它。 顶栏的模型菜单和设置里的模型下拉都用它。
 */
fun <V : String?> choiceEntries(
    latest: List<Pair<V, String>>,
    older: List<Pair<V, String>> = emptyList(),
    selected: V?,
    onPick: (V) -> Unit,
    lead: List<Pair<V, String>> = emptyList(),
    orchestrators: List<Pair<V, String>> = emptyList(),
): List<MenuEntry> {
    fun item(choice: Pair<V, String>) =
        MenuItem(
            text = choice.second,
            selected = choice.first == selected,
            onClick = { onPick(choice.first) },
        )
    fun submenu(title: String, choices: List<Pair<V, String>>): MenuItem? =
        choices
            .takeIf { it.isNotEmpty() }
            ?.let { list ->
                MenuItem(
                    text = title,
                    summary = list.firstOrNull { it.first == selected }?.second,
                    children = listOf(MenuEntry(items = list.map(::item))),
                )
            }
    val items =
        lead.map(::item) +
            listOfNotNull(submenu(Strings.settingsModelOrchestrator(), orchestrators)) +
            latest.map(::item) +
            listOfNotNull(submenu(Strings.settingsModelMore(), older))
    return listOf(MenuEntry(items = items))
}
