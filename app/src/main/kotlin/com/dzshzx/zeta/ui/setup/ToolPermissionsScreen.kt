package com.dzshzx.zeta.ui.setup

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.claude.AutoModeConfig
import com.dzshzx.zeta.core.claude.BulkChange
import com.dzshzx.zeta.core.claude.BulkPair
import com.dzshzx.zeta.core.claude.ClaudeConfigCore
import com.dzshzx.zeta.core.claude.McpNames
import com.dzshzx.zeta.core.claude.PermissionBehavior
import com.dzshzx.zeta.core.claude.PermissionGroup
import com.dzshzx.zeta.core.claude.PermissionRule
import com.dzshzx.zeta.core.claude.PermissionsQuery
import com.dzshzx.zeta.core.claude.PermissionsView
import com.dzshzx.zeta.core.claude.ServerView
import com.dzshzx.zeta.core.claude.ToolState
import com.dzshzx.zeta.core.claude.ToolView
import com.dzshzx.zeta.core.clipLine
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.PhoneToolCatalog
import com.dzshzx.zeta.phone.PhoneTools
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DialogTextField
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.SegmentedTabs
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.rememberRetained
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.preference.SwitchPreference

/**
 * 用临时 HOME 和假的 API 实测出来的语义（helper/tests/contract/code 固定），页面上照这句话告诉用户：拒绝压过询问、询问压过允许，和规则写得细不细无关（比如允许
 * Bash(git push:*) 又对 Bash 设了询问，git push
 * 照样要问）；完全放行（bypassPermissions）下允许规则没有用处，询问和拒绝照样生效：设了询问的会弹出确认，整个工具被拒绝时 Claude 根本拿不到这个工具。
 */
internal val PermissionSemantics: String
    get() = Strings.setupToolPermSemantics()

/** 下拉里的四个选项：没写规则（按权限模式走）、允许、询问、拒绝。 */
private val Choices: List<PermissionBehavior?> =
    listOf(null, PermissionBehavior.Allow, PermissionBehavior.Ask, PermissionBehavior.Deny)
private val ChoiceLabels: List<String>
    get() = listOf(Strings.setupToolPermUnset()) + PermissionBehavior.entries.map(::behaviorLabel)

/** 允许、询问、拒绝在界面上的叫法（核心的 [PermissionBehavior.label] 是固定的中文）。 */
private fun behaviorLabel(b: PermissionBehavior): String =
    when (b) {
        PermissionBehavior.Allow -> Strings.setupToolPermAllow()
        PermissionBehavior.Ask -> Strings.setupToolPermAsk()
        PermissionBehavior.Deny -> Strings.setupToolPermDeny()
    }

/** 页面上改规则时的回调：交给后台线程跑（拿到这一页的查询），跑完拿到核心算好的新页面。 */
private typealias ApplyRules = (ClaudeConfigCore.(PermissionsQuery) -> PermissionsView) -> Unit

/** 一行的摘要，只放一行：有从服务器继承来的设置、带参数的规则时写这些状态，没有时写工具的中文说明。 带参数的规则本身列在页面下面的“规则”里。 */
private fun toolSummary(
    label: String?,
    state: ToolState,
    serverLabel: String = Strings.setupToolPermWholeServer(),
): String? =
    listOfNotNull(
            state.behavior
                ?.takeIf { state.inherited }
                ?.let { Strings.setupToolPermInherited(serverLabel, behaviorLabel(it)) },
            state.specific
                .takeIf { it.isNotEmpty() }
                ?.let { Strings.setupToolPermSpecific(it.size) },
        )
        .joinToString(" · ")
        .ifBlank { label?.ifBlank { null } }

/** 一个工具（或整个服务器）一行：右边下拉选 未设置 / 允许 / 询问 / 拒绝。显示的是它自己的规则；继承来的写在说明里。 */
@Composable
private fun ToolRow(
    title: String,
    summary: String?,
    own: PermissionBehavior?,
    enabled: Boolean,
    onChoose: (PermissionBehavior?) -> Unit,
) {
    DropdownPreference(
        items = ChoiceLabels,
        selectedIndex = Choices.indexOf(own),
        title = title,
        summary = summary,
        enabled = enabled,
        onSelectedIndexChange = { index ->
            if (index in Choices.indices && Choices[index] != own) onChoose(Choices[index])
        },
    )
}

/**
 * “工具权限”：Claude Code 自己的 permissions 规则（~/.claude/settings.json 的 allow / ask / deny）。 列出内置工具、Zeta
 * 的手机工具、配置里的 MCP 服务器，每个都能整体设成允许、询问、拒绝；带参数的规则和认不出的写法列在“规则”里， 可以改、删、加。每改一处就写回文件，只动那一条规则，别的设置原样保留。
 * 项目里的 .claude/settings.json 也能写规则，这里不显示。手机工具是独立的用户级 MCP 服务器 zeta-phone-use， 规则里写
 * mcp__zeta-phone-use（整个服务器）或 mcp__zeta-phone-use__工具名；别的 MCP 服务器同样写
 * mcp__服务器名。读、改和每一行的状态都由那台的核心算好（config.permissions.*）。
 */
@Composable
internal fun ToolPermissionsScreen(
    backend: String,
    onBack: () -> Unit,
    cwd: String = LocalDeviceSettings.current.defaultCwd(backend),
    harness: String = Harnesses.DEFAULT,
) {
    val settings = LocalSettings.current
    val client = rememberConfigClient(backend, harness)
    val phoneTools = remember { PhoneToolCatalog.labels }
    // 这一页另要核心算手机工具 zeta-phone-use 整体和它每个工具的状态
    val query =
        remember(cwd, phoneTools) {
            PermissionsQuery(cwd, PhoneTools.SERVER, phoneTools.map { it.first })
        }
    val state = rememberConfigState<PermissionsView>()
    var showMore by remember { mutableStateOf(false) }
    var editor by remember { mutableStateOf<RuleDraft?>(null) }
    var deleting by remember { mutableStateOf<PermissionRule?>(null) }
    var detail by remember { mutableStateOf<ServerView?>(null) }
    var bulk by remember { mutableStateOf<BulkRequest?>(null) }
    var editingDirs by remember { mutableStateOf(false) }
    var editingAutoMode by remember { mutableStateOf(false) }
    val showExtras = Harnesses.desc(harness).caps.permissionExtras

    LaunchedEffect(harness) {
        state.load(Strings.setupToolPermCantRead()) { client.permissions(query) }
    }
    val current = state.value
    val writeQuery = { query.copy(expectedVersion = state.value?.version.orEmpty()) }
    val apply: ApplyRules = { block -> state.change { client.block(writeQuery()) } }
    val working = state.working
    val editable = current != null && !working

    val shownDelete = rememberRetained(deleting)
    val toggleDisableBypass: (Boolean) -> Unit = { disable ->
        apply { setDisableBypassPermissions(it, if (disable) "disable" else "") }
    }
    MiuixPage(
        title = Strings.setupToolPermTitle(),
        onBack = onBack,
        actions = {
            ToolPermissionsActions(
                show = current != null || state.loadError == null,
                working = working,
                onReload = state::reload,
                onAddRule = { editor = RuleDraft(null, PermissionBehavior.Ask, "") },
            )
        },
        dialogs = {
            ConfigNoticeDialog(state.notice) { state.notice = null }
            BulkConfirmDialog(bulk, onDismiss = { bulk = null }) { request ->
                apply { setGroupPermission(it, request.group, request.enable) }
            }
            RuleEditorDialog(
                draft = editor,
                ruleExample = Harnesses.desc(harness).ruleExample,
                onDismiss = { editor = null },
                onSave = { draft, done ->
                    val saved = {
                        editor = null
                        done(null)
                    }
                    state.change(done = saved, onError = done) {
                        client.saveRule(writeQuery(), draft)
                    }
                },
            )
            DeleteRuleConfirmDialog(
                deleting = deleting,
                shownDelete = shownDelete,
                onConfirm = { rule ->
                    deleting = null
                    apply { removePermissionRule(it, rule) }
                },
                onDismiss = { deleting = null },
            )
            PermissionExtrasDialogs(
                editingDirs = editingDirs,
                currentDirs = current?.additionalDirectories.orEmpty(),
                onDismissDirs = { editingDirs = false },
                onSaveDirs = { dirs, done ->
                    state.change(
                        done = {
                            editingDirs = false
                            done(null)
                        },
                        onError = done,
                    ) {
                        client.setAdditionalDirectories(writeQuery(), dirs)
                    }
                },
                editingAutoMode = editingAutoMode,
                currentAutoMode = current?.autoMode,
                onDismissAutoMode = { editingAutoMode = false },
                onSaveAutoMode = { cfg, done ->
                    state.change(
                        done = {
                            editingAutoMode = false
                            done(null)
                        },
                        onError = done,
                    ) {
                        client.setAutoMode(writeQuery(), cfg)
                    }
                },
            )
        },
    ) {
        // 这页只管规则；默认权限模式在这台主机的页面上，和默认模型、思考强度一起在「新对话默认」里。
        // 规则怎么生效的说明和别的设置页一样放在第一张卡片下面
        val intro = Strings.setupToolPermIntro(PermissionSemantics)
        item(key = "builtin") {
            BuiltinToolsGroup(
                view = current,
                loadError = state.loadError,
                onRetry = state::reload,
                footer = intro,
                editable = editable,
                showMore = showMore,
                onShowMore = { showMore = true },
                apply = apply,
                onBulk = { bulk = it },
            )
        }
        // 一次也没读出来时，上面一组里的出错行已经说了，下面各组不再各写一遍
        if (current == null && state.loadError != null) return@MiuixPage
        if (showMore && current != null) {
            item(key = "builtin-more") {
                PreferenceGroup(title = Strings.setupToolPermMoreBuiltin()) {
                    toolRows(current.builtin.filter { it.more }, editable, apply)
                }
            }
        }
        item(key = "phone") {
            PhoneToolsGroup(
                phoneToolsOn = settings.phoneTools,
                tools = phoneTools,
                view = current,
                editable = editable,
                apply = apply,
                onBulk = { bulk = it },
            )
        }
        item(key = "mcp") {
            McpServersGroup(
                current?.servers?.filter { it.name != PhoneTools.SERVER },
                onOpen = { detail = it },
            )
        }
        item(key = "rules") {
            RulesGroup(
                view = current,
                editable = editable,
                onMove = { rule, b ->
                    apply { replacePermissionRule(it, rule, PermissionRule(b, rule.rule)) }
                },
                onEdit = { rule -> editor = RuleDraft(rule, rule.behavior, rule.rule) },
                onDelete = { rule -> deleting = rule },
            )
        }
        if (showExtras) {
            item(key = "extras") {
                PermissionExtrasGroup(
                    view = current,
                    editable = editable,
                    onToggleDisableBypass = toggleDisableBypass,
                    onEditDirs = { editingDirs = true },
                    onEditAutoMode = { editingAutoMode = true },
                )
            }
        }
    }

    // 在服务器页上改过的，回来重读一遍这一页
    val closeDetail: () -> Unit = {
        detail = null
        state.reload()
    }
    // 换了服务器时这一页的状态从头来
    SlideInPage(detail, onBack = closeDetail) { server ->
        key(server.name) {
            McpPermissionDetail(client = client, cwd = cwd, server = server, onBack = closeDetail)
        }
    }
}

/** 新加一条规则，或把 [RuleDraft.original] 换成草稿里的那条。 */
private fun ClaudeConfigCore.saveRule(query: PermissionsQuery, draft: RuleDraft): PermissionsView {
    val rule = PermissionRule(draft.behavior, draft.rule)
    val original = draft.original
    return if (original == null) addPermissionRule(query, rule)
    else replacePermissionRule(query, original, rule)
}

@Composable
private fun ToolPermissionsActions(
    show: Boolean,
    working: Boolean,
    onReload: () -> Unit,
    onAddRule: () -> Unit,
) {
    // 一次也没读出来时，卡片里的出错行自带重试或去设置，顶栏不放刷新；读不出规则也加不了，不放添加（和 MCP、Subagent 页一样）
    if (!show) return
    IconActionButton(
        MiuixSymbolIcons.Refresh,
        Strings.setupToolPermReload(),
        enabled = !working,
        onClick = onReload,
    )
    IconActionButton(
        MiuixSymbolIcons.Add,
        Strings.setupToolPermAddRule(),
        enabled = !working,
        onClick = onAddRule,
    )
}

@Composable
private fun DeleteRuleConfirmDialog(
    deleting: PermissionRule?,
    shownDelete: PermissionRule?,
    onConfirm: (PermissionRule) -> Unit,
    onDismiss: () -> Unit,
) {
    ConfirmDialog(
        show = deleting != null,
        title = Strings.setupToolPermDeleteRule(),
        summary =
            shownDelete?.let {
                Strings.setupToolPermDeleteRuleSummary(behaviorLabel(it.behavior), it.rule)
            },
        confirmText = Strings.setupClaudeDelete(),
        destructive = true,
        onConfirm = {
            if (deleting != null) onConfirm(deleting) else onDismiss()
        },
        onDismissRequest = onDismiss,
    )
}

/** 「内置工具」一组：一键开关、常用的每个一行，收起来的那些没展开（[showMore]）时是最后一行「更多内置工具」。 */
@Composable
private fun BuiltinToolsGroup(
    view: PermissionsView?,
    loadError: String?,
    onRetry: () -> Unit,
    footer: String,
    editable: Boolean,
    showMore: Boolean,
    onShowMore: () -> Unit,
    apply: ApplyRules,
    onBulk: (BulkRequest) -> Unit,
) {
    PreferenceGroup(title = Strings.setupToolPermBuiltin(), footer = footer) {
        if (view == null) {
            loadPendingItem(loadError, Strings.setupToolPermCantRead(), onRetry)
            return@PreferenceGroup
        }
        item {
            BulkButtons(view.builtinBulk, editable) { enable, change ->
                onBulk(
                    BulkRequest(
                        Strings.setupToolPermBulkBuiltin(),
                        view.builtinGroup,
                        enable,
                        change,
                    ),
                )
            }
        }
        toolRows(view.builtin.filter { !it.more }, editable, apply)
        if (!showMore) {
            item(key = "more") {
                BasicComponent(
                    title = Strings.setupToolPermMoreBuiltin(),
                    endActions = {
                        PreferenceValue(
                            Strings.setupToolPermMoreCount(view.builtin.count { it.more }),
                        )
                    },
                    onClick = onShowMore,
                )
            }
        }
    }
}

/** 工具每个一行：它自己的设置，改了就写回规则。 */
private fun PreferenceGroupScope.toolRows(
    tools: List<ToolView>,
    editable: Boolean,
    apply: ApplyRules,
) {
    tools.forEach { tool ->
        item(key = tool.name) {
            ToolRow(tool.name, toolSummary(tool.label, tool.state), tool.own, editable) { b ->
                apply { setToolPermission(it, tool.rule, b) }
            }
        }
    }
}

/** 「手机工具」一组：一键开关、整个 zeta-phone-use 服务器的设置、每个手机工具的设置（状态都是核心按查询里的服务器名算的）。 */
@Composable
private fun PhoneToolsGroup(
    phoneToolsOn: Boolean,
    tools: List<Pair<String, String>>,
    view: PermissionsView?,
    editable: Boolean,
    apply: ApplyRules,
    onBulk: (BulkRequest) -> Unit,
) {
    PreferenceGroup(
        title = Strings.setupToolPermPhone(),
        footer = if (phoneToolsOn) null else Strings.setupToolPermPhoneOff(),
    ) {
        val focus = view?.focus
        item {
            BulkButtons(focus?.bulk, editable) { enable, change ->
                onBulk(
                    BulkRequest(
                        Strings.setupToolPermBulkPhone(),
                        PermissionGroup(server = PhoneTools.SERVER),
                        enable,
                        change,
                    ),
                )
            }
        }
        item(key = "whole") {
            val rule = focus?.rule ?: McpNames.server(PhoneTools.SERVER)
            ToolRow(Strings.setupToolPermAllPhone(), rule, focus?.state?.behavior, editable) { b ->
                apply { setToolPermission(it, rule, b) }
            }
        }
        val states = view?.serverTools.orEmpty().associateBy { it.name }
        tools.forEach { (name, label) ->
            item(key = name) {
                McpToolRow(
                    name,
                    label,
                    states[name],
                    Strings.setupToolPermAllPhone(),
                    editable,
                    apply,
                )
            }
        }
    }
}

/** MCP 服务器里一个工具一行：显示它自己的设置，从整个服务器继承来的写在说明里。[tool] 是核心算的，还没算出来时为 null（灰着）。 */
@Composable
private fun McpToolRow(
    name: String,
    label: String?,
    tool: ToolView?,
    serverLabel: String,
    editable: Boolean,
    apply: ApplyRules,
) {
    ToolRow(
        name,
        toolSummary(label, tool?.state ?: ToolState(null), serverLabel),
        tool?.own,
        editable && tool != null,
    ) { b ->
        tool?.let { t -> apply { setToolPermission(it, t.rule, b) } }
    }
}

/** 「MCP 服务器」一组：配置里的每个服务器（同名的只列一次）和它整体的设置，点进去按工具设。 */
@Composable
private fun McpServersGroup(
    servers: List<ServerView>?,
    onOpen: (ServerView) -> Unit,
) {
    PreferenceGroup(title = Strings.setupMcpTitle()) {
        when {
            servers == null -> item { LoadingRow() }
            servers.isEmpty() -> item { EmptyRow(Strings.setupToolPermNoServers()) }
            else ->
                servers.forEach { server ->
                    item(key = server.name) {
                        ArrowPreference(
                            title = server.name,
                            endActions = {
                                PreferenceValue(
                                    server.state.behavior?.let(::behaviorLabel)
                                        ?: Strings.setupToolPermUnset(),
                                )
                            },
                            onClick = { onOpen(server) },
                        )
                    }
                }
        }
    }
}

/** 「规则」一组：全部规则，按拒绝、询问、允许排；认不出的写法也原样列出、原样保留。 */
@Composable
private fun RulesGroup(
    view: PermissionsView?,
    editable: Boolean,
    onMove: (PermissionRule, PermissionBehavior) -> Unit,
    onEdit: (PermissionRule) -> Unit,
    onDelete: (PermissionRule) -> Unit,
) {
    PreferenceGroup(
        title = Strings.setupToolPermRules(view?.rules?.size ?: 0),
        footer = Strings.setupToolPermRulesFooter(),
    ) {
        when {
            view == null -> item { LoadingRow() }
            view.rules.isEmpty() ->
                item {
                    EmptyRow(
                        Strings.setupToolPermNoRules(),
                        Strings.setupClaudeTapPlusToAdd(),
                    )
                }
            else ->
                view.rules.forEach { rule ->
                    item(key = rule.behavior.name + ":" + rule.rule) {
                        RuleRow(
                            rule,
                            malformed = rule in view.malformed,
                            enabled = editable,
                            onMove = { b -> onMove(rule, b) },
                            onEdit = { onEdit(rule) },
                            onDelete = { onDelete(rule) },
                        )
                    }
                }
        }
    }
}

/** 一条规则一行：右边是它在哪张表，点开菜单可以换表、编辑、删除。 */
@Composable
private fun RuleRow(
    rule: PermissionRule,
    malformed: Boolean,
    enabled: Boolean,
    onMove: (PermissionBehavior) -> Unit,
    onEdit: () -> Unit,
    onDelete: () -> Unit,
) {
    // 右边显示它在哪张表；菜单里换表、编辑、删除
    DropdownPreference(
        entries =
            listOf(
                MenuEntry(
                    items =
                        PermissionBehavior.entries.map {
                            MenuItem(
                                text = behaviorLabel(it),
                                selected = it == rule.behavior,
                                onClick = { if (it != rule.behavior) onMove(it) },
                            )
                        },
                ),
                MenuEntry(
                    items =
                        listOf(
                            MenuItem(text = Strings.setupToolPermEditMenu(), onClick = onEdit),
                            MenuItem(
                                text = Strings.setupClaudeDelete(),
                                onClick = onDelete,
                                alert = true,
                            ),
                        ),
                ),
            ),
        title = rule.rule.clipLine(100),
        summary = if (malformed) Strings.setupToolPermMalformed() else null,
        value = behaviorLabel(rule.behavior),
        enabled = enabled,
    )
}

/** 添加或编辑一条规则；[original] 为 null 是新加。 */
private data class RuleDraft(
    val original: PermissionRule?,
    val behavior: PermissionBehavior,
    val rule: String,
)

/** 添加、编辑规则的对话框；规则写得对不对由核心查，没写成时它给的原因显示在框里。 */
@Composable
private fun RuleEditorDialog(
    draft: RuleDraft?,
    ruleExample: String,
    onDismiss: () -> Unit,
    onSave: (RuleDraft, (String?) -> Unit) -> Unit,
) {
    val shown = rememberRetained(draft)
    var behavior by remember { mutableStateOf(PermissionBehavior.Ask) }
    var text by remember { mutableStateOf("") }
    var error by remember { mutableStateOf<String?>(null) }
    var saving by remember { mutableStateOf(false) }
    LaunchedEffect(draft) {
        if (draft != null) {
            behavior = draft.behavior
            text = draft.rule
            error = null
            saving = false
        }
    }
    PageBottomSheet(
        show = draft != null,
        onDismissRequest = { if (!saving) onDismiss() },
        title =
            if (shown?.original == null) Strings.setupToolPermAddRule()
            else Strings.setupToolPermEditRule(),
        allowDismiss = !saving,
        bottomBar = {
            ButtonBar(
                ButtonBarAction(
                    Strings.commonCancel(),
                    enabled = !saving,
                    onClick = { if (!saving) onDismiss() },
                ),
                ButtonBarAction(
                    if (saving) Strings.setupToolPermSaving() else Strings.setupClaudeSave(),
                    enabled = !saving,
                    role = ButtonRole.Primary,
                    onClick = {
                        shown?.let { current ->
                            saving = true
                            error = null
                            onSave(current.copy(behavior = behavior, rule = text.trim())) { problem
                                ->
                                saving = false
                                error = problem
                            }
                        }
                    },
                ),
            )
        },
    ) {
        RuleEditorBody(
            behavior = behavior,
            onBehaviorChange = { behavior = it },
            text = text,
            onTextChange = { text = it },
            ruleExample = ruleExample,
            saving = saving,
            error = error,
        )
    }
}

@Composable
private fun RuleEditorBody(
    behavior: PermissionBehavior,
    onBehaviorChange: (PermissionBehavior) -> Unit,
    text: String,
    onTextChange: (String) -> Unit,
    ruleExample: String,
    saving: Boolean,
    error: String?,
) {
    val behaviors = PermissionBehavior.entries
    SegmentedTabs(
        tabs = behaviors.map(::behaviorLabel),
        selectedIndex = behaviors.indexOf(behavior),
        onSelect = { index -> behaviors.getOrNull(index)?.let(onBehaviorChange) },
        modifier = Modifier.fillMaxWidth(),
        enabled = !saving,
    )
    DialogTextField(
        value = text,
        onValueChange = onTextChange,
        title = Strings.setupToolPermRule(),
        hint = ruleExample,
        enabled = !saving,
    )
    SmallNote(Strings.setupToolPermRuleHelp(ruleExample))
    error?.let { SmallNote(it, error = true) }
}

/** 一个 MCP 服务器：整体的设置，加上逐个工具的设置（工具清单要连上服务器去取）。这一页自己向核心要它的状态（查询里带上这个服务器和取到的工具），回到上一页时上一页重读。 */
@Composable
private fun McpPermissionDetail(
    client: ClaudeConfigCore,
    cwd: String,
    server: ServerView,
    onBack: () -> Unit,
) {
    val tools = rememberMcpTools(client, server.scope, server.name, server.oauth, cwd)
    val state = rememberConfigState<PermissionsView>()
    val query = PermissionsQuery(cwd, server.name, tools.tools.orEmpty().map { it.name })
    // 取到工具清单以后再算一遍，各工具的状态才在里面
    LaunchedEffect(query) {
        state.load(Strings.setupToolPermCantRead()) { client.permissions(query) }
    }
    val apply: ApplyRules = { block ->
        state.change { client.block(query.copy(expectedVersion = state.value?.version.orEmpty())) }
    }
    val view = state.value
    val editable = view != null && !state.working
    var bulk by remember { mutableStateOf<BulkRequest?>(null) }
    // 一次也没读出来时只有一行出错行（就地重试），顶栏不放刷新工具清单；读到之前先按上一页读到的这个服务器画，灰着不能改
    val loadFailed = view == null && state.loadError != null

    MiuixPage(
        title = server.name,
        onBack = onBack,
        actions = { if (!loadFailed) RefreshToolsButton(tools) },
        dialogs = {
            ConfigNoticeDialog(state.notice) { state.notice = null }
            BulkConfirmDialog(bulk, onDismiss = { bulk = null }) { request ->
                apply { setGroupPermission(it, request.group, request.enable) }
            }
        },
    ) {
        item(key = "whole") {
            ServerWholeGroup(
                server = server,
                focus = view?.focus,
                loadError = state.loadError.takeIf { loadFailed },
                onRetry = state::reload,
                editable = editable,
                apply = apply,
                onBulk = { bulk = it },
            )
        }
        if (loadFailed) return@MiuixPage
        item(key = "tools") {
            val states = view?.serverTools.orEmpty().associateBy { it.name }
            McpToolsGroup(
                tools,
                server.oauth,
                footer = if (server.oauth) Strings.setupToolPermOauthFooter(server.rule) else null,
            ) { tool ->
                McpToolRow(
                    tool.name,
                    tool.description.trim().ifBlank { null },
                    states[tool.name],
                    Strings.setupToolPermWholeServer(),
                    editable,
                    apply,
                )
            }
        }
    }
}

/**
 * 服务器页上整个服务器的一组：一键开关和整体的设置。[focus] 是这一页读到的，还没读到时按上一页的 [server] 画、灰着；一次也没读出来（[loadError]）时只有一行出错行。
 */
@Composable
private fun ServerWholeGroup(
    server: ServerView,
    focus: ServerView?,
    loadError: String?,
    onRetry: () -> Unit,
    editable: Boolean,
    apply: ApplyRules,
    onBulk: (BulkRequest) -> Unit,
) {
    PreferenceGroup(footer = Strings.setupToolPermServerFooter()) {
        if (loadError != null) {
            loadPendingItem(loadError, Strings.setupToolPermCantRead(), onRetry)
            return@PreferenceGroup
        }
        item {
            BulkButtons(focus?.bulk, editable) { enable, change ->
                onBulk(
                    BulkRequest(
                        Strings.setupToolPermBulkServer(server.name),
                        PermissionGroup(server = server.name),
                        enable,
                        change,
                    ),
                )
            }
        }
        val shown = focus ?: server
        item {
            ToolRow(
                Strings.setupToolPermWholeServer(),
                shown.rule,
                shown.state.behavior,
                editable,
            ) { b ->
                apply { setToolPermission(it, shown.rule, b) }
            }
        }
    }
}

/** 点了“全部开启 / 全部关闭”、等确认的那一组。[change] 携带核心生成的本地化摘要，确认后核心按文件里最新的内容校验并写入。 */
internal data class BulkRequest(
    val label: String,
    val group: PermissionGroup,
    val enable: Boolean,
    val change: BulkChange,
)

/** 一组上面的一对按钮；已经全是那个状态（没什么可加可删）时置灰。[pair] 是核心算的，还没算出来时为 null。 */
@Composable
private fun BulkButtons(
    pair: BulkPair?,
    editable: Boolean,
    onRequest: (Boolean, BulkChange) -> Unit,
) {
    ButtonBar(
        ButtonBarAction(
            Strings.setupToolPermEnableAll(),
            enabled = editable && pair?.enable?.isEmpty == false,
        ) {
            pair?.let { onRequest(true, it.enable) }
        },
        ButtonBarAction(
            Strings.setupToolPermDisableAll(),
            enabled = editable && pair?.disable?.isEmpty == false,
        ) {
            pair?.let { onRequest(false, it.disable) }
        },
        modifier = Modifier.padding(horizontal = 16.dp, vertical = 12.dp),
    )
}

@Composable
private fun BulkConfirmDialog(
    request: BulkRequest?,
    onDismiss: () -> Unit,
    onConfirm: (BulkRequest) -> Unit,
) {
    val shown = rememberRetained(request)
    ConfirmDialog(
        show = request != null,
        title =
            shown?.let {
                if (it.enable) Strings.setupToolPermEnableAllTitle(it.label)
                else Strings.setupToolPermDisableAllTitle(it.label)
            },
        summary = shown?.change?.summary?.ifBlank { null },
        confirmText =
            if (shown?.enable == false) Strings.setupToolPermDisableAll()
            else Strings.setupToolPermEnableAll(),
        destructive = shown?.enable == false,
        onConfirm = {
            val target = request
            onDismiss()
            if (target != null) onConfirm(target)
        },
        onDismissRequest = onDismiss,
    )
}

/** 将多行文本拆为去空白的非空条目列表。 */
private fun parseLines(text: String): List<String> =
    text.lines().map(String::trim).filter(String::isNotEmpty)

private fun additionalDirsSummary(dirs: List<String>): String =
    if (dirs.isEmpty()) Strings.setupToolPermAdditionalDirsSummary()
    else dirs.joinToString(", ").clipLine(100)

private fun additionalDirsValue(dirs: List<String>): String =
    if (dirs.isEmpty()) Strings.setupToolPermUnset() else Strings.setupToolPermDirCount(dirs.size)

private fun autoModeSummary(cfg: AutoModeConfig?): String {
    if (cfg == null || cfg.isEmpty) return Strings.setupToolPermAutoModeSummary()
    return listOfNotNull(
            cfg.allow
                .takeIf { it.isNotEmpty() }
                ?.let { Strings.setupToolPermAutoModeStatAllow(it.size) },
            cfg.environment
                .takeIf { it.isNotEmpty() }
                ?.let { Strings.setupToolPermAutoModeStatEnv(it.size) },
            cfg.hardDeny
                .takeIf { it.isNotEmpty() }
                ?.let { Strings.setupToolPermAutoModeStatHardDeny(it.size) },
            cfg.softDeny
                .takeIf { it.isNotEmpty() }
                ?.let { Strings.setupToolPermAutoModeStatSoftDeny(it.size) },
        )
        .joinToString(" · ")
}

/** Claude Code 额外权限设置分组：禁用完全放行模式、额外工作目录、自动判断规则集。 */
@Composable
private fun PermissionExtrasGroup(
    view: PermissionsView?,
    editable: Boolean,
    onToggleDisableBypass: (Boolean) -> Unit,
    onEditDirs: () -> Unit,
    onEditAutoMode: () -> Unit,
) {
    PreferenceGroup(title = Strings.setupToolPermExtrasTitle()) {
        if (view == null) {
            item { LoadingRow() }
            return@PreferenceGroup
        }
        item(key = "disable-bypass") {
            SwitchPreference(
                checked = view.disableBypassPermissionsMode == "disable",
                onCheckedChange = onToggleDisableBypass,
                title = Strings.setupToolPermDisableBypassTitle(),
                summary = Strings.setupToolPermDisableBypassSummary(),
                enabled = editable,
            )
        }
        item(key = "additional-dirs") {
            ArrowPreference(
                title = Strings.setupToolPermAdditionalDirsTitle(),
                summary = additionalDirsSummary(view.additionalDirectories),
                endActions = { PreferenceValue(additionalDirsValue(view.additionalDirectories)) },
                enabled = editable,
                onClick = onEditDirs,
            )
        }
        item(key = "auto-mode") {
            val configured = view.autoMode != null && !view.autoMode.isEmpty
            ArrowPreference(
                title = Strings.setupToolPermAutoModeTitle(),
                summary = autoModeSummary(view.autoMode),
                endActions = {
                    PreferenceValue(
                        if (configured) Strings.setupToolPermConfigured()
                        else Strings.setupToolPermUnset(),
                    )
                },
                enabled = editable,
                onClick = onEditAutoMode,
            )
        }
    }
}

@Composable
private fun PermissionExtrasDialogs(
    editingDirs: Boolean,
    currentDirs: List<String>,
    onDismissDirs: () -> Unit,
    onSaveDirs: (List<String>, (String?) -> Unit) -> Unit,
    editingAutoMode: Boolean,
    currentAutoMode: AutoModeConfig?,
    onDismissAutoMode: () -> Unit,
    onSaveAutoMode: (AutoModeConfig?, (String?) -> Unit) -> Unit,
) {
    AdditionalDirsDialog(
        show = editingDirs,
        initial = currentDirs,
        onDismiss = onDismissDirs,
        onSave = onSaveDirs,
    )
    AutoModeDialog(
        show = editingAutoMode,
        initial = currentAutoMode,
        onDismiss = onDismissAutoMode,
        onSave = onSaveAutoMode,
    )
}

@Composable
private fun AdditionalDirsDialog(
    show: Boolean,
    initial: List<String>,
    onDismiss: () -> Unit,
    onSave: (List<String>, (String?) -> Unit) -> Unit,
) {
    var text by remember { mutableStateOf("") }
    var saving by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(show) {
        if (show) {
            text = initial.joinToString("\n")
            saving = false
            error = null
        }
    }
    PageBottomSheet(
        show = show,
        onDismissRequest = { if (!saving) onDismiss() },
        title = Strings.setupToolPermAdditionalDirsTitle(),
        allowDismiss = !saving,
        bottomBar = {
            ButtonBar(
                ButtonBarAction(
                    Strings.commonCancel(),
                    enabled = !saving,
                    onClick = { if (!saving) onDismiss() },
                ),
                ButtonBarAction(
                    if (saving) Strings.setupToolPermSaving() else Strings.setupClaudeSave(),
                    enabled = !saving,
                    role = ButtonRole.Primary,
                    onClick = {
                        saving = true
                        error = null
                        onSave(parseLines(text)) { problem ->
                            saving = false
                            error = problem
                        }
                    },
                ),
            )
        },
    ) {
        DialogTextField(
            value = text,
            onValueChange = { text = it },
            title = Strings.setupToolPermAdditionalDirsTitle(),
            hint = Strings.setupToolPermAdditionalDirsHint(),
            enabled = !saving,
            singleLine = false,
            minLines = 4,
            maxLines = 8,
        )
        SmallNote(Strings.setupToolPermAdditionalDirsSummary())
        error?.let { SmallNote(it, error = true) }
    }
}

@Composable
private fun AutoModeDialog(
    show: Boolean,
    initial: AutoModeConfig?,
    onDismiss: () -> Unit,
    onSave: (AutoModeConfig?, (String?) -> Unit) -> Unit,
) {
    var allowText by remember { mutableStateOf("") }
    var envText by remember { mutableStateOf("") }
    var hardDenyText by remember { mutableStateOf("") }
    var softDenyText by remember { mutableStateOf("") }
    var saving by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(show) {
        if (show) {
            allowText = initial?.allow.orEmpty().joinToString("\n")
            envText = initial?.environment.orEmpty().joinToString("\n")
            hardDenyText = initial?.hardDeny.orEmpty().joinToString("\n")
            softDenyText = initial?.softDeny.orEmpty().joinToString("\n")
            saving = false
            error = null
        }
    }
    PageBottomSheet(
        show = show,
        onDismissRequest = { if (!saving) onDismiss() },
        title = Strings.setupToolPermAutoModeTitle(),
        allowDismiss = !saving,
        bottomBar = {
            ButtonBar(
                ButtonBarAction(
                    Strings.commonCancel(),
                    enabled = !saving,
                    onClick = { if (!saving) onDismiss() },
                ),
                ButtonBarAction(
                    if (saving) Strings.setupToolPermSaving() else Strings.setupClaudeSave(),
                    enabled = !saving,
                    role = ButtonRole.Primary,
                    onClick = {
                        saving = true
                        error = null
                        val cfg =
                            AutoModeConfig(
                                    allow = parseLines(allowText),
                                    environment = parseLines(envText),
                                    hardDeny = parseLines(hardDenyText),
                                    softDeny = parseLines(softDenyText),
                                )
                                .takeUnless { it.isEmpty }
                        onSave(cfg) { problem ->
                            saving = false
                            error = problem
                        }
                    },
                ),
            )
        },
    ) {
        AutoModeDialogBody(
            allowText = allowText,
            onAllowChange = { allowText = it },
            envText = envText,
            onEnvChange = { envText = it },
            hardDenyText = hardDenyText,
            onHardDenyChange = { hardDenyText = it },
            softDenyText = softDenyText,
            onSoftDenyChange = { softDenyText = it },
            saving = saving,
            error = error,
        )
    }
}

@Composable
private fun AutoModeDialogBody(
    allowText: String,
    onAllowChange: (String) -> Unit,
    envText: String,
    onEnvChange: (String) -> Unit,
    hardDenyText: String,
    onHardDenyChange: (String) -> Unit,
    softDenyText: String,
    onSoftDenyChange: (String) -> Unit,
    saving: Boolean,
    error: String?,
) {
    DialogTextField(
        value = allowText,
        onValueChange = onAllowChange,
        title = Strings.setupToolPermAutoModeAllow(),
        hint = Strings.setupToolPermAutoModeHint(),
        enabled = !saving,
        singleLine = false,
        minLines = 2,
        maxLines = 6,
    )
    DialogTextField(
        value = envText,
        onValueChange = onEnvChange,
        title = Strings.setupToolPermAutoModeEnvironment(),
        hint = Strings.setupToolPermAutoModeHint(),
        enabled = !saving,
        singleLine = false,
        minLines = 2,
        maxLines = 6,
    )
    DialogTextField(
        value = hardDenyText,
        onValueChange = onHardDenyChange,
        title = Strings.setupToolPermAutoModeHardDeny(),
        hint = Strings.setupToolPermAutoModeHint(),
        enabled = !saving,
        singleLine = false,
        minLines = 2,
        maxLines = 6,
    )
    DialogTextField(
        value = softDenyText,
        onValueChange = onSoftDenyChange,
        title = Strings.setupToolPermAutoModeSoftDeny(),
        hint = Strings.setupToolPermAutoModeHint(),
        enabled = !saving,
        singleLine = false,
        minLines = 2,
        maxLines = 6,
    )
    error?.let { SmallNote(it, error = true) }
}
