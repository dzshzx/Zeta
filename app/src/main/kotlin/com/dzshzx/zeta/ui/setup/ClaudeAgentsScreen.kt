package com.dzshzx.zeta.ui.setup

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.listSaver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.EffortLevels
import com.dzshzx.zeta.core.HarnessDesc
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.claude.Subagent
import com.dzshzx.zeta.core.claude.SubagentDraft
import com.dzshzx.zeta.core.clipLine
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.FieldGroup
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.NoticeDialog
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.TextField
import com.dzshzx.zeta.ui.components.miuix.TextTag
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.settings.FollowDropdownPreference
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.preference.CheckboxPreference
import top.yukonga.miuix.kmp.preference.SwitchPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 模型菜单（工具描述里的 Subagent 模型）：值为空是不写 model，Claude Code 让 Subagent 跟随主对话的模型（除非设了
 * CLAUDE_CODE_SUBAGENT_MODEL）； `inherit` 是跟随主对话。
 */
private fun modelOptions(desc: HarnessDesc): List<Pair<String, String>> =
    desc.subagentModels.map { it.value to it.label }

/** 编辑页上逐个勾选的常用工具（工具描述里标了 common 的）；别的（比如 MCP 工具 mcp__服务器__工具）写进“其他工具”。 */
private fun commonTools(desc: HarnessDesc): List<Pair<String, String>> =
    desc.commonTools.map { it.name to it.label }

/**
 * “Subagent”：~/.claude/agents 下的每个 .md 是一个自定义 Subagent（前言写 name、description、model、tools，正文是系统提示词）。
 * 照 Eta：列表点开先看详情，再编辑或删除。Eta 的“Subagent 模型”是全局的一项，Claude Code 里每个 Subagent 自己写 model。 Claude Code
 * 自带的 general-purpose、Explore、Plan 等不在这个目录里，这里不列出。
 */
@Composable
internal fun ClaudeAgentsScreen(
    hub: ConversationHub,
    backend: String,
    onBack: () -> Unit,
    harness: String = Harnesses.DEFAULT,
) {
    val client = rememberConfigClient(hub, backend, harness)
    val state = rememberConfigState<List<Subagent>>()
    var inspected by remember { mutableStateOf<Subagent?>(null) }
    var deleting by remember { mutableStateOf<Subagent?>(null) }
    // 编辑器：null 关着；agent 为 null 是新建。openId 每次打开递增，快关快开新建页时重置表单，转屏时保持同一个 openId 恢复输入。
    var nextOpenId by rememberSaveable { mutableIntStateOf(0) }
    var editor by
        rememberSaveable(stateSaver = EditorTargetSaver) { mutableStateOf<EditorTarget?>(null) }

    LaunchedEffect(harness) { state.load(Strings.setupAgentsLoadFailed()) { client.agents() } }
    val desc = Harnesses.desc(harness)

    val shownAgent = rememberRetained(inspected)
    val shownDeleting = rememberRetained(deleting)
    MiuixPage(
        title = "Subagent",
        onBack = onBack,
        actions = {
            // 一次也没读出来时只有卡片里的出错行：读不出目录也加不了，不放添加
            if (state.value != null || state.loadError == null) {
                IconActionButton(
                    MiuixSymbolIcons.Add,
                    Strings.setupAgentsNew(),
                    enabled = !state.working,
                    onClick = { editor = EditorTarget(++nextOpenId, null) },
                )
            }
        },
        dialogs = {
            ConfigNoticeDialog(state.notice) { state.notice = null }
            NoticeDialog(
                show = inspected != null,
                title = shownAgent?.name,
                summary = null,
                closeText = Strings.setupClaudeClose(),
                onDismissRequest = { inspected = null },
            ) {
                shownAgent?.let { agent ->
                    AgentDetail(
                        agent = agent,
                        desc = desc,
                        onEdit = {
                            inspected = null
                            editor = EditorTarget(++nextOpenId, agent)
                        },
                        onDelete = {
                            inspected = null
                            deleting = agent
                        },
                    )
                }
            }
            ConfirmDialog(
                show = deleting != null,
                title = Strings.setupAgentsDeleteTitle(),
                summary = shownDeleting?.let { Strings.setupAgentsDeleteSummary(it.name) },
                confirmText = Strings.setupClaudeDelete(),
                destructive = true,
                onConfirm = {
                    deleting?.let { agent ->
                        state.act(Strings.setupClaudeDeleteFailed()) {
                            client.deleteAgent(agent.file)
                        }
                    }
                    deleting = null
                },
                onDismissRequest = { deleting = null },
            )
        },
    ) {
        val list = state.value
        item(key = "agents") {
            PreferenceGroup(
                title = groupTitle(Strings.setupAgentsCustom(), list?.size),
                footer = Strings.setupAgentsCustomFooter(desc.agentsDir, desc.short),
            ) {
                when {
                    list == null ->
                        loadPendingItem(
                            state.loadError,
                            Strings.setupAgentsLoadFailed(),
                            state::reload,
                        )
                    list.isEmpty() ->
                        item {
                            EmptyRow(
                                Strings.setupAgentsNone(),
                                Strings.setupAgentsNoneSummary(desc.short),
                            )
                        }
                    else ->
                        list.forEach { agent ->
                            item(key = agent.file) {
                                // 点开是详情对话框，不是另一页：不带箭头
                                BasicComponent(
                                    title = agent.name.ifBlank { agent.file },
                                    summary = agent.description.clipLine(90).ifBlank { null },
                                    endActions = {
                                        desc
                                            .subagentModelLabel(agent.model)
                                            .takeIf { it.isNotBlank() }
                                            ?.let { PreferenceValue(it) }
                                    },
                                    onClick = { inspected = agent },
                                    enabled = !state.working,
                                )
                            }
                        }
                }
            }
        }
    }

    SlideInPage(editor, onBack = { editor = null }) { target ->
        key(target.openId) {
            AgentEditor(
                hub = hub,
                backend = backend,
                harness = harness,
                original = target.agent,
                onBack = { editor = null },
                onSaved = {
                    editor = null
                    state.reload()
                },
            )
        }
    }
}

private data class EditorTarget(val openId: Int, val agent: Subagent?)

private val EditorTargetSaver =
    listSaver<EditorTarget?, Any?>(
        save = { target ->
            if (target == null) {
                emptyList()
            } else {
                val a = target.agent
                if (a == null) {
                    listOf(target.openId, false)
                } else {
                    listOf(
                        target.openId,
                        true,
                        a.file,
                        a.name,
                        a.description,
                        a.model,
                        a.tools != null,
                        a.tools.orEmpty(),
                        a.toolLabels,
                        a.prompt,
                        a.extraKeys,
                        a.sha,
                        a.effort,
                    )
                }
            }
        },
        restore = { saved ->
            if (saved.isEmpty()) {
                null
            } else {
                val openId = saved[0] as Int
                val hasAgent = saved[1] as Boolean
                if (!hasAgent) {
                    EditorTarget(openId, null)
                } else {
                    val toolsList = (saved[7] as List<*>).filterIsInstance<String>()
                    val toolLabels = (saved[8] as List<*>).filterIsInstance<String>()
                    val extraKeys = (saved[10] as List<*>).filterIsInstance<String>()
                    val hasTools = saved[6] as Boolean
                    EditorTarget(
                        openId,
                        Subagent(
                            file = saved[2] as String,
                            name = saved[3] as String,
                            description = saved[4] as String,
                            model = saved[5] as String,
                            tools = if (hasTools) toolsList else null,
                            toolLabels = toolLabels,
                            prompt = saved[9] as String,
                            extraKeys = extraKeys,
                            sha = saved[11] as String,
                            effort = saved[12] as String,
                        ),
                    )
                }
            }
        },
    )

/** 详情里列的已选工具：用核心给的叫法（和 tools 同下标），没给时照工具名；没写 tools 是全部工具，空清单是没有工具。 */
private fun shownTools(agent: Subagent): List<String> {
    val tools = agent.tools ?: return listOf(Strings.setupAgentsAllTools())
    if (tools.isEmpty()) return listOf(Strings.setupAgentsNoTools())
    return tools.mapIndexed { i, tool -> agent.toolLabels.getOrNull(i)?.ifBlank { null } ?: tool }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun AgentDetail(
    agent: Subagent,
    desc: HarnessDesc,
    onEdit: () -> Unit,
    onDelete: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val styles = MiuixTheme.textStyles
    Column(
        modifier = Modifier.fillMaxWidth().padding(vertical = 4.dp),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Text(
            text = agent.description.clipLine(400).ifBlank { Strings.setupAgentsNoWhen() },
            style = styles.body1,
            fontWeight = FontWeight.Medium,
            color = colors.onBackground,
        )
        if (agent.prompt.isNotBlank()) {
            Text(
                text = agent.prompt.clipLine(240),
                style = styles.body2,
                color = colors.onSurfaceVariantSummary,
            )
        }
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(
                text = Strings.setupAgentsModelTools(desc.subagentModelLabel(agent.model)),
                style = styles.footnote1,
                color = colors.onSurfaceVariantSummary,
            )
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                shownTools(agent).forEach { tool -> TextTag(tool, mono = true) }
            }
        }
        if (agent.extraKeys.isNotEmpty()) {
            Text(
                text =
                    Strings.setupAgentsExtraKeys(
                        agent.extraKeys.joinToString(Strings.setupListSeparator()),
                    ),
                style = styles.footnote1,
                color = colors.onSurfaceVariantSummary,
            )
        }
        ButtonBar(
            ButtonBarAction(
                Strings.setupClaudeDelete(),
                role = ButtonRole.Destructive,
                onClick = onDelete,
            ),
            ButtonBarAction(Strings.setupClaudeEdit(), role = ButtonRole.Primary, onClick = onEdit),
            modifier = Modifier.padding(top = 6.dp),
        )
    }
}

private val AgentName = Regex("[a-z0-9][a-z0-9-]{0,63}")

internal data class AgentFormState(
    val name: String,
    val description: String,
    val model: String,
    val effort: String,
    val allTools: Boolean,
    val checked: Set<String>,
    val others: String,
    val prompt: String,
) {
    companion object {
        fun of(original: Subagent?, commonNames: Set<String>): AgentFormState =
            AgentFormState(
                name = original?.name.orEmpty(),
                description = original?.description.orEmpty(),
                model = original?.model.orEmpty(),
                effort = original?.effort.orEmpty(),
                allTools = original?.tools == null,
                checked = original?.tools.orEmpty().filter { it in commonNames }.toSet(),
                others = original?.tools.orEmpty().filter { it !in commonNames }.joinToString(", "),
                prompt = original?.prompt.orEmpty(),
            )
    }
}

private val AgentFormSaver =
    listSaver<AgentFormState, Any?>(
        save = {
            listOf(
                it.name,
                it.description,
                it.model,
                it.effort,
                it.allTools,
                it.checked.toList(),
                it.others,
                it.prompt,
            )
        },
        restore = {
            AgentFormState(
                name = it[0] as String,
                description = it[1] as String,
                model = it[2] as String,
                effort = it[3] as String,
                allTools = it[4] as Boolean,
                checked = (it[5] as List<*>).filterIsInstance<String>().toSet(),
                others = it[6] as String,
                prompt = it[7] as String,
            )
        },
    )

/** 新建或编辑一个 Subagent：名称、什么时候用、模型、工具、系统提示词。 */
@Composable
private fun AgentEditor(
    hub: ConversationHub,
    backend: String,
    harness: String,
    original: Subagent?,
    onBack: () -> Unit,
    onSaved: () -> Unit,
) {
    val client = rememberConfigClient(hub, backend, harness)
    val scope = rememberCoroutineScope()
    val desc = Harnesses.desc(harness)
    val commonNames = remember(desc) { desc.commonTools.map { it.name }.toSet() }
    val initial = remember(original, commonNames) { AgentFormState.of(original, commonNames) }
    var form by rememberSaveable(stateSaver = AgentFormSaver) { mutableStateOf(initial) }
    var saving by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var confirmLeave by remember { mutableStateOf(false) }
    val dirty = form != initial
    val valid = AgentName.matches(form.name.trim()) && form.description.isNotBlank()
    val leave = { if (dirty) confirmLeave = true else onBack() }
    BackHandler(enabled = dirty && !confirmLeave) { confirmLeave = true }

    fun save() {
        val tools = if (form.allTools) null else chosenTools(form.checked, form.others, desc)
        val draft =
            SubagentDraft(
                form.name.trim(),
                form.description.trim(),
                form.model,
                tools,
                form.prompt,
                form.effort.trim(),
            )
        saving = true
        error = null
        scope.runConfig({ client.saveAgent(original, draft) }) { result ->
            saving = false
            result.onSuccess { onSaved() }.onFailure { error = it.problem() }
        }
    }

    MiuixPage(
        title = if (original == null) Strings.setupAgentsNew() else Strings.setupAgentsEdit(),
        onBack = leave,
        actions = {
            IconActionButton(
                icon = MiuixSymbolIcons.Ok,
                contentDescription = Strings.setupClaudeSave(),
                onClick = ::save,
                enabled = valid,
                busy = saving,
            )
        },
        dialogs = {
            ConfirmDialog(
                show = confirmLeave,
                title = Strings.setupClaudeDiscardTitle(),
                summary = null,
                confirmText = Strings.setupClaudeDiscard(),
                destructive = true,
                onConfirm = {
                    confirmLeave = false
                    onBack()
                },
                onDismissRequest = { confirmLeave = false },
            )
        },
    ) {
        item(key = "name") {
            // 保存为 ~/.claude/agents/<名称>.md
            FieldGroup(
                title = Strings.setupAgentsName(),
                footer = Strings.setupAgentsNameFooter(),
            ) {
                TextField(
                    value = form.name,
                    onValueChange = { form = form.copy(name = it) },
                    label = "code-reviewer",
                    enabled = !saving,
                    showClearButton = true,
                    singleLine = true,
                )
            }
        }
        item(key = "description") {
            FieldGroup(
                title = Strings.setupAgentsWhen(),
                footer = Strings.setupAgentsWhenFooter(),
            ) {
                TextField(
                    value = form.description,
                    onValueChange = { form = form.copy(description = it) },
                    label = Strings.setupAgentsWhenHint(),
                    enabled = !saving,
                    minLines = 2,
                    maxLines = 6,
                )
            }
        }
        item(key = "model") {
            AgentModelGroup(
                model = form.model,
                effort = form.effort,
                desc = desc,
                enabled = !saving,
                onModelChange = { form = form.copy(model = it) },
                onEffortChange = { form = form.copy(effort = it) },
            )
        }
        item(key = "tools") {
            AgentToolsGroup(
                desc = desc,
                allTools = form.allTools,
                onAllToolsChange = { form = form.copy(allTools = it) },
                checked = form.checked,
                onToolCheckedChange = { tool, on ->
                    form = form.copy(checked = form.checked.toggled(tool, on))
                },
                others = form.others,
                onOthersChange = { form = form.copy(others = it) },
                enabled = !saving,
            )
        }
        item(key = "prompt") {
            FieldGroup(
                title = Strings.setupAgentsPrompt(),
                footer = Strings.setupAgentsPromptFooter(),
            ) {
                TextField(
                    value = form.prompt,
                    onValueChange = { form = form.copy(prompt = it) },
                    label = Strings.setupAgentsPromptHint(),
                    enabled = !saving,
                    minLines = 8,
                )
            }
        }
        error?.let {
            item(key = "error") {
                ListNotice(it, StatusTone.Error)
            }
        }
        // 保存按钮灰着的时候说一下缺什么
        if (!valid && (form.name.isNotEmpty() || form.description.isNotEmpty())) {
            item(key = "missing") {
                ListNotice(missingFieldHint(form.name), StatusTone.Error)
            }
        }
    }
}

/** 勾选的常用工具（按当前 harness 常用工具顺序）加上「其他工具」里用逗号分开的那些。 */
private fun chosenTools(checked: Set<String>, others: String, desc: HarnessDesc): List<String> =
    commonTools(desc).map { it.first }.filter { it in checked } +
        others.split(',', '，').map { it.trim() }.filter { it.isNotEmpty() }

private fun Set<String>.toggled(tool: String, on: Boolean): Set<String> =
    if (on) this + tool else this - tool

private fun missingFieldHint(name: String): String =
    if (!AgentName.matches(name.trim())) Strings.setupAgentsNameInvalid()
    else Strings.setupAgentsWhenMissing()

/** 前言 effort 的选项：“跟随主对话”是不写，沿用主对话的思考强度。工具描述里没有 Subagent 思考强度的不显示这一行。 */
private val EffortOptions: List<Pair<String, String>>
    get() = listOf("" to Strings.setupAgentsEffortFollow()) + EffortLevels

/** 选模型和思考强度；文件里写的不在选项里时把它加到最后，原样保留。 */
@Composable
private fun AgentModelGroup(
    model: String,
    effort: String,
    desc: HarnessDesc,
    enabled: Boolean,
    onModelChange: (String) -> Unit,
    onEffortChange: (String) -> Unit,
) {
    // “默认”是不写 model：Claude Code 同样让它跟随主对话，只有设了环境变量 CLAUDE_CODE_SUBAGENT_MODEL 时改用那个模型
    PreferenceGroup(
        footer =
            if (desc.caps.subagentEffort)
                Strings.setupAgentsModelFooter() + Strings.setupAgentsEffortFooter()
            else Strings.setupAgentsModelFooter(),
    ) {
        item {
            OptionDropdown(
                title = Strings.setupAgentsModel(),
                baseOptions = modelOptions(desc),
                value = model,
                enabled = enabled,
                onChange = onModelChange,
            )
        }
        if (desc.caps.subagentEffort) {
            item(key = "effort") {
                OptionDropdown(
                    title = Strings.setupAgentsEffort(),
                    baseOptions = EffortOptions,
                    value = effort,
                    ignoreCase = false,
                    enabled = enabled,
                    onChange = onEffortChange,
                )
            }
        }
    }
}

/** 编辑页的一行下拉；[value] 不在 [baseOptions] 里时把它加到最后，显示原值。模型别名不分大小写，effort 照原文比。 */
@Composable
private fun OptionDropdown(
    title: String,
    baseOptions: List<Pair<String, String>>,
    value: String,
    ignoreCase: Boolean = true,
    enabled: Boolean,
    onChange: (String) -> Unit,
) =
    FollowDropdownPreference(
        title = title,
        choices = baseOptions,
        value = value,
        followLabel = null,
        enabled = enabled,
        ignoreCase = ignoreCase,
    ) {
        it?.let(onChange)
    }

/** 「工具」一组：全部工具，或者勾选常用工具再补写其他工具。 */
@Composable
private fun AgentToolsGroup(
    desc: HarnessDesc,
    allTools: Boolean,
    onAllToolsChange: (Boolean) -> Unit,
    checked: Set<String>,
    onToolCheckedChange: (String, Boolean) -> Unit,
    others: String,
    onOthersChange: (String) -> Unit,
    enabled: Boolean,
) {
    // “其他工具”写 MCP 工具：mcp__服务器名（整个服务器）或 mcp__服务器名__工具名；Zeta 的手机工具是 mcp__phone__ 开头的
    // 全部工具关掉时说明挪到“其他工具”输入框下面，那里才写得到工具名
    Column {
        PreferenceGroup(
            title = Strings.setupAgentsTools(),
            footer = if (allTools) Strings.setupAgentsToolsFooter() else null,
        ) {
            item {
                SwitchPreference(
                    checked = allTools,
                    onCheckedChange = onAllToolsChange,
                    title = Strings.setupAgentsAllTools(),
                    summary = Strings.setupAgentsAllToolsSummary(),
                    enabled = enabled,
                )
            }
            if (!allTools) {
                commonTools(desc).forEach { (tool, label) ->
                    item(key = tool) {
                        CheckboxPreference(
                            title = tool,
                            checked = tool in checked,
                            onCheckedChange = { on -> onToolCheckedChange(tool, on) },
                            summary = label,
                            enabled = enabled,
                        )
                    }
                }
            }
        }
        if (!allTools) {
            FieldGroup(
                title = Strings.setupAgentsOtherTools(),
                footer = Strings.setupAgentsToolsFooter(),
            ) {
                TextField(
                    value = others,
                    onValueChange = onOthersChange,
                    label = "mcp__github",
                    enabled = enabled,
                    showClearButton = true,
                    singleLine = true,
                )
            }
        }
    }
}
