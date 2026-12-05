package com.dzshzx.zeta.ui.setup

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.HarnessDesc
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.claude.AgyConfigCore
import com.dzshzx.zeta.core.claude.AgyHookDraft
import com.dzshzx.zeta.core.claude.AgyHookEntry
import com.dzshzx.zeta.core.claude.AgyHooksView
import com.dzshzx.zeta.core.clipLine
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.AnchoredMenu
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DialogTextField
import com.dzshzx.zeta.ui.components.miuix.DropdownPill
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.FieldLabel
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.RowMoreMenu
import com.dzshzx.zeta.ui.components.miuix.SegmentedTabs
import com.dzshzx.zeta.ui.components.miuix.SwitchLoadingPreference
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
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
    hub: ConversationHub,
    backend: String,
    harness: String,
    onBack: () -> Unit,
) {
    val client = remember(hub, backend) { AgyConfigCore.of(hub, backend) }
    val cwd = hub.defaultCwd(backend)
    val state = rememberConfigState<AgyHooksView>()
    val footer = hooksFooter(Harnesses.desc(harness))
    val view = state.value
    var busyKeys by remember { mutableStateOf(emptySet<String>()) }
    var creating by remember { mutableStateOf(false) }
    var editing by remember { mutableStateOf<AgyHookDraft?>(null) }
    var editingKey by remember { mutableStateOf<String?>(null) }
    var deleting by remember { mutableStateOf<AgyHookEntry?>(null) }

    fun runRow(key: String, op: () -> AgyHooksView) {
        busyKeys = busyKeys + key
        state.change(
            key = key,
            done = { busyKeys = busyKeys - key },
            onError = { problem ->
                busyKeys = busyKeys - key
                state.notice = ConfigNotice(Strings.setupClaudeChangeFailed(), problem)
            },
            op = op,
        )
    }

    LaunchedEffect(backend, cwd) {
        state.load(Strings.setupAgyHooksLoadFailed()) { client.hooks(cwd) }
    }

    val shownDeleting = rememberRetained(deleting)
    val editorBusy = editingKey?.let { it in busyKeys } ?: creating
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
                editing = AgyHookDraft("", "", "user", true, "PreToolUse", "", "", 0)
            }
        },
        dialogs = {
            ConfigNoticeDialog(state.notice) { state.notice = null }
            HookEditorDialog(
                draft = editing,
                saving = editorBusy,
                onDismiss = {
                    editing = null
                    editingKey = null
                },
                onSave = { draft ->
                    val key = editingKey
                    editing = null
                    editingKey = null
                    if (key != null) {
                        runRow(key) { client.saveHook(cwd, draft) }
                    } else {
                        creating = true
                        state.change(
                            done = { creating = false },
                            onError = { problem ->
                                creating = false
                                state.notice =
                                    ConfigNotice(Strings.setupClaudeChangeFailed(), problem)
                            },
                        ) {
                            client.saveHook(cwd, draft)
                        }
                    }
                },
            )
            ConfirmDialog(
                show = deleting != null,
                title = Strings.setupClaudeDelete(),
                summary = shownDeleting?.name,
                confirmText = Strings.setupClaudeDelete(),
                confirmEnabled = shownDeleting?.let(::hookKey) !in busyKeys,
                destructive = true,
                onConfirm = {
                    val h = deleting
                    deleting = null
                    if (h != null) {
                        runRow(hookKey(h)) { client.deleteHook(cwd, h.scope, h.name) }
                    }
                },
                onDismissRequest = { deleting = null },
            )
        },
    ) {
        val current = view?.hooks
        item(key = "hooks") {
            PreferenceGroup(
                title = Strings.setupAgyHooksTitle(),
                footer = footer,
            ) {
                when {
                    current == null ->
                        loadPendingItem(
                            state.loadError,
                            Strings.setupAgyHooksLoadFailed(),
                            state::reload,
                        )
                    current.isEmpty() -> item { EmptyRow(Strings.setupAgyHooksEmpty()) }
                    else ->
                        current.forEach { hook ->
                            val key = hookKey(hook)
                            item(key = key) {
                                HookRow(
                                    hook = hook,
                                    busy = key in busyKeys,
                                    onToggle = { on ->
                                        runRow(key) {
                                            client.setHookEnabled(cwd, hook.scope, hook.name, on)
                                        }
                                    },
                                    onEdit = {
                                        editingKey = key
                                        editing =
                                            AgyHookDraft(
                                                originalName = hook.name,
                                                name = hook.name,
                                                scope = hook.scope,
                                                enabled = hook.enabled,
                                                event = hook.event.ifBlank { "PreToolUse" },
                                                matcher = hook.matcher,
                                                command = hook.command,
                                                timeout = hook.timeout,
                                            )
                                    },
                                    onDelete = { deleting = hook },
                                )
                            }
                        }
                }
            }
        }
    }
}

private fun hookKey(hook: AgyHookEntry): String = "${hook.scope}:${hook.plugin}:${hook.name}"

@Composable
private fun HookRow(
    hook: AgyHookEntry,
    busy: Boolean,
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
    SwitchLoadingPreference(
        checked = hook.enabled,
        onCheckedChange = onToggle,
        title = hook.name,
        summary = summary.clipLine(120),
        isLoading = busy,
        enabled = !busy,
        endActions = {
            RowMoreMenu(
                contentDescription = Strings.setupClaudeMoreFor(hook.name),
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
        },
    )
}

@Composable
internal fun HookEditorDialog(
    draft: AgyHookDraft?,
    saving: Boolean,
    onDismiss: () -> Unit,
    onSave: (AgyHookDraft) -> Unit,
) {
    val shown = rememberRetained(draft)
    var name by remember { mutableStateOf("") }
    var scope by remember { mutableStateOf("user") }
    var event by remember { mutableStateOf("PreToolUse") }
    var matcher by remember { mutableStateOf("") }
    var command by remember { mutableStateOf("") }
    var timeout by remember { mutableStateOf("") }
    LaunchedEffect(draft) {
        if (draft != null) {
            name = draft.name
            scope = draft.scope.ifBlank { "user" }
            event = draft.event.ifBlank { "PreToolUse" }
            matcher = draft.matcher
            command = draft.command
            timeout = if (draft.timeout > 0) draft.timeout.toString() else ""
        }
    }
    ConfirmDialog(
        show = draft != null,
        title = Strings.setupAgyHooksTitle(),
        summary = null,
        confirmText = Strings.setupClaudeSave(),
        confirmEnabled = name.isNotBlank() && command.isNotBlank() && !saving,
        onConfirm = {
            val cur = shown ?: return@ConfirmDialog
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
        },
        onDismissRequest = onDismiss,
    ) {
        Column(
            verticalArrangement = Arrangement.spacedBy(10.dp),
            modifier = Modifier.fillMaxWidth(),
        ) {
            SegmentedTabs(
                tabs = listOf(Strings.setupAgyHookScopeUser(), Strings.setupAgyHookScopeProject()),
                selectedIndex = HookScopeValues.indexOf(scope).coerceAtLeast(0),
                onSelect = { i -> HookScopeValues.getOrNull(i)?.let { scope = it } },
                modifier = Modifier.fillMaxWidth(),
            )
            DialogTextField(
                value = name,
                onValueChange = { name = it },
                title = Strings.setupAgyHookFieldName(),
                hint = Strings.setupAgyHookFieldNameHint(),
                enabled = !saving,
                showClearButton = true,
            )
            HookEventDropdown(value = event, enabled = !saving, onSelect = { event = it })
            DialogTextField(
                value = matcher,
                onValueChange = { matcher = it },
                title = Strings.setupAgyHookFieldMatcher(),
                hint = Strings.setupAgyHookOptionalHint(),
                enabled = !saving,
                showClearButton = true,
            )
            DialogTextField(
                value = command,
                onValueChange = { command = it },
                title = Strings.setupAgyHookFieldCommand(),
                hint = Strings.setupAgyHookFieldCommandHint(),
                enabled = !saving,
                showClearButton = true,
            )
            DialogTextField(
                value = timeout,
                onValueChange = { timeout = it },
                title = Strings.setupAgyHookFieldTimeout(),
                hint = Strings.setupAgyHookOptionalHint(),
                enabled = !saving,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
            )
        }
    }
}

@Composable
private fun HookEventDropdown(value: String, enabled: Boolean, onSelect: (String) -> Unit) {
    var expanded by remember { mutableStateOf(false) }
    val entries =
        remember(value) {
            listOf(
                MenuEntry(
                    items =
                        HookEvents.map { item ->
                            MenuItem(
                                text = item,
                                selected = item == value,
                                onClick = { onSelect(item) },
                            )
                        },
                ),
            )
        }
    Column(Modifier.fillMaxWidth()) {
        FieldLabel(Strings.setupAgyHookFieldEvent(), Modifier.padding(bottom = 4.dp))
        Box(Modifier.fillMaxWidth()) {
            DropdownPill(
                text = value,
                chevronDescription = Strings.setupAgyHookFieldEvent(),
                onClick = { if (enabled) expanded = true },
                cornerRadius = ZetaCorner.M,
                modifier = Modifier.fillMaxWidth(),
            )
            AnchoredMenu(
                show = expanded && enabled,
                entries = entries,
                onDismiss = { expanded = false },
                coverAnchor = true,
            )
        }
    }
}
