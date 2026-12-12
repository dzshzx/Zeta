package com.dzshzx.zeta.ui.setup

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.HarnessDesc
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.claude.Subagent
import com.dzshzx.zeta.core.claude.SubagentDraft
import com.dzshzx.zeta.core.clipLine
import com.dzshzx.zeta.core.effortChoices
import com.dzshzx.zeta.core.effortLabel
import com.dzshzx.zeta.core.hub.HubModelChoice
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.EditorPage
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.FieldGroup
import com.dzshzx.zeta.ui.components.miuix.GlassSectionCard
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.TextField
import com.dzshzx.zeta.ui.components.miuix.TextTag
import com.dzshzx.zeta.ui.components.nullableJsonSaver
import com.dzshzx.zeta.ui.components.rememberJsonState
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.settings.FollowDropdownPreference
import com.dzshzx.zeta.ui.settings.heldWhileLeaving
import com.dzshzx.zeta.ui.settings.rememberDeviceModelChoices
import kotlinx.serialization.Serializable
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.preference.CheckboxPreference
import top.yukonga.miuix.kmp.preference.SwitchPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 编辑页上逐个勾选的常用工具（工具描述里标了 common 的）；别的（比如 MCP 工具 mcp__服务器__工具）写进“其他工具”。 */
private fun commonTools(desc: HarnessDesc): List<Pair<String, String>> =
    desc.commonTools.map { it.name to it.label }

/**
 * “Subagent”：~/.claude/agents 下的每个 .md 是一个自定义 Subagent（前言写 name、description、model、tools，正文是系统提示词）。
 * 照 Eta：列表点开先看详情，再编辑或删除。Eta 的“Subagent 模型”是全局的一项，Claude Code 里每个 Subagent 自己写 model。 Claude Code
 * 自带的 general-purpose、Explore、Plan 等不在这个目录里，这里不列出。
 */
@Serializable private data class AgentEditorTarget(val openId: Int, val agent: Subagent? = null)

private val AgentEditorTargetSaver = nullableJsonSaver<AgentEditorTarget>()

@Composable
internal fun ClaudeAgentsScreen(
    backend: String,
    onBack: () -> Unit,
    harness: String = Harnesses.DEFAULT,
) {
    val client = rememberConfigClient(backend, harness)
    val state = rememberConfigState<List<Subagent>>()
    var inspected by remember { mutableStateOf<Subagent?>(null) }
    var deleting by remember { mutableStateOf<Subagent?>(null) }
    // 编辑器：null 关着；agent 为 null 是新建。openId 每次打开递增，快关快开新建页时重置表单，进程重建时保留完整 Subagent 快照。
    var nextOpenId by rememberSaveable { mutableIntStateOf(0) }
    var editor by
        rememberSaveable(stateSaver = AgentEditorTargetSaver) {
            mutableStateOf<AgentEditorTarget?>(null)
        }

    LaunchedEffect(harness) { state.load(Strings.setupAgentsLoadFailed()) { client.agents() } }
    val desc = LocalDeviceSettings.current.harnessDescription(backend, harness)
    val models =
        if (desc.caps.subagentDeviceModels)
            rememberDeviceModelChoices(backend, desc.name).agentModels
        else emptyList()
    fun modelLabel(value: String) =
        models.firstOrNull { !it.fixed && it.value == value }?.label
            ?: desc.subagentModelLabel(value)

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
                    onClick = { editor = AgentEditorTarget(++nextOpenId, null) },
                )
            }
        },
        dialogs = {
            ConfigNoticeDialog(state.notice) { state.notice = null }
            PageBottomSheet(
                show = inspected != null,
                onDismissRequest = { inspected = null },
                title = shownAgent?.name,
                bottomBar = {
                    shownAgent?.let { agent ->
                        ButtonBar(
                            ButtonBarAction(
                                Strings.setupClaudeDelete(),
                                role = ButtonRole.Destructive,
                                onClick = {
                                    inspected = null
                                    deleting = agent
                                },
                            ),
                            ButtonBarAction(
                                Strings.setupClaudeEdit(),
                                role = ButtonRole.Primary,
                                onClick = {
                                    inspected = null
                                    editor = AgentEditorTarget(++nextOpenId, agent)
                                },
                            ),
                        )
                    }
                },
            ) {
                shownAgent?.let { agent ->
                    AgentDetail(agent, modelLabel(agent.model), desc.caps.subagentTools)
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
                                // 点开是详情面板，不是另一页：不带箭头
                                BasicComponent(
                                    title = agent.name.ifBlank { agent.file },
                                    summary = agent.description.clipLine(90).ifBlank { null },
                                    endActions = {
                                        modelLabel(agent.model)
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
                backend = backend,
                desc = desc,
                current = target.agent,
                models = models,
                onBack = { editor = null },
                onSaved = {
                    editor = null
                    state.reload()
                },
            )
        }
    }
}

/** 详情里列的已选工具：用核心给的叫法（和 tools 同下标），没给时照工具名；没写 tools 是全部工具，空清单是没有工具。 */
private fun shownTools(agent: Subagent): List<String> {
    val tools = agent.tools ?: return listOf(Strings.setupAgentsAllTools())
    if (tools.isEmpty()) return listOf(Strings.setupAgentsNoTools())
    return tools.mapIndexed { i, tool -> agent.toolLabels.getOrNull(i)?.ifBlank { null } ?: tool }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun AgentDetail(agent: Subagent, modelLabel: String, showTools: Boolean) {
    val colors = MiuixTheme.colorScheme
    val styles = MiuixTheme.textStyles
    GlassSectionCard(insideMargin = PaddingValues(16.dp)) {
        Column(
            modifier = Modifier.fillMaxWidth(),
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
                    text = if (showTools) Strings.setupAgentsModelTools(modelLabel) else modelLabel,
                    style = styles.footnote1,
                    color = colors.onSurfaceVariantSummary,
                )
                if (showTools)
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
        }
    }
}

private val AgentName = Regex("[a-z0-9][a-z0-9-]{0,63}")

@Serializable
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

/** 新建或编辑一个 Subagent：名称、什么时候用、模型、工具、系统提示词。 */
@Composable
private fun AgentEditor(
    backend: String,
    desc: HarnessDesc,
    current: Subagent?,
    models: List<HubModelChoice>,
    onBack: () -> Unit,
    onSaved: () -> Unit,
) {
    val client = rememberConfigClient(backend, desc.name)
    val scope = rememberCoroutineScope()
    val original = heldWhileLeaving(current)
    val commonNames = remember(desc) { desc.commonTools.map { it.name }.toSet() }
    val initial = remember(original, commonNames) { AgentFormState.of(original, commonNames) }
    var form by rememberJsonState { initial }
    var saving by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val dirty = form != initial
    val valid = AgentName.matches(form.name.trim()) && form.description.isNotBlank()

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

    EditorPage(
        title = if (original == null) Strings.setupAgentsNew() else Strings.setupAgentsEdit(),
        dirty = dirty,
        canSave = valid,
        saving = saving,
        saveDescription = Strings.setupClaudeSave(),
        onSave = ::save,
        onBack = onBack,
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
                models = models,
                effort = form.effort,
                desc = desc,
                enabled = !saving,
                onModelChange = { model ->
                    if (model != form.model) {
                        val next = models.firstOrNull { it.value == model }
                        val levels = next?.effortLevels ?: desc.effortMenu
                        form =
                            form.copy(
                                model = model,
                                effort =
                                    form.effort.takeIf { it in levels }
                                        ?: next?.defaultEffort.orEmpty(),
                            )
                    }
                },
                onEffortChange = { form = form.copy(effort = it) },
            )
        }
        if (desc.caps.subagentTools)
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

/** 具体 ID 精确匹配，只有工具的固定别名忽略大小写。 */
private fun agentModelValue(
    desc: HarnessDesc,
    models: List<HubModelChoice>,
    model: String,
): String {
    if (models.any { it.value == model }) return model
    return desc.subagentModels.firstOrNull { it.value.equals(model, true) }?.value ?: model
}

/** 选模型和思考强度；文件里写的不在选项里时把它加到最后，原样保留。 */
@Composable
private fun AgentModelGroup(
    model: String,
    models: List<HubModelChoice>,
    effort: String,
    desc: HarnessDesc,
    enabled: Boolean,
    onModelChange: (String) -> Unit,
    onEffortChange: (String) -> Unit,
) {
    val selected = agentModelValue(desc, models, model)
    PreferenceGroup(
        footer =
            if (desc.caps.subagentEffort)
                Strings.setupAgentsModelFooter() + Strings.setupAgentsEffortFooter()
            else Strings.setupAgentsModelFooter(),
    ) {
        item {
            val lang = UiLanguage.current
            val options =
                remember(desc.subagentModels, models, lang) {
                    desc.subagentModels.map { it.value to it.label } +
                        models.filterNot { it.fixed }.map { it.value to it.label }
                }
            OptionDropdown(
                title = Strings.setupAgentsModel(),
                baseOptions = options,
                value = selected,
                enabled = enabled,
                onChange = onModelChange,
            )
        }
        if (desc.caps.subagentEffort) {
            item(key = "effort") {
                val lang = UiLanguage.current
                val levels =
                    models.firstOrNull { it.value == selected }?.effortLevels ?: desc.effortMenu
                val efforts =
                    remember(levels, lang) {
                        listOf("" to Strings.setupAgentsEffortFollow()) + effortChoices(levels)
                    }
                OptionDropdown(
                    title = Strings.setupAgentsEffort(),
                    baseOptions = efforts,
                    value = effort,
                    unknown = { effortLabel(it) ?: it },
                    enabled = enabled,
                    onChange = onEffortChange,
                )
            }
        }
    }
}

/** 编辑页的一行下拉；[value] 不在 [baseOptions] 里时把它加到最后，按 [unknown] 显示。 */
@Composable
private fun OptionDropdown(
    title: String,
    baseOptions: List<Pair<String, String>>,
    value: String,
    unknown: (String) -> String = { it },
    enabled: Boolean,
    onChange: (String) -> Unit,
) =
    FollowDropdownPreference(
        title = title,
        choices = baseOptions,
        value = value,
        unknown = unknown,
        followLabel = null,
        enabled = enabled,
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
