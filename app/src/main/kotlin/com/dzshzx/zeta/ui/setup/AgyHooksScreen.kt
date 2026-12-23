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
import com.dzshzx.zeta.core.clipLine
import com.dzshzx.zeta.core.harness.HarnessHookDraft
import com.dzshzx.zeta.core.harness.HarnessHookEntry
import com.dzshzx.zeta.core.harness.HarnessHooksView
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.ConfirmSheet
import com.dzshzx.zeta.ui.components.miuix.DialogTextField
import com.dzshzx.zeta.ui.components.miuix.DropdownField
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.RowMoreMenu
import com.dzshzx.zeta.ui.components.miuix.SegmentedTabs
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.SwitchLoadingPreference
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.components.rememberRetained
import top.yukonga.miuix.kmp.basic.BasicComponent

private val HookScopeValues = listOf("user", "project")

private fun hooksFooter(desc: HarnessDesc): String? =
    if (desc.hooksFile.isEmpty() || desc.projectHooksFile.isEmpty()) null
    else Strings.setupAgyHooksFooter(desc.hooksFile, desc.projectHooksFile)

@Composable
internal fun AgyHooksScreen(
    backend: String,
    harness: String,
    onBack: () -> Unit,
    onOpenSetup: (() -> Unit)? = null,
) {
    val client = rememberAgyConfigClient(backend, harness)
    val cwd = LocalDeviceSettings.current.defaultCwd(backend)
    val state = rememberConfigState<HarnessHooksView>()
    val desc = Harnesses.desc(harness)
    val isGlobalToggle = desc.caps.hookToggle == HarnessCaps.HOOK_TOGGLE_GLOBAL
    val hookEvents = desc.hookEvents
    val defaultEvent =
        remember(hookEvents) {
            if ("PreToolUse" in hookEvents) "PreToolUse" else hookEvents.firstOrNull().orEmpty()
        }
    val footer = hooksFooter(desc)
    val view = state.value
    var editing by remember { mutableStateOf<HarnessHookDraft?>(null) }
    var editingKey by remember { mutableStateOf<String?>(null) }
    var editorProblem by remember { mutableStateOf<String?>(null) }
    val closeEditor: () -> Unit = {
        editing = null
        editingKey = null
        editorProblem = null
    }
    var deleting by remember { mutableStateOf<HarnessHookEntry?>(null) }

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
            if (view != null) {
                IconActionButton(
                    MiuixSymbolIcons.Add,
                    Strings.setupAgyHookAdd(),
                    enabled = !creating,
                ) {
                    editingKey = null
                    editing = HarnessHookDraft("", "", "user", true, defaultEvent, "", "", 0)
                }
            }
        },
        dialogs = {
            ConfigNoticeDialog(state.notice) { state.notice = null }
            HookEditorDialog(
                draft = editing,
                saving = editorBusy,
                events = hookEvents,
                requireName = !isGlobalToggle,
                problem = editorProblem,
                onDismiss = closeEditor,
                onSave = { draft ->
                    val key = editingKey ?: CreateHookKey
                    if (!state.isBusy(key)) {
                        editorProblem = null
                        state.change(
                            key = key,
                            done = closeEditor,
                            onError = { editorProblem = it },
                        ) {
                            client.saveHook(cwd, draft)
                        }
                    }
                },
            )
            ConfirmDialog(
                show = deleting != null,
                title = Strings.setupHarnessDelete(),
                summary = shownDeleting?.name,
                confirmText = Strings.setupHarnessDelete(),
                confirmEnabled = shownDeleting?.let { !state.isBusy(hookKey(it)) } ?: true,
                destructive = true,
                onConfirm = {
                    val h = deleting
                    deleting = null
                    if (h != null) {
                        state.change(key = hookKey(h)) {
                            client.deleteHook(cwd, h.scope, h.name, h.rev)
                        }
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
                onOpenSetup = onOpenSetup,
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

private fun hookKey(hook: HarnessHookEntry): String = "${hook.scope}:${hook.plugin}:${hook.name}"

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
    hooks: List<HarnessHookEntry>?,
    loadError: String?,
    footer: String?,
    showRowToggle: Boolean,
    defaultEvent: String,
    isBusy: (String) -> Boolean,
    onRetry: () -> Unit,
    onOpenSetup: (() -> Unit)?,
    onToggle: (HarnessHookEntry, Boolean) -> Unit,
    onEdit: (String, HarnessHookDraft) -> Unit,
    onDelete: (HarnessHookEntry) -> Unit,
) {
    PreferenceGroup(title = Strings.setupAgyHooksTitle(), footer = footer) {
        when {
            hooks == null ->
                loadPendingItem(
                    loadError,
                    Strings.setupAgyHooksLoadFailed(),
                    onRetry,
                    onOpenSetup,
                )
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

private fun HarnessHookEntry.toDraft(defaultEvent: String): HarnessHookDraft =
    HarnessHookDraft(
        originalName = name,
        name = name,
        scope = scope,
        enabled = enabled,
        event = event.ifBlank { defaultEvent },
        matcher = matcher,
        command = command,
        timeout = timeout,
        originalRev = rev,
    )

@Composable
private fun HookRow(
    hook: HarnessHookEntry,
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
        ValueRow(
            title = hook.name,
            summary = summary,
            value = Strings.setupAgyHookReadOnly(),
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
        contentDescription = Strings.setupHarnessMoreFor(name),
        entries =
            listOf(
                MenuEntry(
                    items =
                        listOf(
                            MenuItem(
                                text = Strings.setupHarnessEdit(),
                                enabled = !busy,
                                onClick = onEdit,
                            ),
                            MenuItem(
                                text = Strings.setupHarnessDelete(),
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
    draft: HarnessHookDraft?,
    saving: Boolean,
    onDismiss: () -> Unit,
    onSave: (HarnessHookDraft) -> Unit,
    events: List<String> = emptyList(),
    requireName: Boolean = true,
    problem: String? = null,
) {
    val shown = rememberRetained(draft)
    var name by remember { mutableStateOf("") }
    var scope by remember { mutableStateOf("user") }
    var event by remember { mutableStateOf(events.firstOrNull().orEmpty()) }
    var matcher by remember { mutableStateOf("") }
    var command by remember { mutableStateOf("") }
    var timeout by remember { mutableStateOf("") }
    LaunchedEffect(draft) {
        if (draft != null) {
            name = draft.name
            scope = draft.scope.ifBlank { "user" }
            event = draft.event.ifBlank { events.firstOrNull().orEmpty() }
            matcher = draft.matcher
            command = draft.command
            timeout = if (draft.timeout > 0) draft.timeout.toString() else ""
        }
    }
    val canSave = (!requireName || name.isNotBlank()) && command.isNotBlank()
    ConfirmSheet(
        show = draft != null,
        onDismissRequest = onDismiss,
        title = Strings.setupAgyHooksTitle(),
        confirmText = Strings.setupHarnessSave(),
        confirmEnabled = canSave,
        busy = saving,
        onConfirm = {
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
    ) {
        HookEditorBody(
            scope = scope,
            scopeEditable = shown?.originalName.isNullOrBlank(),
            onScopeChange = { scope = it },
            requireName = requireName,
            name = name,
            onNameChange = { name = it },
            event = event,
            eventOptions = events,
            onEventChange = { event = it },
            matcher = matcher,
            onMatcherChange = { matcher = it },
            command = command,
            onCommandChange = { command = it },
            timeout = timeout,
            onTimeoutChange = { timeout = it },
            saving = saving,
        )
        problem?.let { SmallNote(it, error = true) }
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
