package com.dzshzx.zeta.ui.setup

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardType
import com.dzshzx.zeta.core.HarnessCaps
import com.dzshzx.zeta.core.HarnessDesc
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.claude.AgyHookDraft
import com.dzshzx.zeta.core.claude.AgyHookEntry
import com.dzshzx.zeta.core.claude.AgyHooksView
import com.dzshzx.zeta.core.clipLine
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DialogTextField
import com.dzshzx.zeta.ui.components.miuix.DropdownField
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.RowMoreMenu
import com.dzshzx.zeta.ui.components.miuix.SegmentedTabs
import com.dzshzx.zeta.ui.components.miuix.SwitchLoadingPreference
import com.dzshzx.zeta.ui.components.rememberRetained
import top.yukonga.miuix.kmp.basic.BasicComponent

internal val HookEvents =
    listOf("SessionStart", "PreInvocation", "PreToolUse", "PostToolUse", "PostInvocation", "Stop")

private val HookScopeValues = listOf("user", "project")

/** 钩子页下面的说明：用户级、项目级钩子文件照工具描述说，描述里没给时不说。 */
private fun hooksFooter(desc: HarnessDesc): String? =
    if (desc.hooksFile.isEmpty() || desc.projectHooksFile.isEmpty()) null
    else Strings.setupAgyHooksFooter(desc.hooksFile, desc.projectHooksFile)

@Composable
internal fun AgyHooksScreen(
    backend: String,
    harness: String,
    onBack: () -> Unit,
) {
    val client = rememberAgyConfigClient(backend, harness)
    val cwd = LocalDeviceSettings.current.defaultCwd(backend)
    val state = rememberConfigState<AgyHooksView>()
    val desc = Harnesses.desc(harness)
    val isGlobalToggle = desc.caps.hookToggle == HarnessCaps.HOOK_TOGGLE_GLOBAL
    val hookEvents = remember(desc) { desc.hookEvents.ifEmpty { HookEvents } }
    val defaultEvent =
        remember(hookEvents) {
            if ("PreToolUse" in hookEvents) "PreToolUse" else hookEvents.first()
        }
    val footer = hooksFooter(desc)
    val view = state.value
    var editing by remember { mutableStateOf<AgyHookDraft?>(null) }
    var editingKey by remember { mutableStateOf<String?>(null) }
    var deleting by remember { mutableStateOf<AgyHookEntry?>(null) }

    LaunchedEffect(backend, harness, cwd) {
        state.load(Strings.setupAgyHooksLoadFailed()) { client.hooks(cwd) }
    }

    val shownDeleting = rememberRetained(deleting)
    val creating = state.isBusy(CreateHookKey)
    val editorBusy = state.isBusy(editingKey ?: CreateHookKey)
    MiuixPage(
        title = Strings.setupAgyHooksTitle(),
        onBack = onBack,
        actions = {
            IconActionButton(
                MiuixSymbolIcons.Add,
                Strings.setupAgyHookAdd(),
                enabled = !creating,
            ) {
                editingKey = null
                editing = AgyHookDraft("", "", "user", true, defaultEvent, "", "", 0)
            }
        },
        dialogs = {
            ConfigNoticeDialog(state.notice) { state.notice = null }
            HookEditorDialog(
                draft = editing,
                saving = editorBusy,
                events = hookEvents,
                requireName = !isGlobalToggle,
                onDismiss = {
                    editing = null
                    editingKey = null
                },
                onSave = { draft ->
                    val key = editingKey ?: CreateHookKey
                    editing = null
                    editingKey = null
                    state.change(key = key) { client.saveHook(cwd, draft) }
                },
            )
            ConfirmDialog(
                show = deleting != null,
                title = Strings.setupClaudeDelete(),
                summary = shownDeleting?.name,
                confirmText = Strings.setupClaudeDelete(),
                confirmEnabled = shownDeleting?.let { !state.isBusy(hookKey(it)) } ?: true,
                destructive = true,
                onConfirm = {
                    val h = deleting
                    deleting = null
                    if (h != null) {
                        state.change(key = hookKey(h)) { client.deleteHook(cwd, h.scope, h.name) }
                    }
                },
                onDismissRequest = { deleting = null },
            )
        },
    ) {
        if (isGlobalToggle && view != null) {
            item(key = "global-toggle") {
                HooksGlobalToggleGroup(
                    enabled = !view.disabled,
                    busy = state.isBusy(GlobalToggleHookKey),
                    onToggle = { on ->
                        state.change(key = GlobalToggleHookKey) {
                            client.setHookEnabled(cwd, "user", "*", on)
                        }
                    },
                )
            }
        }
        item(key = "hooks") {
            HooksListGroup(
                hooks = view?.hooks,
                loadError = state.loadError,
                footer = footer,
                showRowToggle = !isGlobalToggle,
                defaultEvent = defaultEvent,
                isBusy = state::isBusy,
                onRetry = state::reload,
                onToggle = { hook, on ->
                    state.change(key = hookKey(hook)) {
                        client.setHookEnabled(cwd, hook.scope, hook.name, on)
                    }
                },
                onEdit = { key, draft ->
                    editingKey = key
                    editing = draft
                },
                onDelete = { deleting = it },
            )
        }
    }
}

private const val CreateHookKey = "__create__"
private const val GlobalToggleHookKey = "__global_toggle__"

private fun hookKey(hook: AgyHookEntry): String = "${hook.scope}:${hook.plugin}:${hook.name}"

@Composable
private fun HooksGlobalToggleGroup(
    enabled: Boolean,
    busy: Boolean,
    onToggle: (Boolean) -> Unit,
) {
    PreferenceGroup {
        item(key = "global") {
            SwitchLoadingPreference(
                checked = enabled,
                onCheckedChange = onToggle,
                title = Strings.setupAgyHooksGlobalEnable(),
                summary = Strings.setupAgyHooksGlobalEnableSummary(),
                isLoading = busy,
                enabled = !busy,
            )
        }
    }
}

@Composable
private fun HooksListGroup(
    hooks: List<AgyHookEntry>?,
    loadError: String?,
    footer: String?,
    showRowToggle: Boolean,
    defaultEvent: String,
    isBusy: (String) -> Boolean,
    onRetry: () -> Unit,
    onToggle: (AgyHookEntry, Boolean) -> Unit,
    onEdit: (String, AgyHookDraft) -> Unit,
    onDelete: (AgyHookEntry) -> Unit,
) {
    PreferenceGroup(title = Strings.setupAgyHooksTitle(), footer = footer) {
        when {
            hooks == null -> loadPendingItem(loadError, Strings.setupAgyHooksLoadFailed(), onRetry)
            hooks.isEmpty() -> item { EmptyRow(Strings.setupAgyHooksEmpty()) }
            else ->
                hooks.forEach { hook ->
                    val key = hookKey(hook)
                    item(key = key) {
                        HookRow(
                            hook = hook,
                            busy = isBusy(key),
                            showToggle = showRowToggle,
                            onToggle = { on -> onToggle(hook, on) },
                            onEdit = { onEdit(key, hook.toDraft(defaultEvent)) },
                            onDelete = { onDelete(hook) },
                        )
                    }
                }
        }
    }
}

private fun AgyHookEntry.toDraft(defaultEvent: String): AgyHookDraft =
    AgyHookDraft(
        originalName = name,
        name = name,
        scope = scope,
        enabled = enabled,
        event = event.ifBlank { defaultEvent },
        matcher = matcher,
        command = command,
        timeout = timeout,
    )

@Composable
private fun HookRow(
    hook: AgyHookEntry,
    busy: Boolean,
    showToggle: Boolean,
    onToggle: (Boolean) -> Unit,
    onEdit: () -> Unit,
    onDelete: () -> Unit,
) {
    val scopePart = if (hook.plugin.isNotBlank()) "${hook.scope} (${hook.plugin})" else hook.scope
    val summary =
        listOf(scopePart, hook.events.joinToString(", "), hook.command)
            .filter { it.isNotBlank() }
            .joinToString(" · ")
    if (hook.readOnly) {
        BasicComponent(
            title = hook.name,
            summary = summary,
            endActions = { PreferenceValue(Strings.setupAgyHookReadOnly()) },
        )
        return
    }
    if (!showToggle) {
        BasicComponent(
            title = hook.name,
            summary = summary.clipLine(120),
            endActions = { HookRowMenu(hook.name, busy, onEdit, onDelete) },
            enabled = !busy,
        )
        return
    }
    SwitchLoadingPreference(
        checked = hook.enabled,
        onCheckedChange = onToggle,
        title = hook.name,
        summary = summary.clipLine(120),
        isLoading = busy,
        enabled = !busy,
        endActions = { HookRowMenu(hook.name, busy, onEdit, onDelete) },
    )
}

@Composable
private fun HookRowMenu(
    name: String,
    busy: Boolean,
    onEdit: () -> Unit,
    onDelete: () -> Unit,
) {
    RowMoreMenu(
        contentDescription = Strings.setupClaudeMoreFor(name),
        entries =
            listOf(
                MenuEntry(
                    items =
                        listOf(
                            MenuItem(
                                text = Strings.setupClaudeEdit(),
                                enabled = !busy,
                                onClick = onEdit,
                            ),
                            MenuItem(
                                text = Strings.setupClaudeDelete(),
                                enabled = !busy,
                                onClick = onDelete,
                                alert = true,
                            ),
                        ),
                ),
            ),
    )
}

@Composable
internal fun HookEditorDialog(
    draft: AgyHookDraft?,
    saving: Boolean,
    onDismiss: () -> Unit,
    onSave: (AgyHookDraft) -> Unit,
    events: List<String> = HookEvents,
    requireName: Boolean = true,
) {
    val shown = rememberRetained(draft)
    val eventOptions = remember(events) { events.ifEmpty { HookEvents } }
    var name by remember { mutableStateOf("") }
    var scope by remember { mutableStateOf("user") }
    var event by remember { mutableStateOf(eventOptions.first()) }
    var matcher by remember { mutableStateOf("") }
    var command by remember { mutableStateOf("") }
    var timeout by remember { mutableStateOf("") }
    LaunchedEffect(draft) {
        if (draft != null) {
            name = draft.name
            scope = draft.scope.ifBlank { "user" }
            event = draft.event.ifBlank { eventOptions.first() }
            matcher = draft.matcher
            command = draft.command
            timeout = if (draft.timeout > 0) draft.timeout.toString() else ""
        }
    }
    val canSave = (!requireName || name.isNotBlank()) && command.isNotBlank() && !saving
    PageBottomSheet(
        show = draft != null,
        onDismissRequest = onDismiss,
        title = Strings.setupAgyHooksTitle(),
        bottomBar = {
            ButtonBar(
                ButtonBarAction(Strings.commonCancel(), onClick = onDismiss),
                ButtonBarAction(
                    Strings.setupClaudeSave(),
                    enabled = canSave,
                    role = ButtonRole.Primary,
                    onClick = {
                        shown?.let { cur ->
                            onSave(
                                cur.copy(
                                    name = name.trim(),
                                    scope = scope,
                                    event = event,
                                    matcher = matcher.trim(),
                                    command = command.trim(),
                                    timeout = timeout.trim().toIntOrNull()?.coerceAtLeast(0) ?: 0,
                                ),
                            )
                        }
                    },
                ),
            )
        },
    ) {
        HookEditorBody(
            scope = scope,
            scopeEditable = shown?.originalName.isNullOrBlank(),
            onScopeChange = { scope = it },
            requireName = requireName,
            name = name,
            onNameChange = { name = it },
            event = event,
            eventOptions = eventOptions,
            onEventChange = { event = it },
            matcher = matcher,
            onMatcherChange = { matcher = it },
            command = command,
            onCommandChange = { command = it },
            timeout = timeout,
            onTimeoutChange = { timeout = it },
            saving = saving,
        )
    }
}

@Composable
private fun HookEditorBody(
    scope: String,
    scopeEditable: Boolean,
    onScopeChange: (String) -> Unit,
    requireName: Boolean,
    name: String,
    onNameChange: (String) -> Unit,
    event: String,
    eventOptions: List<String>,
    onEventChange: (String) -> Unit,
    matcher: String,
    onMatcherChange: (String) -> Unit,
    command: String,
    onCommandChange: (String) -> Unit,
    timeout: String,
    onTimeoutChange: (String) -> Unit,
    saving: Boolean,
) {
    SegmentedTabs(
        tabs = listOf(Strings.setupAgyHookScopeUser(), Strings.setupAgyHookScopeProject()),
        selectedIndex = HookScopeValues.indexOf(scope).coerceAtLeast(0),
        onSelect = { i -> HookScopeValues.getOrNull(i)?.let(onScopeChange) },
        modifier = Modifier.fillMaxWidth(),
        enabled = !saving && scopeEditable,
    )
    if (requireName) {
        DialogTextField(
            value = name,
            onValueChange = onNameChange,
            title = Strings.setupAgyHookFieldName(),
            hint = Strings.setupAgyHookFieldNameHint(),
            enabled = !saving,
            showClearButton = true,
        )
    }
    DropdownField(
        title = Strings.setupAgyHookFieldEvent(),
        value = event,
        options = eventOptions,
        enabled = !saving,
        onSelect = onEventChange,
    )
    DialogTextField(
        value = matcher,
        onValueChange = onMatcherChange,
        title = Strings.setupAgyHookFieldMatcher(),
        hint = Strings.setupAgyHookOptionalHint(),
        enabled = !saving,
        showClearButton = true,
    )
    DialogTextField(
        value = command,
        onValueChange = onCommandChange,
        title = Strings.setupAgyHookFieldCommand(),
        hint = Strings.setupAgyHookFieldCommandHint(),
        enabled = !saving,
        showClearButton = true,
    )
    DialogTextField(
        value = timeout,
        onValueChange = onTimeoutChange,
        title = Strings.setupAgyHookFieldTimeout(),
        hint = Strings.setupAgyHookOptionalHint(),
        enabled = !saving,
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
    )
}
