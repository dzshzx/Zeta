package com.dzshzx.zeta.ui.settings

import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.ModelMenu
import com.dzshzx.zeta.core.ModelOption
import com.dzshzx.zeta.core.isOrchestratorModel
import com.dzshzx.zeta.core.modelLabel
import com.dzshzx.zeta.core.modelMenu
import com.dzshzx.zeta.core.orchestratorPresetLabel
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem

/** [models]（一般是 [ConversationHub.modelOptions]）里可选的模型，值和显示名，按 [modelMenu] 分两层。 */
fun modelChoices(models: List<ModelOption>): ModelMenu<Pair<String, String>> =
    modelMenu(models).map { it.value to modelLabel(it.value, models) }

/** 仅含 1 个 Orchestrator 预设时把它排到前导默认项之后（或最前），供扁平下拉与二级菜单共用。 */
fun <V : String?> orderSingleOrchestrator(choices: List<Pair<V, String>>): List<Pair<V, String>> {
    val (orch, rest) = choices.partition { it.first != null && isOrchestratorModel(it.first!!) }
    if (orch.size != 1) return choices
    val hasLeadingDefault =
        rest.isNotEmpty() &&
            rest.first().first.let { it == null || it == Conversation.DEFAULT_MODEL }
    return if (hasLeadingDefault) listOf(rest.first()) + orch + rest.drop(1) else orch + rest
}

/**
 * 模型选择菜单：[top] 直接列出，≥2 个 Orchestrator 预设自动收进首位默认项后的「Orchestrator」二级菜单（1 个预设紧跟默认项）； [more]
 * 不空时最后一项「更多模型」，点开是 [more] 的二级菜单，选中的在那一项下面写着。顶栏的模型菜单和设置里的模型下拉都用它。
 */
fun <V : String?> choiceEntries(
    top: List<Pair<V, String>>,
    more: List<Pair<V, String>>,
    selected: V?,
    onPick: (V) -> Unit,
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
                    children = list.map(::item),
                )
            }
    val (orch, rest) = top.partition { it.first != null && isOrchestratorModel(it.first!!) }
    val ordered = if (orch.size >= 2) rest else orderSingleOrchestrator(top)
    val orchSub =
        orch
            .takeIf { it.size >= 2 }
            ?.map { (id, label) -> id to orchestratorPresetLabel(label, id!!) }
            ?.let { submenu(Strings.settingsModelOrchestrator(), it) }
    val olderSub = submenu(Strings.settingsModelMore(), more)
    val topItems = ordered.map(::item)
    val hasLeadingDefault =
        ordered.isNotEmpty() &&
            ordered.first().first.let { it == null || it == Conversation.DEFAULT_MODEL }
    val combined =
        when {
            orchSub == null -> topItems
            hasLeadingDefault -> listOf(topItems.first(), orchSub) + topItems.drop(1)
            else -> listOf(orchSub) + topItems
        }
    return listOf(MenuEntry(items = combined + listOfNotNull(olderSub)))
}
