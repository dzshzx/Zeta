package com.dzshzx.zeta.ui.settings

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.platform.LocalContext
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.claude.ClaudeConfigCore
import com.dzshzx.zeta.core.claude.ClaudeDefaults
import com.dzshzx.zeta.core.effortChoices
import com.dzshzx.zeta.core.effortLabel
import com.dzshzx.zeta.core.formatTokens
import com.dzshzx.zeta.core.hub.HubEffortConfig
import com.dzshzx.zeta.core.hub.HubEffortRow
import com.dzshzx.zeta.core.hub.HubModelChoices
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.permissionModeLabel
import com.dzshzx.zeta.ui.chat.permissionModesOf
import com.dzshzx.zeta.ui.chat.toolPermissionsOf
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.ErrorRow
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.miuix.ValuePickerRow
import com.dzshzx.zeta.ui.setup.problem
import com.dzshzx.zeta.ui.setup.rememberConfigClient
import com.dzshzx.zeta.ui.setup.runConfig

/*
 * 一台主机上新对话的默认值：读写那台 Claude Code 自己的设置（~/.claude/settings.json，[DeviceSettingsStore.claudeDefaults]），
 * 和那边终端里 /model、/effort 存为默认是同一份，所以每台主机各是各的。对话里选的只管那个对话，不改这里。
 */

/** 还没读到工具 [harness] 的设置（环境没就绪、读失败）时的一行（主机页的「新对话默认」一组只剩它，默认思考强度页同样）。 */
private fun notReadFor(harness: String): String =
    Strings.settingsDefaultsNotRead(Harnesses.title(harness))

/** 没设默认模型时「默认模型」的值：用账号时是工具内置的默认，走中转时跟随设备设置。 */
internal fun defaultModelFollowLabel(choices: HubModelChoices, harness: String): String =
    if (choices.isRelay) harnessFollowLabel(harness)
    else Strings.settingsDefaultsModelBuiltin(Harnesses.title(harness))

internal fun effortFooter(waiting: Boolean, harness: String): String {
    val desc = Harnesses.desc(harness)
    val cmd = desc.effortCommand
    return when {
        waiting && cmd.isNotEmpty() ->
            Strings.settingsDefaultsEffortFooterPendingWithCommand(cmd, desc.title)
        waiting -> Strings.settingsDefaultsEffortFooterPending(desc.title)
        cmd.isNotEmpty() -> Strings.settingsDefaultsEffortFooterWithCommand(cmd)
        else -> Strings.settingsDefaultsEffortFooter()
    }
}

/** 改主机 [backend] 上的一项默认值：在后台写那台的 settings.json，写成了更新设备设置缓存，没写成弹一句原因。 */
@Composable
private fun rememberDefaultsWriter(
    backend: String,
    harness: String = Harnesses.DEFAULT,
): (ClaudeConfigCore.() -> ClaudeDefaults) -> Unit {
    val deviceSettings = LocalDeviceSettings.current
    val client = rememberConfigClient(backend, harness)
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    return { change ->
        val epoch = deviceSettings.modelEpoch(backend, harness)
        val choicesGenAtStart = deviceSettings.choicesGen(backend, harness)
        val prevDefaults = deviceSettings.claudeDefaults(backend, harness)
        scope.runConfig(
            {
                val updated = client.change()
                val effortInputsUnchanged =
                    prevDefaults != null &&
                        prevDefaults.model == updated.model &&
                        prevDefaults.effort == updated.effort &&
                        prevDefaults.efforts == updated.efforts
                val effort =
                    if (effortInputsUnchanged) {
                        null
                    } else {
                        deviceSettings.fetchEffortConfigOrNull(backend, harness, updated)
                    }
                Triple(updated, effort, effortInputsUnchanged)
            },
        ) { result ->
            result
                .onSuccess { (updated, effort, effortInputsUnchanged) ->
                    if (
                        deviceSettings.isCurrentModelEpoch(backend, epoch, harness) &&
                            backend in deviceSettings.backends
                    ) {
                        val choicesUnchanged =
                            deviceSettings.choicesGen(backend, harness) == choicesGenAtStart
                        deviceSettings.updateClaudeDefaults(
                            backend,
                            updated,
                            harness,
                            effortConfig = effort.takeIf { choicesUnchanged },
                            preserveEffort = effortInputsUnchanged && choicesUnchanged,
                        )
                    } else if (backend in deviceSettings.backends) {
                        deviceSettings.refreshClaudeDefaults(backend, harness)
                    }
                }
                .onFailure {
                    context.showToast(
                        Strings.settingsDefaultsChangeFailed(it.problem()),
                        long = true,
                    )
                }
        }
    }
}

/** 「默认模型」由核心按来源写入；跟随是清除当前来源的覆盖。 */
@Composable
internal fun DefaultModelPreference(
    backend: String,
    harness: String = Harnesses.DEFAULT,
    pendingSummary: String? = null,
) {
    val deviceSettings = LocalDeviceSettings.current
    val write = rememberDefaultsWriter(backend, harness)
    val defaults = deviceSettings.claudeDefaults(backend, harness)
    val choices = deviceSettings.modelChoices(backend, harness)
    val unavailable = choices.isUnknown
    ModelDropdownPreference(
        title = Strings.settingsDefaultsModel(),
        choices = choices,
        harness = harness,
        value = defaults?.model?.takeIf { it != Conversation.DEFAULT_MODEL },
        followLabel = defaultModelFollowLabel(choices, harness),
        summary =
            if (unavailable) pendingSummary ?: modelListPending(deviceSettings, backend) else null,
        enabled = !unavailable,
    ) { value ->
        if (deviceSettings.modelChoiceSelectable(backend, value, harness)) {
            write { setDefaultModel(value) }
        }
    }
}

/** 思考强度按模型分档的工具的「默认思考强度」内联下拉：档位、当前值与是否允许清回默认直接取自中枢下发的 [HubEffortConfig]。 */
@Composable
internal fun PerModelEffortPreference(
    backend: String,
    harness: String,
    levels: List<String>,
    value: String?,
    clearable: Boolean = false,
) {
    val write = rememberDefaultsWriter(backend, harness)
    FollowDropdownPreference(
        title = Strings.settingsDefaultsEffort(),
        choices = effortChoices(levels),
        value = value,
        unknown = { effortLabel(it) ?: it },
        followLabel = if (clearable) harnessFollowLabel(harness) else null,
    ) { picked ->
        if (clearable || picked != null) {
            write { setDefaultEffort(null, picked) }
        }
    }
}

@Composable
private fun TokenChoicePreference(
    title: String,
    presets: List<Long>,
    current: Long?,
    followLabel: String,
    onSelect: (Long?) -> Unit,
) {
    FollowDropdownPreference(
        title = title,
        choices = presets.map { it.toString() to formatTokens(it) },
        value = current?.toString(),
        unknown = { it.toLongOrNull()?.let(::formatTokens) ?: it },
        followLabel = followLabel,
    ) { value ->
        onSelect(value?.toLong())
    }
}

/** Codex 的「自动压缩阈值」（~/.codex/config.toml 的 model_auto_compact_token_limit）。 */
@Composable
internal fun AutoCompactLimitPreference(
    backend: String,
    harness: String = Harnesses.CODEX,
) {
    val deviceSettings = LocalDeviceSettings.current
    val write = rememberDefaultsWriter(backend, harness)
    val defaults = deviceSettings.claudeDefaults(backend, harness)
    TokenChoicePreference(
        title = Strings.settingsDefaultsAutoCompactLimit(),
        presets = deviceSettings.claudeLocal(backend).effectiveAutoCompactLimits(),
        current = defaults?.autoCompactTokenLimit,
        followLabel = Strings.settingsDefaultsAutoCompactLimitDefault(),
    ) { tokens ->
        val nextScope = if (tokens == null) "" else defaults?.autoCompactTokenLimitScope.orEmpty()
        write { setAutoCompactLimit(tokens, nextScope) }
    }
}

/** Codex 的「自动压缩计数范围」（model_auto_compact_token_limit_scope）：默认 / 全量上下文 / 前缀后正文。 */
@Composable
internal fun AutoCompactLimitScopePreference(
    backend: String,
    harness: String = Harnesses.CODEX,
) {
    val deviceSettings = LocalDeviceSettings.current
    val write = rememberDefaultsWriter(backend, harness)
    val defaults = deviceSettings.claudeDefaults(backend, harness)
    val choices = Harnesses.desc(harness).autoCompactLimitScopes.map { it.value to it.label }
    FollowDropdownPreference(
        title = Strings.settingsDefaultsAutoCompactScope(),
        choices = choices,
        value = defaults?.autoCompactTokenLimitScope?.ifEmpty { null },
        followLabel = Strings.settingsDefaultsAutoCompactScopeDefault(),
    ) { value ->
        write { setAutoCompactLimit(defaults?.autoCompactTokenLimit, value.orEmpty()) }
    }
}

/**
 * 「上下文窗口」：settings.json 的 autoCompactWindow，会话用到这么多 token 就算满，自动压缩按它算；跟随是删掉它，按模型本身的窗口。 设置里是别的数
 * （终端里改的）时照样列出来。已经在跑的对话下次起进程时生效。
 */
@Composable
internal fun CompactWindowPreference(
    backend: String,
    harness: String = Harnesses.DEFAULT,
) {
    val deviceSettings = LocalDeviceSettings.current
    val write = rememberDefaultsWriter(backend, harness)
    val defaults = deviceSettings.claudeDefaults(backend, harness)
    TokenChoicePreference(
        title = Strings.settingsDefaultsContextWindow(),
        presets = deviceSettings.claudeLocal(backend).effectiveCompactWindows(),
        current = defaults?.compactWindow,
        followLabel = Strings.settingsDefaultsContextWindowModel(),
    ) { tokens ->
        write { setCompactWindow(tokens) }
    }
}

/**
 * 「默认权限模式」（另有全部放行的工具叫「默认模式」）：列工具描述里的模式，写那种工具自己的设置（Claude Code 的 permissions.defaultMode、Antigravity
 * 的 agentMode）。
 */
@Composable
internal fun DefaultPermissionModePreference(
    backend: String,
    harness: String = Harnesses.DEFAULT,
) {
    val deviceSettings = LocalDeviceSettings.current
    val write = rememberDefaultsWriter(backend, harness)
    FollowDropdownPreference(
        title =
            if (Harnesses.desc(harness).caps.allowAll) Strings.settingsDefaultsAgyMode()
            else Strings.settingsDefaultsMode(),
        choices = permissionModesOf(harness),
        value = deviceSettings.defaultPermissionMode(backend, harness),
        unknown = ::permissionModeLabel,
        followLabel = null,
    ) { value ->
        value?.let { mode -> write { setDefaultPermissionMode(mode) } }
    }
}

/**
 * 「默认工具放行」（[com.dzshzx.zeta.core.HarnessCaps.toolPermission]，Antigravity 的 settings.json 的
 * toolPermission，没写时核心答逐项审核），模式不动。选全部放行以后，之后开始的对话的 「本对话全部放行」开着且关不掉（核心定）。
 */
@Composable
internal fun DefaultToolPermissionPreference(
    backend: String,
    harness: String,
) {
    val deviceSettings = LocalDeviceSettings.current
    val write = rememberDefaultsWriter(backend, harness)
    val defaults = deviceSettings.claudeDefaults(backend, harness)
    FollowDropdownPreference(
        title = Strings.settingsDefaultsAgyToolPerm(),
        choices = toolPermissionsOf(harness),
        value = defaults?.toolPermission,
        followLabel = null,
    ) { value ->
        value?.let { write { setDefaultToolPermission(it) } }
    }
}

/** 「审批策略」：正交权限模型工具（Codex）的 ~/.codex/config.toml 顶层 approval_policy。 */
@Composable
internal fun DefaultApprovalPolicyPreference(
    backend: String,
    harness: String,
) {
    val deviceSettings = LocalDeviceSettings.current
    val desc = Harnesses.desc(harness)
    val write = rememberDefaultsWriter(backend, harness)
    val defaults = deviceSettings.claudeDefaults(backend, harness)
    FollowDropdownPreference(
        title = Strings.settingsDefaultsApprovalPolicy(),
        choices = desc.approvalPolicies.map { it.value to it.label },
        value = defaults?.approvalPolicy,
        followLabel = Strings.settingsDefaultsModelBuiltin(desc.title),
    ) { value ->
        write { setDefaultApprovalPolicy(value) }
    }
}

/** 「审批人」：Codex 的 ~/.codex/config.toml 顶层 approvals_reviewer；没设时 Zeta 按用户本人审批，取首项，没有「内置默认」。 */
@Composable
internal fun DefaultApprovalsReviewerPreference(
    backend: String,
    harness: String,
) {
    val deviceSettings = LocalDeviceSettings.current
    val desc = Harnesses.desc(harness)
    val write = rememberDefaultsWriter(backend, harness)
    val defaults = deviceSettings.claudeDefaults(backend, harness)
    FollowDropdownPreference(
        title = Strings.settingsDefaultsApprovalsReviewer(),
        choices = desc.approvalsReviewers.map { it.value to it.label },
        value =
            defaults?.let {
                it.approvalsReviewer ?: desc.approvalsReviewers.firstOrNull()?.value
            },
        followLabel = null,
    ) { value ->
        value?.let { write { setDefaultApprovalsReviewer(it) } }
    }
}

/** 「沙箱模式」：正交权限模型工具（Codex）的 ~/.codex/config.toml 顶层 sandbox_mode。 */
@Composable
internal fun DefaultSandboxModePreference(
    backend: String,
    harness: String,
) {
    val deviceSettings = LocalDeviceSettings.current
    val desc = Harnesses.desc(harness)
    val write = rememberDefaultsWriter(backend, harness)
    val defaults = deviceSettings.claudeDefaults(backend, harness)
    FollowDropdownPreference(
        title = Strings.settingsDefaultsSandboxMode(),
        choices = desc.sandboxModes.map { it.value to it.label },
        value = defaults?.sandboxMode,
        followLabel = Strings.settingsDefaultsModelBuiltin(desc.title),
    ) { value ->
        write { setDefaultSandboxMode(value) }
    }
}

/**
 * 「默认思考强度」（思考强度分固定几档的工具 [harness]）：右边的值列出各模型的设置（和同组下拉行一样写在右边，放不下时省略），点开逐个模型改
 * （[DefaultEffortScreen]）。设置还没读到时整组只有一行说明（[DefaultsGroupPending]），不画这一行。
 */
@Composable
internal fun DefaultEffortEntry(
    backend: String,
    harness: String,
    onOpen: () -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    val defaults = deviceSettings.claudeDefaults(backend, harness) ?: return
    val choices = deviceSettings.modelChoices(backend, harness)
    val effortConfig = deviceSettings.effortConfig(backend, harness)
    ValuePickerRow(
        Strings.settingsDefaultsEffort(),
        effortSummary(defaults, choices, harness, effortConfig),
        onOpen,
    )
}

/**
 * 设置 › 一台主机 › 默认思考强度（工具 [harness] 的）：当前主力模型与已单独配置的旧模型各一行，未单独配置的旧版与其他模型统一由末尾「其他模型」（顶层
 * `effortLevel`）接管；「跟随」是删掉该项配置。
 */
@Composable
internal fun DefaultEffortScreen(
    backend: String,
    harness: String,
    onBack: () -> Unit,
    problem: HostState? = null,
) {
    val deviceSettings = LocalDeviceSettings.current
    val write = rememberDefaultsWriter(backend, harness)
    val defaults = deviceSettings.claudeDefaults(backend, harness)
    val effortConfig = deviceSettings.effortConfig(backend, harness)
    val effortError = deviceSettings.effortConfigError(backend, harness)
    val choices = deviceSettings.modelChoices(backend, harness)
    val waiting = choices.isUnknown
    val usable = deviceSettings.usable(backend)
    LaunchedEffect(deviceSettings, backend, harness, usable, defaults) {
        if (usable) {
            deviceSettings.ensureModelChoices(backend, harness)
            deviceSettings.ensureEffortConfig(backend, harness)
        }
    }
    MiuixPage(title = Strings.settingsDefaultsEffort(), onBack = onBack) {
        item(key = "efforts") {
            PreferenceGroup(footer = effortFooter(waiting, harness)) {
                when {
                    defaults == null -> item { DefaultsGroupPending(backend, harness, problem) }
                    effortConfig != null ->
                        effortItems(
                            effortConfig.rows,
                            harnessFollowLabel(harness),
                            write,
                        )
                    effortError != null ->
                        item {
                            ErrorRow(
                                title = notReadFor(harness),
                                summary = effortError,
                                onRetry = { deviceSettings.retryEffortConfig(backend, harness) },
                            )
                        }
                    else ->
                        item {
                            LoadingRow(Strings.settingsDefaultsReading(Harnesses.title(harness)))
                        }
                }
            }
        }
    }
}

/** 各模型一行（「跟随」叫 [followLabel]），行过滤与分档规则由中枢统一投影下发；未单独配置的旧版与其他模型统一归入末尾「其他模型」。 */
private fun PreferenceGroupScope.effortItems(
    rows: List<HubEffortRow>,
    followLabel: String,
    write: (ClaudeConfigCore.() -> ClaudeDefaults) -> Unit,
) {
    for (row in rows) {
        item {
            val title = row.title.ifEmpty { Strings.settingsDefaultsOtherModels() }
            FollowDropdownPreference(
                title = title,
                choices = effortChoices(row.levels),
                value = row.value.ifEmpty { null },
                unknown = { effortLabel(it) ?: it },
                followLabel = followLabel,
            ) { level ->
                write { setDefaultEffort(row.model.ifEmpty { null }, level) }
            }
        }
    }
}

/**
 * 「Opus 5.5 超高，Fable 5.2 高」：优先使用中枢统一投影的 [HubEffortConfig.rows] 标题，使外层摘要与配置页内模型展示名一致； 未携带投影时回退
 * [choices]（见 [HubModelChoices.idName]）；只有顶层的就是那一档，都没设时说由工具 [harness] 定。
 */
internal fun effortSummary(
    defaults: ClaudeDefaults,
    choices: HubModelChoices,
    harness: String,
    effortConfig: HubEffortConfig? = null,
): String {
    val perModel: List<String>
    val rest: String?
    if (effortConfig != null) {
        perModel =
            effortConfig.rows
                .filter { it.model.isNotEmpty() && it.value.isNotEmpty() }
                .map { row ->
                    Strings.settingsDefaultsModelEffort(
                        row.title,
                        effortLabel(row.value) ?: row.value,
                    )
                }
        rest =
            effortConfig.rows
                .firstOrNull { it.model.isEmpty() }
                ?.value
                ?.ifEmpty { null }
                ?.let { effortLabel(it) ?: it }
    } else {
        perModel =
            defaults.efforts.map { (model, level) ->
                Strings.settingsDefaultsModelEffort(
                    choices.idName(model),
                    effortLabel(level) ?: level,
                )
            }
        rest = defaults.effort?.let { effortLabel(it) ?: it }
    }
    return when {
        perModel.isEmpty() -> rest ?: Strings.settingsDefaultsEffortUnset(Harnesses.title(harness))
        rest == null -> perModel.joinToString(Strings.settingsDefaultsCommaSeparator())
        else ->
            (perModel +
                    Strings.settingsDefaultsModelEffort(
                        Strings.settingsDefaultsOtherModels(),
                        rest,
                    ))
                .joinToString(Strings.settingsDefaultsCommaSeparator())
    }
}

/**
 * 设置首页一台主机那一行右边的值：默认模型和它的默认思考强度，比如「Opus 5.5 · 超高」。未指定模型时写「内置默认」（主机页下拉里 「Claude Code
 * 内置默认」的短说法，首页地方小；走中转时和下拉一样写 [defaultModelFollowLabel]）；非默认别名按中枢清单 [choices] 映射到完整 ID
 * 再查按模型存的思考强度，没单独设时用顶层那一档，都没设时只写模型。
 */
internal fun hostDefaultsSummary(
    defaults: ClaudeDefaults,
    choices: HubModelChoices,
    harness: String = Harnesses.DEFAULT,
): String {
    val model = defaults.model?.takeUnless { it == Conversation.DEFAULT_MODEL }
    val choice = model?.let { m -> choices.models.firstOrNull { it.value == m || it.id == m } }
    val id = choice?.id?.ifEmpty { null } ?: model
    val name =
        when {
            model == null && choices.isRelay -> defaultModelFollowLabel(choices, harness)
            model == null -> Strings.settingsHomeModelBuiltin()
            choice == null -> model
            else -> choice.shownName(choices.isRelay)
        }
    val effort = effortLabel(id?.let(defaults.efforts::get) ?: defaults.effort)
    return listOfNotNull(name, effort).joinToString(" · ")
}

/**
 * 主机 [backend] 上还没读到工具 [harness] 的设置时，「新对话默认」一组里只放这一行：能用时是正在读取，用不了时说读不到和为什么（[hostProblem]）。
 * 一行行灰着各写一遍「尚未读取」、右边又显示跟随之类的值，会让人以为读到了。
 */
@Composable
internal fun DefaultsGroupPending(
    backend: String,
    harness: String,
    problem: HostState? = null,
) {
    val deviceSettings = LocalDeviceSettings.current
    val shown = problem ?: hostProblem(deviceSettings, backend)
    val error = deviceSettings.claudeDefaultsError(backend, harness)
    when {
        shown != null -> EmptyRow(notReadFor(harness), shown.text)
        error != null ->
            ErrorRow(
                title = notReadFor(harness),
                summary = error,
                onRetry = { deviceSettings.refreshClaudeDefaults(backend, harness) },
            )
        else -> LoadingRow(Strings.settingsDefaultsReading(Harnesses.title(harness)))
    }
}

/** 模型下拉还没拿到清单、只能灰着时副标题写的原因：设备能用就是正在读取，用不了是设备的状态（[hostProblem]）。 */
internal fun modelListPending(
    deviceSettings: DeviceSettingsStore,
    backend: String,
    setup: SetupState? = null,
    linuxUser: String? = null,
): String =
    hostProblem(deviceSettings, backend, setup, linuxUser)?.text
        ?: Strings.settingsModelListReading()
