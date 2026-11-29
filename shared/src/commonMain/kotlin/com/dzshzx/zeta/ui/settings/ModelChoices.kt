package com.dzshzx.zeta.ui.settings

import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.ModelMenu
import com.dzshzx.zeta.core.ModelOption
import com.dzshzx.zeta.core.isOrchestratorModel
import com.dzshzx.zeta.core.modelLabel
import com.dzshzx.zeta.core.modelMenu
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem

/** [models]（一般是 [ConversationHub.modelOptions]）里可选的模型，值和显示名，按 [modelMenu] 分两层。 */
fun modelChoices(models: List<ModelOption>): ModelMenu<Pair<String, String>> =
    modelMenu(models).map { it.value to modelLabel(it.value, models) }

/** 按是否需要收进 Orchestrator 二级菜单拆好的上层模型：≥2 个预设时移入 [orchestrators]，只有 1 个时留在 [regular]（紧跟默认项）。 */
data class SplitChoices<V>(
    val regular: List<Pair<V, String>>,
    val orchestrators: List<Pair<V, String>> = emptyList(),
)

/** 从 [choices] 中拆分 Antigravity Orchestrator 预设，保持原顺序。 */
fun splitOrchestratorChoices(choices: List<Pair<String, String>>): SplitChoices<String> {
    val (orch, rest) = choices.partition { isOrchestratorModel(it.first) }
    if (orch.size >= 2) return SplitChoices(rest, orch)
    if (orch.isEmpty()) return SplitChoices(choices)
    val hasLeadingDefault = rest.firstOrNull()?.first == Conversation.DEFAULT_MODEL
    val ordered = if (hasLeadingDefault) listOf(rest.first()) + orch + rest.drop(1) else orch + rest
    return SplitChoices(ordered)
}

/**
 * 两层的选择菜单：[top] 直接列出；[orchestrators] 不空时在首位默认项之后插入「Orchestrator」二级菜单； [more] 不空时最后一项「更多模型」，点开是
 * [more] 的二级菜单，选中的在那一项下面写着。顶栏的模型菜单和设置里的模型下拉都用它。
 */
fun <V> choiceEntries(
    top: List<Pair<V, String>>,
    more: List<Pair<V, String>>,
    selected: V?,
    onPick: (V) -> Unit,
    orchestrators: List<Pair<V, String>> = emptyList(),
    orchestratorLabel: (Pair<V, String>) -> String = { it.second },
): List<MenuEntry> {
    fun item(choice: Pair<V, String>, label: String = choice.second) =
        MenuItem(
            text = label,
            selected = choice.first == selected,
            onClick = { onPick(choice.first) },
        )
    val orchItem =
        orchestrators
            .takeIf { it.isNotEmpty() }
            ?.let { choices ->
                MenuItem(
                    text = Strings.settingsModelOrchestrator(),
                    summary = choices.firstOrNull { it.first == selected }?.let(orchestratorLabel),
                    children = choices.map { item(it, orchestratorLabel(it)) },
                )
            }
    val older =
        more
            .takeIf { it.isNotEmpty() }
            ?.let { choices ->
                MenuItem(
                    text = Strings.settingsModelMore(),
                    summary = choices.firstOrNull { it.first == selected }?.second,
                    children = choices.map(::item),
                )
            }
    val topItems = top.map(::item)
    val leadingDefault =
        top.firstOrNull()?.first.let { it == null || it == Conversation.DEFAULT_MODEL }
    val combined =
        if (orchItem == null) topItems
        else if (leadingDefault && topItems.isNotEmpty())
            listOf(topItems.first(), orchItem) + topItems.drop(1)
        else listOf(orchItem) + topItems
    return listOf(MenuEntry(items = combined + listOfNotNull(older)))
}
